// Copyright 2013 The go-github AUTHORS. All rights reserved.
//
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// requestLog records the query of every request a test server receives.
type requestLog struct {
	mu      sync.Mutex
	queries []url.Values
}

func (l *requestLog) record(q url.Values) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.queries = append(l.queries, q)
}

func (l *requestLog) all() []url.Values {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]url.Values(nil), l.queries...)
}

// linkHeader builds a Link header for a paginated endpoint. When
// includePerPage is false the URLs only carry page, the way a server responds
// when the client left per_page at its default.
func linkHeader(base string, page, last, perPage int, includePerPage bool) string {
	var links []string
	add := func(rel string, p int) {
		if p < 1 || p > last {
			return
		}
		target := fmt.Sprintf("%s?page=%d", base, p)
		if includePerPage {
			target += fmt.Sprintf("&per_page=%d", perPage)
		}
		links = append(links, fmt.Sprintf("<%s>; rel=%q", target, rel))
	}
	add("next", page+1)
	add("prev", page-1)
	add("first", 1)
	add("last", last)
	return strings.Join(links, ", ")
}

func pageOf(r *http.Request) int {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page == 0 {
		page = 1
	}
	return page
}

// checkSingleValues asserts that no query parameter appears twice.
func checkSingleValues(t *testing.T, q url.Values) {
	t.Helper()
	for key, values := range q {
		if len(values) > 1 {
			t.Errorf("parameter %q appears %d times in %v, want at most 1", key, len(values), q)
		}
	}
}

// TestIssuesListByRepoDefaultPerPage walks every page of Issues.ListByRepo
// while reusing one IssueListOptions value and leaving PerPage at 0. The server
// paginates with its own default page size and omits per_page from its Link
// headers. Every request must keep the endpoint parameters, no request may
// grow a per_page parameter, and Response.PerPage must report the normalized
// default so the helpers stay consistent.
func TestIssuesListByRepoDefaultPerPage(t *testing.T) {
	const total = 65
	const perPage = DefaultPerPage
	var log requestLog

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.record(r.URL.Query())
		page := pageOf(r)
		last := (total + perPage - 1) / perPage
		if link := linkHeader("http://"+r.Host+r.URL.Path, page, last, perPage, false); link != "" {
			w.Header().Set("Link", link)
		}
		start := (page - 1) * perPage
		end := min(start+perPage, total)
		issues := make([]map[string]any, 0, end-start)
		for i := start; i < end; i++ {
			issues = append(issues, map[string]any{"number": i + 1, "title": fmt.Sprintf("issue-%d", i+1), "state": "open"})
		}
		_ = json.NewEncoder(w).Encode(issues)
	}))
	defer srv.Close()

	client := NewClient(srv.Client())
	client.BaseURL, _ = url.Parse(srv.URL + "/")

	opts := &IssueListOptions{State: "open"}
	var numbers []int
	pages := 0
	for {
		issues, resp, err := client.Issues.ListByRepo(context.Background(), "octocat", "hello-world", opts)
		if err != nil {
			t.Fatalf("ListByRepo() error = %v", err)
		}
		pages++
		if resp.PerPage != DefaultPerPage {
			t.Errorf("page %d: Response.PerPage = %d, want normalized %d", pages, resp.PerPage, DefaultPerPage)
		}
		for _, issue := range issues {
			if issue.Number != nil {
				numbers = append(numbers, *issue.Number)
			}
		}
		if resp.NextPage == 0 {
			break
		}
		if resp.NextPage <= pageOfRequest(t, log.all()[len(log.all())-1]) {
			t.Fatalf("NextPage = %d did not advance", resp.NextPage)
		}
		opts.Page = resp.NextPage
		if pages > 10 {
			t.Fatal("pagination did not terminate")
		}
	}

	want := make([]int, total)
	for i := range want {
		want[i] = i + 1
	}
	if fmt.Sprint(numbers) != fmt.Sprint(want) {
		t.Errorf("collected issue numbers = %v, want %v", numbers, want)
	}
	queries := log.all()
	if len(queries) != 3 {
		t.Fatalf("server saw %d requests, want 3", len(queries))
	}
	for i, q := range queries {
		checkSingleValues(t, q)
		if q.Get("state") != "open" {
			t.Errorf("request %d lost state=open: %v", i+1, q)
		}
		if _, ok := q["per_page"]; ok {
			t.Errorf("request %d sent per_page while PerPage is 0: %v", i+1, q)
		}
		wantPage := strconv.Itoa(i + 1)
		if i == 0 {
			// Page 0 is omitted, so the server sees no page parameter.
			wantPage = ""
		}
		if got := q.Get("page"); got != wantPage {
			t.Errorf("request %d page = %q, want %q", i+1, got, wantPage)
		}
	}
}

func pageOfRequest(t *testing.T, q url.Values) int {
	t.Helper()
	page, _ := strconv.Atoi(q.Get("page"))
	return page
}

