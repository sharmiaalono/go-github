package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// DefaultPerPage is the GitHub API's default page size, applied when a
// request omits per_page (ListOptions.PerPage == 0).
const DefaultPerPage = 30

// ListOptions specifies the optional parameters to various List methods
// that support pagination.
type ListOptions struct {
	// Page is the page number to retrieve. Page values start at 1.
	// A value of 0 omits the 'page' parameter, so the API serves page 1.
	Page int `url:"page,omitempty"`

	// PerPage is the number of results to include per page.
	// A value of 0 omits the 'per_page' parameter from the request,
	// relying on the GitHub API's default (DefaultPerPage). Use
	// EffectivePerPage, or Response.PerPage from the previous response,
	// to carry the server's page size into subsequent requests.
	PerPage int `url:"per_page,omitempty"`
}

// EffectivePerPage returns the page size a request with these options
// will actually use: PerPage when set, otherwise the API default that
// applies when per_page is omitted. This keeps client-side bookkeeping
// consistent with the page sizes the server returns.
func (o ListOptions) EffectivePerPage() int {
	if o.PerPage > 0 {
		return o.PerPage
	}
	return DefaultPerPage
}

// Response wraps an http.Response with pagination fields extracted from
// the Link header.
type Response struct {
	*http.Response

	NextPage  int
	PrevPage  int
	FirstPage int
	LastPage  int

	// PerPage is the effective page size reported by the server in the
	// Link header. It is populated even when the request omitted
	// per_page (PerPage == 0), so callers can pass it into the next
	// request's ListOptions to keep page sizes consistent. It is 0 only
	// when the Link header carries no per_page at all.
	PerPage int

	NextPageURL  string
	PrevPageURL  string
	FirstPageURL string
	LastPageURL  string
}

// NewResponse creates a Response from an http.Response and populates its
// pagination fields from the Link header.
func NewResponse(r *http.Response) *Response {
	response := &Response{Response: r}
	response.PopulatePagination()
	return response
}

// PopulatePagination parses the Link header and fills the pagination
// fields, including PerPage whenever any link carries per_page.
func (r *Response) PopulatePagination() {
	if r.Response == nil {
		return
	}
	for _, header := range r.Header[http.CanonicalHeaderKey("Link")] {
		for _, link := range splitLinkHeader(header) {
			r.parseLink(link)
		}
	}
}

// splitLinkHeader splits a Link header into individual link-values,
// ignoring commas inside the <...> URI.
func splitLinkHeader(header string) []string {
	var links []string
	depth := 0
	start := 0
	for i, c := range header {
		switch c {
		case '<':
			depth++
		case '>':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				links = append(links, header[start:i])
				start = i + 1
			}
		}
	}
	links = append(links, header[start:])
	return links
}

func (r *Response) parseLink(link string) {
	segments := strings.Split(link, ";")
	if len(segments) < 2 {
		return
	}
	uri := strings.TrimSpace(segments[0])
	if !strings.HasPrefix(uri, "<") || !strings.HasSuffix(uri, ">") {
		return
	}
	uri = uri[1 : len(uri)-1]

	rel := ""
	for _, param := range segments[1:] {
		param = strings.TrimSpace(param)
		if strings.HasPrefix(param, "rel=") {
			rel = strings.Trim(strings.TrimPrefix(param, "rel="), `"`)
		}
	}
	if rel == "" {
		return
	}

	parsed, err := url.Parse(uri)
	if err != nil {
		return
	}
	query := parsed.Query()

	// Capture per_page from any rel, before the page check: the server
	// may report the effective page size even on links without page.
	if pp, err := strconv.Atoi(query.Get("per_page")); err == nil && pp > 0 {
		r.PerPage = pp
	}

	page, err := strconv.Atoi(query.Get("page"))
	if err != nil {
		return
	}
	switch rel {
	case "next":
		r.NextPage, r.NextPageURL = page, uri
	case "prev":
		r.PrevPage, r.PrevPageURL = page, uri
	case "first":
		r.FirstPage, r.FirstPageURL = page, uri
	case "last":
		r.LastPage, r.LastPageURL = page, uri
	}
}
