// Copyright 2013 The go-github AUTHORS. All rights reserved.
//
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package github provides a small Go client for the GitHub REST API together
// with the pagination primitives shared by every list endpoint: ListOptions,
// Response, addOptions and parsePagination.
package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"github.com/google/go-querystring/query"
)

const (
	defaultBaseURL = "https://api.github.com/"
	mediaTypeV3    = "application/vnd.github.v3+json"
	userAgent      = "go-github"

	// DefaultPerPage is the page size the GitHub API uses when a request
	// does not send a per_page parameter.
	DefaultPerPage = 30
)

// ListOptions specifies the optional parameters to various List methods that
// support offset pagination.
//
// Both fields are encoded with omitempty, so their zero values are left out of
// the request and the server applies its own default:
//
//   - Page: 0 asks for the first page.
//   - PerPage: 0 asks for the server's default page size (30 items for most
//     GitHub endpoints, see DefaultPerPage).
//
// Leaving PerPage at 0 is fully supported. GitHub's Link header carries the
// page number of every neighbouring page, and parsePagination reads those page
// numbers without depending on a per_page parameter. Walking pages with
// Response.NextPage therefore behaves the same whether per_page was sent or
// defaulted by the server, and it stays that way when the same ListOptions
// value is reused from one page to the next: addOptions never emits per_page
// for a zero PerPage, and it never duplicates a pagination parameter that is
// already part of the request URL.
//
// Negative Page or PerPage values are treated like 0: they are omitted instead
// of being sent, because the API rejects page<1 and per_page<1.
type ListOptions struct {
	// Page is the page of results to retrieve. The zero value asks for the
	// first page.
	Page int `url:"page,omitempty"`

	// PerPage is the number of results to include per page. The zero value
	// leaves the choice to the server (30 for most endpoints).
	PerPage int `url:"per_page,omitempty"`
}

// Response is a GitHub API response. It wraps the standard http.Response and
// exposes the pagination links parsed from the Link header.
type Response struct {
	*http.Response

	// These fields provide the page values for paginating through a set of
	// results. Any or all of them may be zero for responses that are not
	// part of a paginated set, or for relations the Link header omitted.
	NextPage  int
	PrevPage  int
	FirstPage int
	LastPage  int

	// PerPage is the effective page size reported by the Link header. When
	// the server omits per_page (because the request did not send one), it
	// is normalized to DefaultPerPage, so helpers can reason about the page
	// size that is actually in force. It is 0 when the response carries no
	// pagination links at all.
	PerPage int
}

// paginationLinks holds the values parsed out of an HTTP Link header.
type paginationLinks struct {
	Next    int
	Prev    int
	First   int
	Last    int
	PerPage int
}

// Client is a GitHub API client. The zero value is not usable; call NewClient.
type Client struct {
	client    *http.Client
	BaseURL   *url.URL
	UserAgent string

	common service

	Repositories *RepositoriesService
	Issues       *IssuesService
	Pulls        *PullsService
}

type service struct {
	client *Client
}

// NewClient returns a new GitHub API client. If httpClient is nil, a new
// http.Client is used, which is convenient in tests that override BaseURL.
func NewClient(httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	baseURL, _ := url.Parse(defaultBaseURL)
	c := &Client{client: httpClient, BaseURL: baseURL, UserAgent: userAgent}
	c.common.client = c
	c.Repositories = (*RepositoriesService)(&c.common)
	c.Issues = (*IssuesService)(&c.common)
	c.Pulls = (*PullsService)(&c.common)
	return c
}

// NewRequest creates an API request for the relative URL urlStr. Relative URLs
// are resolved against the client's BaseURL. opts, when non-nil, is a struct
// whose fields may carry "url" tags (typically *ListOptions or an endpoint
// option struct embedding ListOptions); its parameters are merged into the
// URL query with addOptions.
func (c *Client) NewRequest(method, urlStr string, opts any) (*http.Request, error) {
	if c == nil || c.BaseURL == nil {
		return nil, fmt.Errorf("github: client is not initialized")
	}
	if !strings.HasSuffix(c.BaseURL.Path, "/") {
		return nil, fmt.Errorf("github: BaseURL must have a trailing slash, got %q", c.BaseURL)
	}
	u, err := c.BaseURL.Parse(urlStr)
	if err != nil {
		return nil, err
	}
	if opts != nil {
		s, err := addOptions(u.String(), opts)
		if err != nil {
			return nil, err
		}
		if u, err = url.Parse(s); err != nil {
			return nil, err
		}
	}

	req, err := http.NewRequest(method, u.String(), nil)
	if err != nil {
		return nil, err
	}
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	req.Header.Set("Accept", mediaTypeV3)
	return req, nil
}

