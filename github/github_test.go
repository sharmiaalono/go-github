package github

import (
	"net/url"
	"testing"
)

// issueListOptions mirrors the per-endpoint option structs that embed
// ListOptions; it keeps the embedding path covered by these tests.
type issueListOptions struct {
	ListOptions
	State string `url:"state,omitempty"`
}

func TestAddOptions(t *testing.T) {
	const baseURL = "https://api.github.com/repos/o/r/issues"

	tests := []struct {
		name string
		base string
		opts any
		want string
	}{
		{
			name: "per page zero omits per_page",
			base: baseURL,
			opts: &ListOptions{PerPage: 0},
			want: baseURL,
		},
		{
			name: "per page zero keeps an explicit page",
			base: baseURL,
			opts: &ListOptions{Page: 1, PerPage: 0},
			want: baseURL + "?page=1",
		},
		{
			name: "explicit per page is encoded",
			base: baseURL,
			opts: &ListOptions{Page: 2, PerPage: 50},
			want: baseURL + "?page=2&per_page=50",
		},
		{
			name: "negative per page is dropped like zero",
			base: baseURL,
			opts: &ListOptions{Page: 3, PerPage: -7},
			want: baseURL + "?page=3",
		},
		{
			name: "negative page is dropped too",
			base: baseURL,
			opts: &ListOptions{Page: -1, PerPage: -1},
			want: baseURL,
		},
		{
			name: "options embedded in a custom struct",
			base: baseURL,
			opts: &issueListOptions{ListOptions: ListOptions{Page: 4, PerPage: 0}, State: "open"},
			want: baseURL + "?page=4&state=open",
		},
		{
			name: "nil options leave the url untouched",
			base: baseURL + "?page=9",
			opts: (*ListOptions)(nil),
			want: baseURL + "?page=9",
		},
		{
			name: "zero per page keeps an inherited per_page",
			base: baseURL + "?per_page=100&page=3",
			opts: &ListOptions{},
			want: baseURL + "?page=3&per_page=100",
		},
		{
			name: "explicit per page replaces an inherited value once",
			base: baseURL + "?per_page=100",
			opts: &ListOptions{PerPage: 30},
			want: baseURL + "?per_page=30",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := addOptions(tt.base, tt.opts)
			if err != nil {
				t.Fatalf("addOptions(%q) returned error: %v", tt.base, err)
			}
			if got != tt.want {
				t.Fatalf("addOptions(%q) = %q, want %q", tt.base, got, tt.want)
			}

			u, err := url.Parse(got)
			if err != nil {
				t.Fatalf("addOptions(%q) produced an unparsable URL: %v", tt.base, err)
			}
			for key, values := range u.Query() {
				if len(values) > 1 {
					t.Errorf("query parameter %q appears %d times in %q", key, len(values), got)
				}
			}
		})
	}
}

func TestParsePagination(t *testing.T) {
	const u = "https://api.github.com/repos/o/r/issues"

	tests := []struct {
		name   string
		header string
		want   paginationLinks
	}{
		{
			name:   "empty header",
			header: "",
			want:   paginationLinks{},
		},
		{
			name:   "next and last with a server supplied per_page",
			header: `<` + u + `?per_page=30&page=2>; rel="next", <` + u + `?per_page=30&page=5>; rel="last"`,
			want:   paginationLinks{Next: 2, Last: 5},
		},
		{
			name:   "next without any per_page parameter",
			header: `<` + u + `?page=3>; rel="next"`,
			want:   paginationLinks{Next: 3},
		},
		{
			name:   "all four relations",
			header: `<` + u + `?page=1>; rel="first", <` + u + `?page=1>; rel="prev", <` + u + `?page=3>; rel="next", <` + u + `?page=7>; rel="last"`,
			want:   paginationLinks{Next: 3, Prev: 1, First: 1, Last: 7},
		},
		{
			name:   "unquoted rel",
			header: `<` + u + `?page=2>; rel=next`,
			want:   paginationLinks{Next: 2},
		},
		{
			name:   "rel is not the first attribute",
			header: `<` + u + `?page=2>; per_page=100; rel="next"`,
			want:   paginationLinks{Next: 2},
		},
		{
			name:   "relative target",
			header: `</repos/o/r/issues?page=2>; rel="next"`,
			want:   paginationLinks{Next: 2},
		},
		{
			name:   "relation without a page parameter is ignored",
			header: `<` + u + `?per_page=30>; rel="next"`,
			want:   paginationLinks{},
		},
		{
			name:   "malformed entries are skipped",
			header: `garbage, <` + u + `?page=2>; rel="next", , <not a url>; rel="last"`,
			want:   paginationLinks{Next: 2},
		},
		{
			name:   "non numeric page is ignored",
			header: `<` + u + `?page=abc>; rel="next"`,
			want:   paginationLinks{},
		},
		{
			name:   "rel is case insensitive",
			header: `<` + u + `?page=4>; rel="NEXT"`,
			want:   paginationLinks{Next: 4},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parsePagination(tt.header); got != tt.want {
				t.Fatalf("parsePagination(%q) = %+v, want %+v", tt.header, got, tt.want)
			}
		})
	}
}

func TestResponsePopulatePageValues(t *testing.T) {
	const u = "https://api.github.com/repos/o/r/issues"
	resp := &Response{}
	resp.Response = newTestResponse(`<` + u + `?page=2>; rel="next", <` + u + `?page=9>; rel="last"`)
	resp.populatePageValues()

	if resp.NextPage != 2 || resp.LastPage != 9 || resp.PrevPage != 0 || resp.FirstPage != 0 {
		t.Fatalf("populatePageValues() = next:%d prev:%d first:%d last:%d, want next:2 prev:0 first:0 last:9",
			resp.NextPage, resp.PrevPage, resp.FirstPage, resp.LastPage)
	}
}
