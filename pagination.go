package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// ListOptions specifies the optional parameters to various List methods that
// support pagination.
type ListOptions struct {
	// Page is the page number to retrieve. Page values start at 1.
	// A value of 0 omits the 'page' parameter from the request.
	Page int

	// PerPage is the number of results to include per page.
	// The GitHub API defaults to 30 if not specified.
	// A value of 0 omits the 'per_page' parameter from the request,
	// relying on the API's default.
	PerPage int
}

// Query encodes the options as URL query parameters, omitting zero values
// (mirroring `url:"...,omitempty"` struct-tag behavior).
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

// Response wraps an http.Response and provides convenient access to
// pagination links parsed from the Link header.
type Response struct {
	*http.Response

	NextPage  int
	PrevPage  int
	FirstPage int
	LastPage  int

	// PerPage is the effective number of items per page, as reported by
	// the server in the Link header. It is 0 if the server did not
	// report a per_page value. Carry it into subsequent requests (see
	// NextListOptions) so page size stays consistent even when the
	// original request omitted per_page (PerPage == 0).
	PerPage int

	NextPageURL  string
	PrevPageURL  string
	FirstPageURL string
	LastPageURL  string
}

// NewResponse creates a Response from an http.Response and populates its
// pagination fields from the Link header. r must not be nil.
func NewResponse(r *http.Response) *Response {
	response := &Response{Response: r}
	response.populatePagination()
	return response
}

// populatePagination parses the HTTP Link response header and populates the
// various pagination link fields in the Response, including PerPage.
func (r *Response) populatePagination() {
	if r.Response == nil {
		return
	}

	// Prefer the per_page reported on the "next" link; fall back to the
	// first valid per_page on any other link. This keeps the effective
	// page size deterministic even if links ever disagree.
	var fallbackPerPage int

	for _, link := range r.Response.Header[http.CanonicalHeaderKey("Link")] {
		for _, segment := range splitLinkHeader(link) {
			parts := strings.Split(strings.TrimSpace(segment), ";")
			if len(parts) < 2 {
				continue
			}

			urlPart := strings.TrimSpace(parts[0])
			if !strings.HasPrefix(urlPart, "<") || !strings.HasSuffix(urlPart, ">") {
				continue
			}
			urlStr := urlPart[1 : len(urlPart)-1]

			parsed, err := url.Parse(urlStr)
			if err != nil {
				continue
			}

			var rels []string
			for _, param := range parts[1:] {
				key, value, found := strings.Cut(strings.TrimSpace(param), "=")
				if !found || strings.TrimSpace(key) != "rel" {
					continue
				}
				rels = strings.Fields(strings.Trim(strings.TrimSpace(value), `"`))
			}
			if len(rels) == 0 {
				continue
			}

			pageStr := parsed.Query().Get("page")
			if pageStr == "" {
				continue
			}
			page, err := strconv.Atoi(pageStr)
			if err != nil || page <= 0 {
				continue
			}

			perPage := 0
			if perPageStr := parsed.Query().Get("per_page"); perPageStr != "" {
				if pp, err := strconv.Atoi(perPageStr); err == nil && pp > 0 {
					perPage = pp
				}
			}

			for _, rel := range rels {
				switch rel {
				case "next":
					r.NextPage = page
					r.NextPageURL = urlStr
					if perPage > 0 {
						r.PerPage = perPage
					}
				case "prev":
					r.PrevPage = page
					r.PrevPageURL = urlStr
				case "first":
					r.FirstPage = page
					r.FirstPageURL = urlStr
				case "last":
					r.LastPage = page
					r.LastPageURL = urlStr
				default:
					continue
				}
				if perPage > 0 && fallbackPerPage == 0 {
					fallbackPerPage = perPage
				}
			}
		}
	}

	if r.PerPage == 0 {
		r.PerPage = fallbackPerPage
	}
}

// NextListOptions returns ListOptions for the next page, carrying forward
// the server-reported PerPage so the page size established by the first
// response (including the API default when the caller passed PerPage == 0)
// stays consistent across pages. The second return value is false when
// there is no next page.
func (r *Response) NextListOptions() (ListOptions, bool) {
	if r.NextPage == 0 {
		return ListOptions{}, false
	}
	return ListOptions{Page: r.NextPage, PerPage: r.PerPage}, true
}

// splitLinkHeader splits a Link header into its comma-separated link
// segments, ignoring commas inside <...> URLs or quoted strings.
func splitLinkHeader(header string) []string {
	var segments []string
	var current strings.Builder
	inAngle := false
	inQuotes := false
	for _, ch := range header {
		switch {
		case ch == '"' && !inAngle:
			inQuotes = !inQuotes
			current.WriteRune(ch)
		case ch == '<' && !inQuotes:
			inAngle = true
			current.WriteRune(ch)
		case ch == '>' && !inQuotes:
			inAngle = false
			current.WriteRune(ch)
		case ch == ',' && !inAngle && !inQuotes:
			segments = append(segments, current.String())
			current.Reset()
		default:
			current.WriteRune(ch)
		}
	}
	if tail := strings.TrimSpace(current.String()); tail != "" {
		segments = append(segments, tail)
	}
	return segments
}
