// Package github provides a Go client for the GitHub REST API, together with
// the pagination primitives shared by every list endpoint: ListOptions,
// Response, addOptions, and parsePagination.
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
)

// ListOptions specifies the optional parameters to various List methods that
// support pagination.
//
// Both fields are encoded with omitempty, so their zero values are left out of
// the request and the server applies its own default:
//
//   - Page: 0 asks the server for the first page.
//   - PerPage: 0 asks the server for its default page size (30 items for most
//     endpoints).
//
// Leaving PerPage at 0 is fully supported: GitHub's Link header carries the
// page number of every neighbouring page, and parsePagination reads that page
// number on its own instead of depending on a per_page parameter (see
// parsePagination). Walking pages with Response.NextPage therefore behaves
// identically whether per_page was sent or defaulted by the server, and it
// keeps behaving that way when the same ListOptions value is reused from one
// page to the next: addOptions never emits per_page for a zero PerPage, so a
// follow-up request cannot silently switch the page size.
//
// Negative Page or PerPage values are treated exactly like 0 - they are
// omitted rather than sent, because the API rejects per_page<1 and page<1 with
// 422.
type ListOptions struct {
	Page    int `url:"page,omitempty"`
	PerPage int `url:"per_page,omitempty"`
}

// Response is a GitHub API response. It wraps the standard http.Response and
// exposes the pagination links parsed out of the Link header.
type Response struct {
	*http.Response

	// NextPage is the page number of the next page, or 0 if there is none.
	NextPage int
	// PrevPage is the page number of the previous page, or 0 if there is none.
	PrevPage int
	// FirstPage is the page number of the first page, or 0 if the header did
	// not include a "first" relation.
	FirstPage int
	// LastPage is the page number of the last page, or 0 if the header did not
	// include a "last" relation.
	LastPage int
}

// paginationLinks holds the page numbers found in an HTTP Link header.
type paginationLinks struct {
	Next  int
	Prev  int
	First int
	Last  int
}

// Client is a GitHub API client. The zero value is not usable; call NewClient.
type Client struct {
	client    *http.Client
	BaseURL   *url.URL
	UserAgent string

	common service

	Repositories *RepositoriesService
	Issues       *IssuesService
}

type service struct {
	client *Client
}

// NewClient returns a new GitHub API client. If a nil httpClient is provided, a
// new http.Client is used, which is useful for tests that override BaseURL.
func NewClient(httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	baseURL, _ := url.Parse(defaultBaseURL)
	c := &Client{client: httpClient, BaseURL: baseURL, UserAgent: userAgent}
	c.common.client = c
	c.Repositories = (*RepositoriesService)(&c.common)
	c.Issues = (*IssuesService)(&c.common)
	return c
}

// NewRequest creates an API request for the relative URL urlStr. Relative URLs
// are resolved against the client's BaseURL.
func (c *Client) NewRequest(method, urlStr string) (*http.Request, error) {
	if !strings.HasSuffix(c.BaseURL.Path, "/") {
		return nil, fmt.Errorf("github: BaseURL must have a trailing slash, got %q", c.BaseURL)
	}
	u, err := c.BaseURL.Parse(urlStr)
	if err != nil {
		return nil, err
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

	resp := &Response{Response: httpResp}
	resp.populatePageValues()

	if err := CheckResponse(httpResp); err != nil {
		return resp, err
	}

	if v != nil {
		if w, ok := v.(io.Writer); ok {
			io.Copy(w, httpResp.Body)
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
		r.Response.Request.Method, sanitizeURL(r.Response.Request.URL),
		r.Response.StatusCode, r.Message)
}

func sanitizeURL(u *url.URL) string {
	u2 := *u
	u2.Scheme = "https"
	return u2.String()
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
//     was already in s. A base URL copied from a Link header therefore cannot
//     end up with two per_page values, one of them stale.
func addOptions(s string, opts any) (string, error) {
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
	for k, values := range qs {
		q.Del(k)
		for _, value := range values {
			q.Add(k, value)
		}
	}
	u.RawQuery = q.Encode()

	return u.String(), nil
}

// dropNonPositivePagination removes page and per_page values that the API would
// reject, leaving the corresponding server default in force.
func dropNonPositivePagination(qs url.Values) {
	for _, key := range []string{"page", "per_page"} {
		raw, ok := qs[key]
		if !ok {
			continue
		}
		keep := make([]string, 0, len(raw))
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

// populatePageValues parses the Link header of the wrapped response and fills
// the pagination page numbers.
func (r *Response) populatePageValues() {
	links := parsePagination(r.Header.Get("Link"))
	r.NextPage = links.Next
	r.PrevPage = links.Prev
	r.FirstPage = links.First
	r.LastPage = links.Last
}

// parsePagination extracts the page numbers for the next, previous, first, and
// last pages from an HTTP Link header.
//
// Only each link's page parameter is used. Whether the link also carries
// per_page - and whether that value matches the one the caller sent, or was
// filled in by the server because the caller sent none - makes no difference to
// the result. That is what keeps the helpers working when ListOptions.PerPage
// is 0 and per_page never appears in the outbound request.
func parsePagination(linkHeader string) paginationLinks {
	var links paginationLinks
	for _, link := range splitLinkHeader(linkHeader) {
		target, rel, ok := parseLinkValue(link)
		if !ok {
			continue
		}
		page, ok := linkPage(target)
		if !ok {
			continue
		}
		switch rel {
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
	return links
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
	return append(links, header[start:])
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
	return target, strings.ToLower(rel), true
}

// linkPage returns the page parameter of a Link header target.
func linkPage(target string) (int, bool) {
	u, err := url.Parse(target)
	if err != nil {
		return 0, false
	}
	raw := u.Query().Get("page")
	if raw == "" {
		return 0, false
	}
	page, err := strconv.Atoi(raw)
	if err != nil || page <= 0 {
		return 0, false
	}
	return page, true
}
