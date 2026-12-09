package github

import (
	"net/http"
	"net/url"
	"testing"
)

func TestAddOptions_PerPageZeroAndExplicit(t *testing.T) {
	tests := []struct {
		name    string
		rawURL  string
		opts    any
		wantURL string
	}{
		{
			name:    "page 1 with PerPage 0 omits per_page",
			rawURL:  "repos/octocat/hello-world/issues",
			opts:    &ListOptions{Page: 1, PerPage: 0},
			wantURL: "repos/octocat/hello-world/issues?page=1",
		},
		{
			name:    "page 2 with PerPage 50 includes both parameters",
			rawURL:  "repos/octocat/hello-world/issues",
			opts:    &ListOptions{Page: 2, PerPage: 50},
			wantURL: "repos/octocat/hello-world/issues?page=2&per_page=50",
		},
		{
			name:    "zero ListOptions leaves URL clean",
			rawURL:  "users/octocat/repos",
			opts:    &ListOptions{Page: 0, PerPage: 0},
			wantURL: "users/octocat/repos",
		},
		{
			name:    "negative PerPage is omitted",
			rawURL:  "users/octocat/repos",
			opts:    &ListOptions{Page: 3, PerPage: -10},
			wantURL: "users/octocat/repos?page=3",
		},
		{
			name:    "nil opts returns original URL",
			rawURL:  "users/octocat/repos",
			opts:    nil,
			wantURL: "users/octocat/repos",
		},
		{
			name:    "typed nil pointer returns original URL",
			rawURL:  "users/octocat/repos",
			opts:    (*ListOptions)(nil),
			wantURL: "users/octocat/repos",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := addOptions(tc.rawURL, tc.opts)
			if err != nil {
				t.Fatalf("addOptions(%q) returned unexpected error: %v", tc.rawURL, err)
			}
			if got != tc.wantURL {
				t.Fatalf("addOptions(%q) = %q, want %q", tc.rawURL, got, tc.wantURL)
			}
		})
	}
}

func TestAddOptions_PreservesExistingQueryParamsWithoutConflicts(t *testing.T) {
	tests := []struct {
		name    string
		rawURL  string
		opts    any
		wantURL string
	}{
		{
			name:    "rebuilding Link URL with PerPage 0 retains existing per_page and filters",
			rawURL:  "repos/octocat/hello-world/issues?per_page=30&state=open",
			opts:    &ListOptions{Page: 2, PerPage: 0},
			wantURL: "repos/octocat/hello-world/issues?page=2&per_page=30&state=open",
		},
		{
			name:    "explicit Page and PerPage replace existing values without duplicates",
			rawURL:  "repos/octocat/hello-world/issues?page=1&per_page=30&state=open",
			opts:    &ListOptions{Page: 2, PerPage: 50},
			wantURL: "repos/octocat/hello-world/issues?page=2&per_page=50&state=open",
		},
		{
			name:    "explicit per_page=0 in source URL is removed when PerPage is 0",
			rawURL:  "repos/octocat/hello-world/issues?page=1&per_page=0&state=open",
			opts:    &ListOptions{Page: 2, PerPage: 0},
			wantURL: "repos/octocat/hello-world/issues?page=2&state=open",
		},
		{
			name:   "embedded RepositoryListOptions with PerPage 0 omits per_page and keeps filters",
			rawURL: "users/octocat/repos",
			opts: &RepositoryListOptions{
				Type:        "owner",
				Sort:        "updated",
				ListOptions: ListOptions{Page: 2, PerPage: 0},
			},
			wantURL: "users/octocat/repos?page=2&sort=updated&type=owner",
		},
		{
			name:   "embedded IssueListByRepoOptions with explicit PerPage encodes all fields",
			rawURL: "repos/octocat/hello-world/issues",
			opts: &IssueListByRepoOptions{
				State:       "open",
				Labels:      []string{"bug", "p1"},
				ListOptions: ListOptions{Page: 3, PerPage: 25},
			},
			wantURL: "repos/octocat/hello-world/issues?labels=bug%2Cp1&page=3&per_page=25&state=open",
		},
		{
			name:   "embedded PullRequestListOptions with PerPage 0 preserves base and state",
			rawURL: "repos/octocat/hello-world/pulls",
			opts: &PullRequestListOptions{
				State:       "closed",
				Base:        "main",
				ListOptions: ListOptions{Page: 1, PerPage: 0},
			},
			wantURL: "repos/octocat/hello-world/pulls?base=main&page=1&state=closed",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := addOptions(tc.rawURL, tc.opts)
			if err != nil {
				t.Fatalf("addOptions(%q) returned unexpected error: %v", tc.rawURL, err)
			}
			if got != tc.wantURL {
				t.Fatalf("addOptions(%q) = %q, want %q", tc.rawURL, got, tc.wantURL)
			}
		})
	}
}

