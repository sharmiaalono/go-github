// Copyright 2013 The go-github AUTHORS. All rights reserved.
//
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package github

import (
	"net/url"
	"testing"
)

func TestAddOptions(t *testing.T) {
	type customOptions struct {
		ListOptions
		State string `url:"state,omitempty"`
	}

	const base = "https://api.github.com/repos/o/r/issues"

	tests := []struct {
		name string
		url  string
		opts any
		want string
	}{
		{
			name: "nil options leave url untouched",
			url:  base,
			opts: nil,
			want: base,
		},
		{
			name: "typed nil options leave url untouched",
			url:  base,
			opts: (*ListOptions)(nil),
			want: base,
		},
		{
			name: "default per page is omitted",
			url:  base,
			opts: &ListOptions{Page: 1},
			want: base + "?page=1",
		},
		{
			name: "explicit per page is encoded",
			url:  base,
			opts: &ListOptions{Page: 2, PerPage: 50},
			want: base + "?page=2&per_page=50",
		},
		{
			name: "zero value options encode nothing",
			url:  base,
			opts: &ListOptions{},
			want: base,
		},
		{
			name: "non positive pagination values are dropped",
			url:  base,
			opts: &ListOptions{Page: -1, PerPage: -5},
			want: base,
		},
		{
			name: "reused options keep inherited per page",
			url:  base + "?page=1&per_page=30&state=all",
			opts: &ListOptions{Page: 2},
			want: base + "?page=2&per_page=30&state=all",
		},
		{
			name: "reused options replace inherited pagination",
			url:  base + "?page=1&per_page=30",
			opts: &ListOptions{Page: 2, PerPage: 50},
			want: base + "?page=2&per_page=50",
		},
		{
			name: "custom struct embedding list options",
			url:  base,
			opts: &customOptions{ListOptions: ListOptions{Page: 3}, State: "closed"},
			want: base + "?page=3&state=closed",
		},
		{
			name: "custom struct merges with inherited query",
			url:  base + "?page=1&per_page=30&state=open",
			opts: &customOptions{ListOptions: ListOptions{Page: 2}, State: "closed"},
			want: base + "?page=2&per_page=30&state=closed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := addOptions(tt.url, tt.opts)
			if err != nil {
				t.Fatalf("addOptions() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("addOptions() = %q, want %q", got, tt.want)
			}

			// Whatever the options, the merged URL must never carry a
			// duplicate pagination parameter.
			u, err := url.Parse(got)
			if err != nil {
				t.Fatalf("url.Parse(%q) error = %v", got, err)
			}
			for _, key := range []string{"page", "per_page"} {
				if n := len(u.Query()[key]); n > 1 {
					t.Errorf("%s appears %d times in %q, want at most 1", key, n, got)
				}
			}
		})
	}
}

func TestParsePagination(t *testing.T) {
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
			name:   "next with explicit per page",
			header: `<https://api.github.com/items?page=2&per_page=50>; rel="next"`,
			want:   paginationLinks{Next: 2, PerPage: 50},
		},
		{
			name:   "next with defaulted per page",
			header: `<https://api.github.com/items?page=2>; rel="next"`,
			want:   paginationLinks{Next: 2, PerPage: DefaultPerPage},
		},
		{
			name: "all relations with explicit per page",
			header: `<https://api.github.com/items?page=3&per_page=100>; rel="next", ` +
				`<https://api.github.com/items?page=1&per_page=100>; rel="prev", ` +
				`<https://api.github.com/items?page=1&per_page=100>; rel="first", ` +
				`<https://api.github.com/items?page=9&per_page=100>; rel="last"`,
			want: paginationLinks{Next: 3, Prev: 1, First: 1, Last: 9, PerPage: 100},
		},
		{
			name: "all relations with defaulted per page",
			header: `<https://api.github.com/items?page=3>; rel="next", ` +
				`<https://api.github.com/items?page=1>; rel="prev", ` +
				`<https://api.github.com/items?page=1>; rel="first", ` +
				`<https://api.github.com/items?page=9>; rel="last"`,
			want: paginationLinks{Next: 3, Prev: 1, First: 1, Last: 9, PerPage: DefaultPerPage},
		},
		{
			name:   "first relation without page normalizes to one",
			header: `<https://api.github.com/items?per_page=30>; rel="first"`,
			want:   paginationLinks{First: 1, PerPage: 30},
		},
		{
			name:   "unquoted rel parameter",
			header: `<https://api.github.com/items?page=4&per_page=10>; rel=next`,
			want:   paginationLinks{Next: 4, PerPage: 10},
		},
		{
			name:   "rel parameter is not the first attribute",
			header: `<https://api.github.com/items?page=5>; type="application/json"; rel="next"`,
			want:   paginationLinks{Next: 5, PerPage: DefaultPerPage},
		},
		{
			name:   "multiple relations in one rel value",
			header: `<https://api.github.com/items?page=7&per_page=25>; rel="next last"`,
			want:   paginationLinks{Next: 7, Last: 7, PerPage: 25},
		},
		{
			name:   "comma inside url is not a link separator",
			header: `<https://api.github.com/items?q=repo:a/b,lang:go&page=4>; rel="next"`,
			want:   paginationLinks{Next: 4, PerPage: DefaultPerPage},
		},
		{
			name:   "malformed entries are ignored",
			header: `garbage, <https://api.github.com/items?page=5>; rel="next", <not-a-link>; rel="last"`,
			want:   paginationLinks{Next: 5, PerPage: DefaultPerPage},
		},
		{
			name:   "non positive page is ignored",
			header: `<https://api.github.com/items?page=0>; rel="next"`,
			want:   paginationLinks{},
		},
		{
			name:   "cursor link without page carries no pagination",
			header: `<https://api.github.com/items?cursor=abc>; rel="next"`,
			want:   paginationLinks{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parsePagination(tt.header)
			if got != tt.want {
				t.Errorf("parsePagination(%q) = %+v, want %+v", tt.header, got, tt.want)
			}
		})
	}
}

// TestResponseHelpersIndependentOfPerPage covers every Response helper with a
// Link header that names per_page explicitly and one where the server
// defaulted it. Both must produce the same page number for each helper.
func TestResponseHelpersIndependentOfPerPage(t *testing.T) {
	helpers := []struct {
		rel string
		get func(*Response) int
	}{
		{"next", func(r *Response) int { return r.NextPage }},
		{"prev", func(r *Response) int { return r.PrevPage }},
		{"first", func(r *Response) int { return r.FirstPage }},
		{"last", func(r *Response) int { return r.LastPage }},
	}

	for _, h := range helpers {
		t.Run(h.rel, func(t *testing.T) {
			headers := map[string]string{
				"explicit per page":  `<https://api.github.com/items?page=4&per_page=50>; rel="` + h.rel + `"`,
				"defaulted per page": `<https://api.github.com/items?page=4>; rel="` + h.rel + `"`,
			}
			for name, header := range headers {
				t.Run(name, func(t *testing.T) {
					r := &Response{}
					r.populatePageValuesFrom(header)
					if got := h.get(r); got != 4 {
						t.Errorf("%s = %d, want 4", h.rel, got)
					}
					wantPerPage := DefaultPerPage
					if name == "explicit per page" {
						wantPerPage = 50
					}
					if r.PerPage != wantPerPage {
						t.Errorf("PerPage = %d, want %d", r.PerPage, wantPerPage)
					}
				})
			}
		})
	}
}