// TestRepositoriesListExplicitPerPage walks a paginated Repositories.List with
// an explicit PerPage, making sure the page size survives on every request and
// is never duplicated.
func TestRepositoriesListExplicitPerPage(t *testing.T) {
	const total = 120
	const perPage = 50
	var log requestLog

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.record(r.URL.Query())
		page := pageOf(r)
		last := (total + perPage - 1) / perPage
		if link := linkHeader("http://"+r.Host+r.URL.Path, page, last, perPage, true); link != "" {
			w.Header().Set("Link", link)
		}
		start := (page - 1) * perPage
		end := min(start+perPage, total)
		repos := make([]map[string]any, 0, end-start)
		for i := start; i < end; i++ {
			repos = append(repos, map[string]any{"id": i + 1, "name": fmt.Sprintf("repo-%d", i+1)})
		}
		_ = json.NewEncoder(w).Encode(repos)
	}))
	defer srv.Close()

	client := NewClient(srv.Client())
	client.BaseURL, _ = url.Parse(srv.URL + "/")

	opts := &ListOptions{PerPage: perPage}
	seen := 0
	pages := 0
	for {
		repos, resp, err := client.Repositories.List(context.Background(), "octocat", opts)
		if err != nil {
			t.Fatalf("List() error = %v", err)
		}
		pages++
		seen += len(repos)
		if resp.PerPage != perPage {
			t.Errorf("page %d: Response.PerPage = %d, want %d", pages, resp.PerPage, perPage)
		}
		if resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
		if pages > 10 {
			t.Fatal("pagination did not terminate")
		}
	}

	if seen != total {
		t.Errorf("collected %d repositories, want %d", seen, total)
	}
	for i, q := range log.all() {
		checkSingleValues(t, q)
		if got := q["per_page"]; len(got) != 1 || got[0] != strconv.Itoa(perPage) {
			t.Errorf("request %d per_page = %v, want [%d]", i+1, got, perPage)
		}
		wantPage := strconv.Itoa(i + 1)
		if i == 0 {
			wantPage = ""
		}
		if got := q.Get("page"); got != wantPage {
			t.Errorf("request %d page = %q, want %q", i+1, got, wantPage)
		}
	}
}

// TestPullsListReusedOptionsKeepQueryParams reuses a PullRequestListOptions
// across pages and checks that endpoint parameters survive while pagination
// parameters are updated, never appended.
func TestPullsListReusedOptionsKeepQueryParams(t *testing.T) {
	const total = 5
	const perPage = 2
	var log requestLog

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.record(r.URL.Query())
		page := pageOf(r)
		last := (total + perPage - 1) / perPage
		if link := linkHeader("http://"+r.Host+r.URL.Path, page, last, perPage, true); link != "" {
			w.Header().Set("Link", link)
		}
		start := (page - 1) * perPage
		end := min(start+perPage, total)
		pulls := make([]map[string]any, 0, end-start)
		for i := start; i < end; i++ {
			pulls = append(pulls, map[string]any{"number": i + 1, "title": fmt.Sprintf("pr-%d", i+1)})
		}
		_ = json.NewEncoder(w).Encode(pulls)
	}))
	defer srv.Close()

	client := NewClient(srv.Client())
	client.BaseURL, _ = url.Parse(srv.URL + "/")

	opts := &PullRequestListOptions{State: "closed", Sort: "updated"}
	pages := 0
	for {
		_, resp, err := client.Pulls.List(context.Background(), "octocat", "hello-world", opts)
		if err != nil {
			t.Fatalf("List() error = %v", err)
		}
		pages++
		if resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
		if pages > 10 {
			t.Fatal("pagination did not terminate")
		}
	}

	for i, q := range log.all() {
		checkSingleValues(t, q)
		if q.Get("state") != "closed" || q.Get("sort") != "updated" {
			t.Errorf("request %d lost endpoint parameters: %v", i+1, q)
		}
		wantPage := strconv.Itoa(i + 1)
		if i == 0 {
			wantPage = ""
		}
		if got := q.Get("page"); got != wantPage {
			t.Errorf("request %d page = %q, want %q", i+1, got, wantPage)
		}
	}
}

// TestNextPageRequestFromLinkHeaderURL reuses ListOptions against the URL from
// a Link header, the pattern from issue #5, and checks that the rebuilt URL
// keeps its other parameters without duplicating page or per_page.
func TestNextPageRequestFromLinkHeaderURL(t *testing.T) {
	header := `<https://api.github.com/repos/o/r/issues?page=2&per_page=30&state=all>; rel="next"`
	var resp Response
	resp.populatePageValuesFrom(header)
	if resp.NextPage != 2 {
		t.Fatalf("NextPage = %d, want 2", resp.NextPage)
	}

	target := "https://api.github.com/repos/o/r/issues?page=2&per_page=30&state=all"
	opts := &ListOptions{Page: resp.NextPage}
	got, err := addOptions(target, opts)
	if err != nil {
		t.Fatalf("addOptions() error = %v", err)
	}
	u, err := url.Parse(got)
	if err != nil {
		t.Fatalf("url.Parse(%q) error = %v", got, err)
	}
	q := u.Query()
	checkSingleValues(t, q)
	if q.Get("page") != "2" || q.Get("per_page") != "30" || q.Get("state") != "all" {
		t.Errorf("rebuilt query = %v, want page=2&per_page=30&state=all", q)
	}
}