func TestParsePagination_LinkHeaders(t *testing.T) {
	tests := []struct {
		name         string
		linkHeaders  []string
		requestURL   string
		wantNext     int
		wantPrev     int
		wantFirst    int
		wantLast     int
		wantPerPage  int
		wantNextSize int
	}{
		{
			name: "Link header without per_page when PerPage was omitted or 0",
			linkHeaders: []string{
				`<https://api.github.com/repos/o/r/issues?page=3>; rel="next", <https://api.github.com/repos/o/r/issues?page=5>; rel="last", <https://api.github.com/repos/o/r/issues?page=1>; rel="first", <https://api.github.com/repos/o/r/issues?page=1>; rel="prev"`,
			},
			requestURL:   "https://api.github.com/repos/o/r/issues?page=2",
			wantNext:     3,
			wantPrev:     1,
			wantFirst:    1,
			wantLast:     5,
			wantPerPage:  0,
			wantNextSize: 0,
		},
		{
			name: "Link header with server-inserted per_page=30 after PerPage 0 request",
			linkHeaders: []string{
				`<https://api.github.com/repos/o/r/issues?page=2&per_page=30>; rel="next", <https://api.github.com/repos/o/r/issues?page=4&per_page=30>; rel="last"`,
			},
			requestURL:   "https://api.github.com/repos/o/r/issues?page=1",
			wantNext:     2,
			wantPrev:     0,
			wantFirst:    0,
			wantLast:     4,
			wantPerPage:  30,
			wantNextSize: 30,
		},
		{
			name: "Link header with per_page=0 still parses page numbers cleanly",
			linkHeaders: []string{
				`<https://api.github.com/repos/o/r/issues?page=2&per_page=0>; rel="next", <https://api.github.com/repos/o/r/issues?page=6&per_page=0>; rel="last"`,
			},
			requestURL:   "https://api.github.com/repos/o/r/issues",
			wantNext:     2,
			wantPrev:     0,
			wantFirst:    0,
			wantLast:     6,
			wantPerPage:  0,
			wantNextSize: 0,
		},
		{
			name: "multiple Link headers with extra parameters and commas inside query",
			linkHeaders: []string{
				`<https://api.github.com/repos/o/r/issues?labels=bug,docs&page=4&per_page=50>; title="next, page"; rel="next"`,
				`<https://api.github.com/repos/o/r/issues?labels=bug,docs&page=2&per_page=50>; rel=prev`,
				`</repos/o/r/issues?page=1&per_page=50>; rel="first"`,
				`</repos/o/r/issues?page=10&per_page=50>; rel="last"`,
			},
			requestURL:   "https://api.github.com/repos/o/r/issues?page=3&per_page=50",
			wantNext:     4,
			wantPrev:     2,
			wantFirst:    1,
			wantLast:     10,
			wantPerPage:  50,
			wantNextSize: 50,
		},
		{
			name: "falls back to request per_page when Link header omits per_page",
			linkHeaders: []string{
				`<https://api.github.com/repos/o/r/issues?page=2>; rel="next"`,
			},
			requestURL:   "https://api.github.com/repos/o/r/issues?page=1&per_page=40",
			wantNext:     2,
			wantPrev:     0,
			wantFirst:    0,
			wantLast:     0,
			wantPerPage:  40,
			wantNextSize: 0,
		},
		{
			name: "malformed link entries and non-numeric page values are ignored safely",
			linkHeaders: []string{
				`invalid-entry, <https://api.github.com/repos/o/r/issues?page=abc>; rel="next", <https://api.github.com/repos/o/r/issues?page=9&per_page=25>; rel="last"`,
			},
			requestURL:   "https://api.github.com/repos/o/r/issues",
			wantNext:     0,
			wantPrev:     0,
			wantFirst:    0,
			wantLast:     9,
			wantPerPage:  25,
			wantNextSize: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reqURL, err := url.Parse(tc.requestURL)
			if err != nil {
				t.Fatalf("failed to parse test requestURL: %v", err)
			}
			httpResp := &http.Response{
				Header:  make(http.Header),
				Request: &http.Request{URL: reqURL},
			}
			for _, h := range tc.linkHeaders {
				httpResp.Header.Add("Link", h)
			}

			resp := newResponse(httpResp)
			if resp.NextPage != tc.wantNext {
				t.Errorf("NextPage = %d, want %d", resp.NextPage, tc.wantNext)
			}
			if resp.PrevPage != tc.wantPrev {
				t.Errorf("PrevPage = %d, want %d", resp.PrevPage, tc.wantPrev)
			}
			if resp.FirstPage != tc.wantFirst {
				t.Errorf("FirstPage = %d, want %d", resp.FirstPage, tc.wantFirst)
			}
			if resp.LastPage != tc.wantLast {
				t.Errorf("LastPage = %d, want %d", resp.LastPage, tc.wantLast)
			}
			if resp.PerPage != tc.wantPerPage {
				t.Errorf("PerPage = %d, want %d", resp.PerPage, tc.wantPerPage)
			}
			if resp.NextPerPage != tc.wantNextSize {
				t.Errorf("NextPerPage = %d, want %d", resp.NextPerPage, tc.wantNextSize)
			}
		})
	}
}

