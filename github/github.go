package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	defaultBaseURL   = "https://api.github.com/"
	defaultUserAgent = "go-github"

	// DefaultPerPage is the default number of items per page returned by the
	// GitHub API when per_page is omitted or set to 0.
	DefaultPerPage = 30
)

// ErrNilContext is returned when a nil context is passed to Client.Do.
var ErrNilContext = errors.New("context must be non-nil")

// Client manages communication with the GitHub API.
type Client struct {
	client *http.Client

	// BaseURL for API requests. BaseURL should always be specified with a trailing slash.
	BaseURL *url.URL

	// UserAgent used when communicating with the GitHub API.
	UserAgent string

	common service

	Repositories *RepositoriesService
	Issues       *IssuesService
	PullRequests *PullRequestsService
}

type service struct {
	client *Client
}

// NewClient returns a new GitHub API client. If a nil httpClient is provided,
// a new http.Client will be used.
func NewClient(httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	baseURL, _ := url.Parse(defaultBaseURL)

	c := &Client{
		client:    httpClient,
		BaseURL:   baseURL,
		UserAgent: defaultUserAgent,
	}
	c.common.client = c
	c.Repositories = (*RepositoriesService)(&c.common)
	c.Issues = (*IssuesService)(&c.common)
	c.PullRequests = (*PullRequestsService)(&c.common)
	return c
}

// ListOptions specifies the optional parameters to various List methods that
// support offset pagination.
//
// When PerPage is 0, the per_page query parameter is omitted from the request
// and the GitHub API applies its default page size (typically 30 items per
// page). When following pagination links across subsequent requests, callers
// may leave PerPage as 0 to continue using the server default or inspect
// Response.PerPage / Response.NextPerPage (or call Response.NextListOptions)
// to preserve the active page size explicitly.
type ListOptions struct {
	// For paginated result sets, page of results to retrieve.
	Page int `url:"page,omitempty"`

	// For paginated result sets, the number of results to include per page.
	// When set to 0, per_page is omitted and the GitHub API defaults to its
	// standard page size (typically 30).
	PerPage int `url:"per_page,omitempty"`
}

// addOptions adds the parameters in opts as URL query parameters to s.
// opts must be a struct whose fields may contain "url" tags.
//
// Existing query parameters already present in s are preserved unless
// explicitly overridden by a non-empty parameter encoded from opts. Any
// explicit zero-valued per_page parameter is omitted so requests fall back to
// the GitHub API default page size consistently.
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

	existing := u.Query()
	for k, vals := range qs {
		if (k == "per_page" || k == "page") && isZeroOrNegativeParam(vals) {
			continue
		}
		existing[k] = vals
	}
	if existing.Has("per_page") && isZeroOrNegativeParam(existing["per_page"]) {
		existing.Del("per_page")
	}

	u.RawQuery = existing.Encode()
	return u.String(), nil
}

func isZeroOrNegativeParam(vals []string) bool {
	if len(vals) == 0 {
		return true
	}
	for _, raw := range vals {
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || n > 0 {
			return false
		}
	}
	return true
}

// Response is a GitHub API response. This wraps the standard http.Response
// returned from GitHub and provides convenient access to pagination metadata.
type Response struct {
	*http.Response

	// Page numbers parsed from RFC 5988 Link headers.
	NextPage  int
	PrevPage  int
	FirstPage int
	LastPage  int

	// Per-page sizes parsed from RFC 5988 Link headers for each relation,
	// when provided by the server.
	NextPerPage  int
	PrevPerPage  int
	FirstPerPage int
	LastPerPage  int

	// PerPage holds the active per_page value parsed from the response Link
	// headers (or the originating request URL if not present in Link headers).
	// A value of 0 indicates that neither the request nor the Link headers
	// specified an explicit page size.
	PerPage int
}

// newResponse creates a new Response for the provided http.Response and
// populates pagination fields from Link headers and request parameters.
func newResponse(r *http.Response) *Response {
	response := &Response{Response: r}
	response.parsePagination()
	return response
}

// NextListOptions returns a new ListOptions configured for fetching the next
// page based on this response's pagination metadata without mutating opts.
//
// If opts specifies an explicit PerPage > 0, that value is preserved. If opts
// is nil or has PerPage == 0, the server-reported page size from the Link
// header (NextPerPage or PerPage) is applied when available; otherwise PerPage
// remains 0 so the server default continues to be used.
func (r *Response) NextListOptions(opts *ListOptions) ListOptions {
	var next ListOptions
	if opts != nil {
		next = *opts
	}
	next.Page = r.NextPage
	if next.PerPage <= 0 {
		if r.NextPerPage > 0 {
			next.PerPage = r.NextPerPage
		} else if r.PerPage > 0 {
			next.PerPage = r.PerPage
		} else {
			next.PerPage = 0
		}
	}
	return next
}