// Do sends an API request and returns the API response. The API response is
// JSON decoded into v if v is non-nil. The returned *Response carries the
// pagination page numbers parsed from the Link header, and it is returned even
// when the call fails, so callers can still inspect the response headers.
func (c *Client) Do(ctx context.Context, req *http.Request, v any) (*Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	req = req.WithContext(ctx)

	httpResp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer httpResp.Body.Close()

	resp := newResponse(httpResp)

	if err := CheckResponse(httpResp); err != nil {
		return resp, err
	}

	if v != nil {
		if w, ok := v.(io.Writer); ok {
			_, err = io.Copy(w, httpResp.Body)
		} else {
			decErr := json.NewDecoder(httpResp.Body).Decode(v)
			if decErr == io.EOF {
				decErr = nil // ignore EOF errors caused by empty response body
			}
			if decErr != nil {
				err = fmt.Errorf("github: error decoding response: %w", decErr)
			}
		}
	}
	return resp, err
}

// newResponse creates a new Response for the provided http.Response.
// r must not be nil.
func newResponse(r *http.Response) *Response {
	response := &Response{Response: r}
	response.populatePageValues()
	return response
}

// populatePageValues parses the HTTP Link response headers and fills the
// pagination fields of the Response.
func (r *Response) populatePageValues() {
	if r.Response == nil || r.Response.Header == nil {
		return
	}
	r.populatePageValuesFrom(strings.Join(r.Header.Values("Link"), ","))
}

// populatePageValuesFrom fills the pagination fields from a raw Link header.
func (r *Response) populatePageValuesFrom(header string) {
	links := parsePagination(header)
	r.NextPage = links.Next
	r.PrevPage = links.Prev
	r.FirstPage = links.First
	r.LastPage = links.Last
	r.PerPage = links.PerPage
}

// parsePagination extracts the page numbers and the effective page size for
// the next, previous, first and last relations from an HTTP Link header.
//
// Only each link's page parameter is used for the page numbers. Whether the
// link also carries per_page - and whether that value matches the one the
// caller sent, or was filled in by the server because the caller sent none -
// makes no difference to the result. That is what keeps the helpers working
// when ListOptions.PerPage is 0 and per_page never appears in the outbound
// request.
//
// The page size reported in paginationLinks.PerPage is the per_page value
// found in the header, or DefaultPerPage when the header paginates without
// naming one; it is 0 when the header carries no pagination information.
//
// A relation whose URL has no page parameter still normalizes the implicit
// first page: rel="first" resolves to page 1. Other relations are left at 0
// because their page number cannot be inferred.
func parsePagination(linkHeader string) paginationLinks {
	var links paginationLinks
	sawPage := false
	for _, link := range splitLinkHeader(linkHeader) {
		target, rel, ok := parseLinkValue(link)
		if !ok {
			continue
		}
		u, err := url.Parse(target)
		if err != nil {
			continue
		}
		q := u.Query()
		if raw := q.Get("per_page"); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 {
				links.PerPage = n
			}
		}
		for _, relation := range strings.Fields(rel) {
			page, ok := linkPage(q, relation)
			if !ok {
				continue
			}
			sawPage = true
			switch strings.ToLower(relation) {
			case "next":
				links.Next = page
			case "prev":
				links.Prev = page
			case "first":
				links.First = page
			case "last":
				links.Last = page
			}
		}
	}
	if links.PerPage == 0 && sawPage {
		links.PerPage = DefaultPerPage
	}
	return links
}

// linkPage returns the page parameter of a parsed Link header URL. When the
// URL has no page parameter, the first relation is normalized to page 1: the
// first page is the implicit default of offset pagination, so a server that
// omits page from its "first" link still yields a usable helper value.
func linkPage(q url.Values, rel string) (int, bool) {
	if raw := q.Get("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return 0, false
		}
		return n, true
	}
	if strings.EqualFold(rel, "first") {
		return 1, true
	}
	return 0, false
}

