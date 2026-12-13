package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// newTestResponse builds a minimal http.Response carrying only a Link header,
// which is all that Response.populatePageValues reads.
func newTestResponse(linkHeader string) *http.Response {
	req, _ := http.NewRequest(http.MethodGet, "https://api.github.com/", nil)
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Link": []string{linkHeader}},
		Request:    req,
		Body:       http.NoBody,
	}
}

// paginationServer serves a synthetic list of repositories across pages and
// emits the same Link header shape GitHub does: every relation carries the
// effective per_page, even when the caller never sent one.
func paginationServer(pageSize, pages int, seen *[]url.Values) *httptest.Server {
	handler := func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r.URL.Query())

		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page == 0 {
			page = 1
		}

		effectivePerPage := r.URL.Query().Get("per_page")
		if effectivePerPage == "" {
			effectivePerPage = strconv.Itoa(pageSize)
		}
		linkFor := func(p int, rel string) string {
			return fmt.Sprintf("<http://%s%s?per_page=%s&page=%d>; rel=%q", r.Host, r.URL.Path, effectivePerPage, p, rel)
		}

		var links []string
		if page < pages {
			links = append(links, linkFor(page+1, "next"))
		}
		if page > 1 {
			links = append(links, linkFor(page-1, "prev"))
		}
		links = append(links, linkFor(1, "first"))
		if pages > 1 {
			links = append(links, linkFor(pages, "last"))
		}
		w.Header().Set("Link", strings.Join(links, ", "))
		w.Header().Set("Content-Type", "application/json")

		repos := make([]*Repository, 0, pageSize)
		for i := 0; i < pageSize; i++ {
			id := int64((page-1)*pageSize + i + 1)
			name := fmt.Sprintf("repo-%d", id)
			repos = append(repos, &Repository{ID: &id, Name: &name})
		}
		if err := json.NewEncoder(w).Encode(repos); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	}
	return httptest.NewServer(http.HandlerFunc(handler))
}

func repoName(repo *Repository) string {
	if repo == nil || repo.Name == nil {
		return ""
	}
	return *repo.Name
}

// TestRepositoriesListFollowsPaginationWithZeroPerPage is the end-to-end case
// from the issue: ListOptions.PerPage stays 0, so per_page is never sent, the
// server answers with its own default page size and a Link header that carries
// per_page, and walking Response.NextPage must keep returning consistent pages.
func TestRepositoriesListFollowsPaginationWithZeroPerPage(t *testing.T) {
	var seen []url.Values
	srv := paginationServer(3, 3, &seen)
	defer srv.Close()

	client := NewClient(srv.Client())
	baseURL, err := url.Parse(srv.URL + "/")
	if err != nil {
		t.Fatalf("parsing test server URL: %v", err)
	}
	client.BaseURL = baseURL

	ctx := context.Background()
	opts := &ListOptions{} // PerPage stays 0: the server default (3 here) applies.

	var names []string
	requests := 0
	for {
		repos, resp, err := client.Repositories.List(ctx, "acme", opts)
		if err != nil {
			t.Fatalf("page %d: %v", requests+1, err)
		}
		requests++
		for _, repo := range repos {
			names = append(names, repoName(repo))
		}
		if resp.LastPage != 3 {
			t.Errorf("page %d: LastPage = %d, want 3", requests, resp.LastPage)
		}
		if resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
	}

	if len(names) != 9 {
		t.Fatalf("collected %d repositories across the pages, want 9: %v", len(names), names)
	}
	if requests != 3 {
		t.Fatalf("followed %d requests, want 3", requests)
	}

	wantPages := []string{"", "2", "3"}
	for i, query := range seen {
		if _, ok := query["per_page"]; ok {
			t.Errorf("request %d sent per_page=%q while PerPage was 0 (query: %q)",
				i+1, query.Get("per_page"), query.Encode())
		}
		if got := query.Get("page"); got != wantPages[i] {
			t.Errorf("request %d requested page %q, want %q", i+1, got, wantPages[i])
		}
	}
}

// TestRepositoriesListKeepsExplicitPerPageAcrossPages covers the other half of
// the contract: when the caller does ask for a page size, every follow-up
// request keeps asking for it.
func TestRepositoriesListKeepsExplicitPerPageAcrossPages(t *testing.T) {
	var seen []url.Values
	srv := paginationServer(2, 2, &seen)
	defer srv.Close()

	client := NewClient(srv.Client())
	baseURL, _ := url.Parse(srv.URL + "/")
	client.BaseURL = baseURL

	ctx := context.Background()
	opts := &ListOptions{PerPage: 2}

	requests := 0
	for {
		_, resp, err := client.Repositories.List(ctx, "acme", opts)
		if err != nil {
			t.Fatalf("page %d: %v", requests+1, err)
		}
		requests++
		if resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
	}

	if requests != 2 {
		t.Fatalf("followed %d requests, want 2", requests)
	}
	for i, query := range seen {
		if got := query.Get("per_page"); got != "2" {
			t.Errorf("request %d sent per_page=%q, want %q", i+1, got, "2")
		}
	}
}