func TestResponse_NextListOptions(t *testing.T) {
	t.Run("adopts server per_page when caller used PerPage 0", func(t *testing.T) {
		orig := &ListOptions{Page: 1, PerPage: 0}
		resp := &Response{NextPage: 2, NextPerPage: 30, PerPage: 30}

		next := resp.NextListOptions(orig)
		if next.Page != 2 || next.PerPage != 30 {
			t.Fatalf("NextListOptions = %+v, want {Page:2 PerPage:30}", next)
		}
		if orig.Page != 1 || orig.PerPage != 0 {
			t.Fatalf("orig ListOptions was mutated: %+v", orig)
		}
	})

	t.Run("keeps PerPage 0 when neither caller nor Link specified per_page", func(t *testing.T) {
		orig := &ListOptions{Page: 1, PerPage: 0}
		resp := &Response{NextPage: 2}

		next := resp.NextListOptions(orig)
		if next.Page != 2 || next.PerPage != 0 {
			t.Fatalf("NextListOptions = %+v, want {Page:2 PerPage:0}", next)
		}
	})

	t.Run("preserves explicit caller PerPage", func(t *testing.T) {
		orig := &ListOptions{Page: 1, PerPage: 50}
		resp := &Response{NextPage: 2, NextPerPage: 30, PerPage: 30}

		next := resp.NextListOptions(orig)
		if next.Page != 2 || next.PerPage != 50 {
			t.Fatalf("NextListOptions = %+v, want {Page:2 PerPage:50}", next)
		}
	})

	t.Run("handles nil input options", func(t *testing.T) {
		resp := &Response{NextPage: 3, PerPage: 25}

		next := resp.NextListOptions(nil)
		if next.Page != 3 || next.PerPage != 25 {
			t.Fatalf("NextListOptions(nil) = %+v, want {Page:3 PerPage:25}", next)
		}
	})
}
