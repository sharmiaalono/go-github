// Package github provides pagination primitives for GitHub API list
// endpoints: ListOptions for requests and Response for the pagination
// state carried back in the Link header.
package github

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// DefaultPerPage is the page size the GitHub API applies when a request
// does not specify per_page.
const DefaultPerPage = 30

// ListOptions specifies the optional parameters to list methods that
// support pagination.
type ListOptions struct {
	// Page is the page number to retrieve. Page values start at 1;
	// 0 means the first page and is omitted from the request.
	Page int

	// PerPage is the number of results per page. A value of 0 omits
	// per_page from the request, so the GitHub API default
	// (DefaultPerPage) applies; use EffectivePerPage to read the size
	// that will actually be in effect.
	PerPage int
}

// EffectivePerPage returns the page size in effect for these options:
// PerPage when set, otherwise the GitHub API default. This keeps a
// zero-value ListOptions consistent with the per_page the server echoes
// back in pagination links.
func (o ListOptions) EffectivePerPage() int {
	if o.PerPage > 0 {
		return o.PerPage
	}
	return DefaultPerPage
}

// Query returns the pagination parameters as URL query values. Zero
// fields are omitted so the server default applies, matching the
// omitempty behaviour callers expect from struct-tag encoding.
func (o ListOptions) Query() url.Values {
	q := url.Values{}
	if o.Page > 0 {
		q.Set("page", strconv.Itoa(o.Page))
	}
	if o.PerPage > 0 {
		q.Set("per_page", strconv.Itoa(o.PerPage))
	}
	return q
}

// Response wraps an http.Response with the pagination state parsed from
// its Link header.
type Response struct {
	*http.Response

	// Page numbers extracted from the Link header relations. Any or all
	// may be 0 when the corresponding relation is absent.
	NextPage  int
	PrevPage  int
	FirstPage int
	LastPage  int

	// PerPage is the effective page size reported by the server in the
	// Link header, or 0 when no link carried a per_page parameter.
	// Carry it into the next request (see NextListOptions) so page size
	// stays consistent even when the first request left PerPage at 0.
	PerPage int

	// Raw relation URLs from the Link header, when present.
	NextPageURL  string
	PrevPageURL  string
	FirstPageURL string
	LastPageURL  string
}

// NewResponse builds a Response from an http.Response, parsing its Link
// header. A nil http.Response yields an empty Response.
func NewResponse(r *http.Response) *Response {
	resp := &Response{Response: r}
	resp.parsePagination()
	return resp
}

// NextListOptions returns options for the next page, preserving the
// effective page size: the per_page reported by the server wins, then
// the caller's explicit PerPage, so following NextPage never silently
// changes page size. ok is false when there is no next page.
func (r *Response) NextListOptions(current ListOptions) (next ListOptions, ok bool) {
	if r.NextPage == 0 {
		return ListOptions{}, false
	}
	next = ListOptions{Page: r.NextPage, PerPage: current.PerPage}
	if r.PerPage > 0 {
		next.PerPage = r.PerPage
	}
	return next, true
}

// parsePagination extracts page/per_page state from Link headers of the
// form: <url?page=2&per_page=30>; rel="next", <url?page=5&per_page=30>;
// rel="last". Malformed segments are skipped rather than failing the
// whole response.
func (r *Response) parsePagination() {
	if r.Response == nil {
		return
	}
	for _, header := range r.Header[http.CanonicalHeaderKey("Link")] {
		for _, segment := range strings.Split(header, ",") {
			parts := strings.Split(segment, ";")
			if len(parts) < 2 {
				continue
			}
			link := strings.TrimSpace(parts[0])
			if !strings.HasPrefix(link, "<") || !strings.HasSuffix(link, ">") {
				continue
			}
			rawURL := link[1 : len(link)-1]
			parsed, err := url.Parse(rawURL)
			if err != nil {
				continue
			}
			query := parsed.Query()
			page, err := strconv.Atoi(query.Get("page"))
			if err != nil || page <= 0 {
				continue
			}
			if perPage, err := strconv.Atoi(query.Get("per_page")); err == nil && perPage > 0 {
				r.PerPage = perPage
			}
			for _, param := range parts[1:] {
				switch strings.TrimSpace(param) {
				case `rel="next"`:
					r.NextPage, r.NextPageURL = page, rawURL
				case `rel="prev"`:
					r.PrevPage, r.PrevPageURL = page, rawURL
				case `rel="first"`:
					r.FirstPage, r.FirstPageURL = page, rawURL
				case `rel="last"`:
					r.LastPage, r.LastPageURL = page, rawURL
				}
			}
		}
	}
}

// AddOptions appends pagination parameters to a request path, preserving
// any query parameters already present. Existing page/per_page values in
// the path are replaced, never duplicated, and a zero-value ListOptions
// leaves the path unchanged.
func AddOptions(path string, opts ListOptions) (string, error) {
	parsed, err := url.Parse(path)
	if err != nil {
		return "", fmt.Errorf("parsing path %q: %w", path, err)
	}
	query := parsed.Query()
	for key, values := range opts.Query() {
		query.Del(key)
		for _, value := range values {
			query.Add(key, value)
		}
	}
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}