// splitLinkHeader splits a Link header on the commas that separate links,
// ignoring commas inside the angle brackets of a URL.
func splitLinkHeader(header string) []string {
	var links []string
	start := 0
	insideURL := false
	for i := 0; i < len(header); i++ {
		switch header[i] {
		case '<':
			insideURL = true
		case '>':
			insideURL = false
		case ',':
			if !insideURL {
				links = append(links, header[start:i])
				start = i + 1
			}
		}
	}
	if start < len(header) {
		links = append(links, header[start:])
	}
	return links
}

// parseLinkValue splits one Link header entry into its target URL and its rel
// parameter. Both the quoted (rel="next") and unquoted (rel=next) forms are
// accepted, as is a rel parameter that is not the first attribute.
func parseLinkValue(link string) (target, rel string, ok bool) {
	link = strings.TrimSpace(link)
	if !strings.HasPrefix(link, "<") {
		return "", "", false
	}
	end := strings.Index(link, ">")
	if end < 0 {
		return "", "", false
	}
	target = strings.TrimSpace(link[1:end])
	for _, param := range strings.Split(link[end+1:], ";") {
		param = strings.TrimSpace(param)
		if param == "" {
			continue
		}
		key, value, found := strings.Cut(param, "=")
		if !found || !strings.EqualFold(strings.TrimSpace(key), "rel") {
			continue
		}
		rel = strings.Trim(strings.TrimSpace(value), `"`)
	}
	if target == "" || rel == "" {
		return "", "", false
	}
	return target, rel, true
}

// addOptions adds the parameters in opts as URL query parameters to s. opts
// must be a struct whose fields may contain "url" tags, and it may embed
// ListOptions (that is how the per-endpoint option structs are built).
//
// Two rules keep pagination stable across pages:
//
//   - Non-positive page and per_page values are dropped before encoding, so
//     ListOptions{PerPage: 0} and ListOptions{PerPage: -1} both omit per_page
//     instead of asking for a page size the API rejects.
//   - A parameter supplied by opts replaces a parameter of the same name that
//     was already in s, while every other parameter in s is preserved. A base
//     URL copied from a Link header therefore keeps its per_page (and any
//     non-pagination parameters) when the reused options do not set one, and
//     cannot end up with two page or per_page values when they do.
func addOptions(s string, opts any) (string, error) {
	if opts == nil {
		return s, nil
	}
	v := reflect.ValueOf(opts)
	if v.Kind() == reflect.Ptr && v.IsNil() {
		return s, nil
	}

	u, err := url.Parse(s)
	if err != nil {
		return s, err
	}

	qs, err := query.Values(opts)
	if err != nil {
		return s, err
	}
	dropNonPositivePagination(qs)

	q := u.Query()
	for key, values := range qs {
		q.Del(key)
		for _, value := range values {
			q.Add(key, value)
		}
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// dropNonPositivePagination removes page and per_page values that the API
// would reject, leaving the server default in force.
func dropNonPositivePagination(qs url.Values) {
	for _, key := range []string{"page", "per_page"} {
		raw, ok := qs[key]
		if !ok {
			continue
		}
		keep := raw[:0]
		for _, value := range raw {
			n, err := strconv.Atoi(value)
			if err != nil || n <= 0 {
				continue
			}
			keep = append(keep, value)
		}
		if len(keep) == 0 {
			delete(qs, key)
			continue
		}
		qs[key] = keep
	}
}

// CheckResponse checks the API response for errors, and returns them if
// present. A response is considered an error if it has a status code outside
// the 200 range.
func CheckResponse(r *http.Response) error {
	if c := r.StatusCode; 200 <= c && c <= 299 {
		return nil
	}
	errorResponse := &ErrorResponse{Response: r}
	data, err := io.ReadAll(r.Body)
	if err == nil && len(data) > 0 {
		errorResponse.Body = data
		var raw struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(data, &raw) == nil {
			errorResponse.Message = raw.Message
		}
	}
	return errorResponse
}

// ErrorResponse reports an error caused by an API request.
type ErrorResponse struct {
	Response *http.Response
	Message  string
	Body     []byte
}

func (r *ErrorResponse) Error() string {
	return fmt.Sprintf("%v %v: %d %v",
		r.Response.Request.Method, r.Response.Request.URL, r.Response.StatusCode, r.Message)
}