// parsePagination parses RFC 5988 Link headers on the response to populate
// NextPage, PrevPage, FirstPage, LastPage, and per-page context fields.
func (r *Response) parsePagination() {
	if r == nil || r.Response == nil {
		return
	}

	var links []string
	if r.Header != nil {
		for _, header := range r.Header.Values("Link") {
			links = append(links, splitLinkHeader(header)...)
		}
	}

	for _, link := range links {
		rawURL, rels := parseLinkEntry(link)
		if rawURL == "" || len(rels) == 0 {
			continue
		}

		u, err := url.Parse(rawURL)
		if err != nil {
			continue
		}

		q := u.Query()
		page, pageErr := parsePositiveInt(q.Get("page"))
		perPage, _ := parsePositiveInt(q.Get("per_page"))

		for _, rel := range rels {
			switch rel {
			case "next":
				if pageErr == nil {
					r.NextPage = page
				}
				if perPage > 0 {
					r.NextPerPage = perPage
				}
			case "prev":
				if pageErr == nil {
					r.PrevPage = page
				}
				if perPage > 0 {
					r.PrevPerPage = perPage
				}
			case "first":
				if pageErr == nil {
					r.FirstPage = page
				}
				if perPage > 0 {
					r.FirstPerPage = perPage
				}
			case "last":
				if pageErr == nil {
					r.LastPage = page
				}
				if perPage > 0 {
					r.LastPerPage = perPage
				}
			}
		}
	}

	switch {
	case r.NextPerPage > 0:
		r.PerPage = r.NextPerPage
	case r.LastPerPage > 0:
		r.PerPage = r.LastPerPage
	case r.PrevPerPage > 0:
		r.PerPage = r.PrevPerPage
	case r.FirstPerPage > 0:
		r.PerPage = r.FirstPerPage
	case r.Request != nil && r.Request.URL != nil:
		if reqPerPage, err := parsePositiveInt(r.Request.URL.Query().Get("per_page")); err == nil {
			r.PerPage = reqPerPage
		}
	}
}

func parsePositiveInt(s string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, errors.New("empty integer")
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, errors.New("non-positive integer")
	}
	return n, nil
}

// splitLinkHeader splits an HTTP Link header value into individual link entries
// on commas outside of angle brackets and double-quoted parameter strings.
func splitLinkHeader(header string) []string {
	var parts []string
	var cur strings.Builder
	inBrackets := false
	inQuotes := false

	for i := 0; i < len(header); i++ {
		ch := header[i]
		switch ch {
		case '<':
			if !inQuotes {
				inBrackets = true
			}
			cur.WriteByte(ch)
		case '>':
			if !inQuotes {
				inBrackets = false
			}
			cur.WriteByte(ch)
		case '"':
			if !inBrackets {
				inQuotes = !inQuotes
			}
			cur.WriteByte(ch)
		case ',':
			if !inBrackets && !inQuotes {
				if entry := strings.TrimSpace(cur.String()); entry != "" {
					parts = append(parts, entry)
				}
				cur.Reset()
				continue
			}
			cur.WriteByte(ch)
		default:
			cur.WriteByte(ch)
		}
	}
	if entry := strings.TrimSpace(cur.String()); entry != "" {
		parts = append(parts, entry)
	}
	return parts
}

func parseLinkEntry(entry string) (string, []string) {
	entry = strings.TrimSpace(entry)
	if !strings.HasPrefix(entry, "<") {
		return "", nil
	}
	end := strings.IndexByte(entry, '>')
	if end <= 1 {
		return "", nil
	}
	rawURL := strings.TrimSpace(entry[1:end])
	rest := entry[end+1:]

	var rels []string
	for _, param := range strings.Split(rest, ";") {
		param = strings.TrimSpace(param)
		if param == "" {
			continue
		}
		kv := strings.SplitN(param, "=", 2)
		if len(kv) != 2 {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(kv[0]), "rel") {
			continue
		}
		val := strings.TrimSpace(kv[1])
		val = strings.Trim(val, `"`)
		for _, token := range strings.Fields(val) {
			rels = append(rels, strings.ToLower(token))
		}
	}
	return rawURL, rels
}

// NewRequest creates an API request. A relative URL can be provided in urlStr,
// in which case it is resolved relative to the BaseURL of the Client.
func (c *Client) NewRequest(method, urlStr string, body any) (*http.Request, error) {
	if !strings.HasSuffix(c.BaseURL.Path, "/") {
		return nil, fmt.Errorf("BaseURL must have a trailing slash, but %q does not", c.BaseURL)
	}

	u, err := c.BaseURL.Parse(urlStr)
	if err != nil {
		return nil, err
	}

	var buf io.ReadWriter
	if body != nil {
		buf = &bytes.Buffer{}
		enc := json.NewEncoder(buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(body); err != nil {
			return nil, err
		}
	}

	req, err := http.NewRequest(method, u.String(), buf)
	if err != nil {
		return nil, err
	}

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	return req, nil
}

// Do sends an API request and returns the API response. The API response is
// JSON decoded and stored in the value pointed to by v, or returned as an error
// if an API error has occurred.
func (c *Client) Do(ctx context.Context, req *http.Request, v any) (*Response, error) {
	if ctx == nil {
		return nil, ErrNilContext
	}
	req = req.WithContext(ctx)

	resp, err := c.client.Do(req)
	if err != nil {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		return nil, err
	}
	defer resp.Body.Close()

	response := newResponse(resp)

	if err := CheckResponse(resp); err != nil {
		return response, err
	}

	if v != nil {
		if w, ok := v.(io.Writer); ok {
			_, err = io.Copy(w, resp.Body)
		} else {
			decErr := json.NewDecoder(resp.Body).Decode(v)
			if decErr == io.EOF {
				decErr = nil
			}
			if decErr != nil {
				err = decErr
			}
		}
	}

	return response, err
}

// ErrorResponse reports an error caused by an API request.
type ErrorResponse struct {
	Response *http.Response
	Message  string `json:"message"`
}

func (r *ErrorResponse) Error() string {
	return fmt.Sprintf("%v %v: %d %v",
		r.Response.Request.Method, r.Response.Request.URL,
		r.Response.StatusCode, r.Message)
}

// CheckResponse checks the API response for errors, and returns them if present.
func CheckResponse(r *http.Response) error {
	if c := r.StatusCode; 200 <= c && c <= 299 {
		return nil
	}
	errorResponse := &ErrorResponse{Response: r}
	data, err := io.ReadAll(r.Body)
	if err == nil && len(data) > 0 {
		_ = json.Unmarshal(data, errorResponse)
	}
	return errorResponse
}