// TestIssuesListByRepoPaginatesWithZeroPerPage runs the same walk over the
// issues endpoint, whose option struct is a plain *ListOptions as well.
func TestIssuesListByRepoPaginatesWithZeroPerPage(t *testing.T) {
	issueServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page == 0 {
			page = 1
		}
		if _, ok := r.URL.Query()["per_page"]; ok {
			t.Errorf("issues request sent per_page while PerPage was 0: %q", r.URL.Query().Encode())
		}
		if page < 2 {
			w.Header().Set("Link", fmt.Sprintf("<http://%s%s?per_page=2&page=2>; rel=%q", r.Host, r.URL.Path, "next"))
		}
		w.Header().Set("Content-Type", "application/json")
		number := (page-1)*2 + 1
		issues := []*Issue{
			{Number: &number, Title: new(string)},
		}
		second := number + 1
		issues = append(issues, &Issue{Number: &second, Title: new(string)})
		if err := json.NewEncoder(w).Encode(issues); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	}))
	defer issueServer.Close()

	client := NewClient(issueServer.Client())
	baseURL, _ := url.Parse(issueServer.URL + "/")
	client.BaseURL = baseURL

	ctx := context.Background()
	opts := &ListOptions{}

	var numbers []int
	requests := 0
	for {
		issues, resp, err := client.Issues.ListByRepo(ctx, "o", "r", opts)
		if err != nil {
			t.Fatalf("page %d: %v", requests+1, err)
		}
		requests++
		for _, issue := range issues {
			numbers = append(numbers, *issue.Number)
		}
		if resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
	}

	want := []int{1, 2, 3, 4}
	if len(numbers) != len(want) {
		t.Fatalf("collected issue numbers %v, want %v", numbers, want)
	}
	for i := range want {
		if numbers[i] != want[i] {
			t.Fatalf("collected issue numbers %v, want %v", numbers, want)
		}
	}
}

// TestRebuildNextPageURLFromLinkHeader checks that a request URL rebuilt from a
// Link header cannot end up with two per_page values or a dropped page.
func TestRebuildNextPageURLFromLinkHeader(t *testing.T) {
	const linkURL = "https://api.github.com/repos/o/r/issues?per_page=30&page=2"

	got, err := addOptions(linkURL, &ListOptions{Page: 2, PerPage: 0})
	if err != nil {
		t.Fatalf("addOptions returned error: %v", err)
	}

	u, err := url.Parse(got)
	if err != nil {
		t.Fatalf("parsing rebuilt URL: %v", err)
	}
	query := u.Query()
	if values := query["per_page"]; len(values) != 1 || values[0] != "30" {
		t.Errorf("rebuilt URL per_page = %v, want exactly one value of 30 (url: %q)", values, got)
	}
	if values := query["page"]; len(values) != 1 || values[0] != "2" {
		t.Errorf("rebuilt URL page = %v, want exactly one value of 2 (url: %q)", values, got)
	}
}

// TestDoKeepsPaginationOnErrorResponse makes sure a failed request still
// exposes the Link header, so callers can inspect pagination on errors.
func TestDoKeepsPaginationOnErrorResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", `<https://api.github.com/repos/o/r/issues?page=2>; rel="next"`)
		w.WriteHeader(http.StatusUnprocessableEntity)
		io.WriteString(w, `{"message":"Validation Failed"}`)
	}))
	defer srv.Close()

	client := NewClient(srv.Client())
	baseURL, _ := url.Parse(srv.URL + "/")
	client.BaseURL = baseURL

	req, err := client.NewRequest(http.MethodGet, "repos/o/r/issues")
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}

	var issues []*Issue
	resp, err := client.Do(context.Background(), req, &issues)
	if err == nil {
		t.Fatal("Do returned no error for a 422 response")
	}
	var errorResponse *ErrorResponse
	if !errors.As(err, &errorResponse) {
		t.Fatalf("Do returned %T, want *ErrorResponse", err)
	}
	if errorResponse.Message != "Validation Failed" {
		t.Errorf("error message = %q, want %q", errorResponse.Message, "Validation Failed")
	}
	if resp == nil {
		t.Fatal("Do returned a nil *Response alongside the error")
	}
	if resp.NextPage != 2 {
		t.Errorf("NextPage = %d, want 2 even for an error response", resp.NextPage)
	}
}
