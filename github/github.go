// Package github provides pagination helpers for GitHub REST list requests.
package github

import (
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/go-querystring/query"
)

// ListOptions can be embedded in endpoint-specific query options.
type ListOptions struct {
	Page int `url:"page,omitempty"`
	// PerPage is the requested page size. Zero leaves an existing size in
	// the URL alone, or lets GitHub choose its default if none is set.
	PerPage int `url:"per_page,omitempty"`
}

// AddOptions merges the non-omitted fields of opts into a request URL.
// It accepts ListOptions and structs embedding it, by value or pointer.
func AddOptions(rawURL string, opts any) (string, error) {
	return addOptions(rawURL, opts)
}

func addOptions(rawURL string, opts any) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	values, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", err
	}
	fields, err := query.Values(opts)
	if err != nil {
		return "", err
	}
	for key, entries := range fields {
		values[key] = entries
	}
	// A reused URL may itself contain per_page=0 or repeated page settings.
	for _, key := range []string{"page", "per_page"} {
		entries := values[key]
		values.Del(key)
		for _, s := range entries {
			if positiveInt(s) > 0 {
				values.Set(key, s)
				break
			}
		}
	}
	u.RawQuery = values.Encode()
	return u.String(), nil
}

// Response holds the numbered page links for a GitHub response.
// Missing page numbers are zero.
type Response struct {
	*http.Response
	NextPage, PrevPage, FirstPage, LastPage int
	nextPerPage                             int
}

// NewResponse reads pagination metadata without consuming the body.
func NewResponse(resp *http.Response) *Response {
	r := &Response{Response: resp}
	r.parsePagination()
	return r
}

// NextOptions returns a copy of current for the next request. A positive
// size on the next link takes priority over the caller's size. When both
// are absent, keep the size from the request URL, if any.
func (r *Response) NextOptions(current ListOptions) (ListOptions, bool) {
	if r.NextPage == 0 {
		return current, false
	}
	current.Page = r.NextPage
	if r.nextPerPage > 0 {
		current.PerPage = r.nextPerPage
	} else if current.PerPage == 0 && r.Response != nil && r.Request != nil && r.Request.URL != nil {
		current.PerPage = positiveInt(r.Request.URL.Query().Get("per_page"))
	}
	return current, true
}

func (r *Response) parsePagination() {
	r.NextPage, r.PrevPage, r.FirstPage, r.LastPage, r.nextPerPage = 0, 0, 0, 0, 0
	if r.Response == nil {
		return
	}
	for _, field := range r.Header.Values("Link") {
		for field != "" {
			var link string
			link, field = cutLink(field)
			q, relations := parsePageLink(link)
			page := positiveInt(q.Get("page"))
			if page == 0 {
				continue
			}
			for _, rel := range relations {
				switch strings.ToLower(rel) {
				case "next":
					r.NextPage, r.nextPerPage = page, positiveInt(q.Get("per_page"))
				case "prev":
					r.PrevPage = page
				case "first":
					r.FirstPage = page
				case "last":
					r.LastPage = page
				}
			}
		}
	}
}

func parsePageLink(link string) (url.Values, []string) {
	target, params, ok := strings.Cut(strings.TrimSpace(link), ">")
	if !ok || !strings.HasPrefix(target, "<") {
		return nil, nil
	}
	u, err := url.Parse(target[1:])
	if err != nil {
		return nil, nil
	}
	// Accept quoted parameters in any order, including multi-token rel.
	_, attrs, err := mime.ParseMediaType("link" + params)
	if err != nil {
		return nil, nil
	}
	return u.Query(), strings.Fields(attrs["rel"])
}

// cutLink only splits commas outside a URI reference or quoted parameter.
func cutLink(field string) (string, string) {
	var inURL, quoted, escaped bool
	for i, c := range field {
		switch {
		case escaped:
			escaped = false
		case inURL:
			inURL = c != '>'
		case quoted && c == '\\':
			escaped = true
		case c == '"':
			quoted = !quoted
		case !quoted && c == '<':
			inURL = true
		case !quoted && c == ',':
			return field[:i], field[i+1:]
		}
	}
	return field, ""
}

func positiveInt(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0
	}
	return n
}
