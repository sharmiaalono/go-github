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

func newTestClient(t *testing.T, server *httptest.Server) *Client {
	t.Helper()
	client := NewClient(server.Client())
	baseURL, err := url.Parse(server.URL + "/")
	if err != nil {
		t.Fatalf("failed to parse test server URL: %v", err)
	}
	client.BaseURL = baseURL
	return client
}

func TestRepositoriesList_MultiPage_PerPageZeroWithServerLinkPerPage(t *testing.T) {
	allRepos := []*Repository{
		{ID: 1, Name: "repo-1"},
		{ID: 2, Name: "repo-2"},
		{ID: 3, Name: "repo-3"},
		{ID: 4, Name: "repo-4"},
		{ID: 5, Name: "repo-5"},
	}
	const serverDefaultPageSize = 2

	var mu sync.Mutex
	var recordedQueries []url.Values

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/users/octocat/repos" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		mu.Lock()
		recordedQueries = append(recordedQueries, q)
		mu.Unlock()

		if q.Get("type") != "owner" {
			http.Error(w, "missing type=owner filter", http.StatusBadRequest)
			return
		}
		if raw := q.Get("per_page"); raw == "0" {
			http.Error(w, "per_page must not be 0", http.StatusBadRequest)
			return
		}

		page := 1
		if raw := q.Get("page"); raw != "" {
			if p, err := strconv.Atoi(raw); err == nil && p > 0 {
				page = p
			}
		}
		perPage := serverDefaultPageSize
		if raw := q.Get("per_page"); raw != "" {
			if pp, err := strconv.Atoi(raw); err == nil && pp > 0 {
				perPage = pp
			}
		}

		totalPages := (len(allRepos) + perPage - 1) / perPage
		start := (page - 1) * perPage
		end := start + perPage
		if start > len(allRepos) {
			start = len(allRepos)
		}
		if end > len(allRepos) {
			end = len(allRepos)
		}

		var linkParts []string
		if page < totalPages {
			linkParts = append(linkParts,
				fmt.Sprintf(`<%s/users/octocat/repos?type=owner&page=%d&per_page=%d>; rel="next"`, server.URL, page+1, perPage),
				fmt.Sprintf(`<%s/users/octocat/repos?type=owner&page=%d&per_page=%d>; rel="last"`, server.URL, totalPages, perPage),
			)
		}
		if page > 1 {
			linkParts = append(linkParts,
				fmt.Sprintf(`<%s/users/octocat/repos?type=owner&page=1&per_page=%d>; rel="first"`, server.URL, perPage),
				fmt.Sprintf(`<%s/users/octocat/repos?type=owner&page=%d&per_page=%d>; rel="prev"`, server.URL, page-1, perPage),
			)
		}
		if len(linkParts) > 0 {
			w.Header().Set("Link", strings.Join(linkParts, ", "))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(allRepos[start:end])
	}))
	defer server.Close()

	client := newTestClient(t, server)
	ctx := context.Background()

	// Flow A: Caller keeps PerPage: 0 and updates Page = resp.NextPage across pages.
	opts := &RepositoryListOptions{
		Type:        "owner",
		ListOptions: ListOptions{PerPage: 0},
	}
	var collected []*Repository
	for {
		repos, resp, err := client.Repositories.List(ctx, "octocat", opts)
		if err != nil {
			t.Fatalf("Repositories.List page %d failed: %v", opts.Page, err)
		}
		if resp.PerPage != serverDefaultPageSize {
			t.Fatalf("page %d: resp.PerPage = %d, want %d", opts.Page, resp.PerPage, serverDefaultPageSize)
		}
		collected = append(collected, repos...)
		if resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
	}

	if len(collected) != len(allRepos) {
		t.Fatalf("collected %d repos, want %d", len(collected), len(allRepos))
	}
	for i, repo := range collected {
		if repo.ID != allRepos[i].ID {
			t.Fatalf("repo[%d].ID = %d, want %d", i, repo.ID, allRepos[i].ID)
		}
	}

	mu.Lock()
	firstQuery := recordedQueries[0]
	mu.Unlock()
	if firstQuery.Has("per_page") {
		t.Fatalf("initial request with PerPage: 0 unexpectedly sent per_page=%q", firstQuery.Get("per_page"))
	}

	// Flow B: Caller uses resp.NextListOptions to lock in server-reported page size.
	mu.Lock()
	recordedQueries = nil
	mu.Unlock()

	optsB := &RepositoryListOptions{
		Type:        "owner",
		ListOptions: ListOptions{PerPage: 0},
	}
	var collectedB []*Repository
	for {
		repos, resp, err := client.Repositories.List(ctx, "octocat", optsB)
		if err != nil {
			t.Fatalf("Repositories.List (NextListOptions) failed: %v", err)
		}
		collectedB = append(collectedB, repos...)
		if resp.NextPage == 0 {
			break
		}
		optsB.ListOptions = resp.NextListOptions(&optsB.ListOptions)
	}

	if len(collectedB) != len(allRepos) {
		t.Fatalf("Flow B collected %d repos, want %d", len(collectedB), len(allRepos))
	}
	mu.Lock()
	defer mu.Unlock()
	if len(recordedQueries) != 3 {
		t.Fatalf("Flow B made %d requests, want 3", len(recordedQueries))
	}
	if recordedQueries[0].Has("per_page") {
		t.Fatalf("Flow B first request should omit per_page, got %q", recordedQueries[0].Get("per_page"))
	}
	if recordedQueries[1].Get("per_page") != "2" || recordedQueries[2].Get("per_page") != "2" {
		t.Fatalf("Flow B follow-up requests should preserve per_page=2, got %v and %v", recordedQueries[1], recordedQueries[2])
	}
}

func TestIssuesListByRepo_MultiPage_PerPageZeroWithoutLinkPerPage(t *testing.T) {
	allIssues := []*Issue{
		{ID: 101, Number: 1, Title: "issue 1", State: "open"},
		{ID: 102, Number: 2, Title: "issue 2", State: "open"},
		{ID: 103, Number: 3, Title: "issue 3", State: "open"},
		{ID: 104, Number: 4, Title: "issue 4", State: "open"},
		{ID: 105, Number: 5, Title: "issue 5", State: "open"},
	}
	const pageSize = 2

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/octocat/hello-world/issues" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		if q.Get("state") != "open" || q.Get("labels") != "bug" {
			http.Error(w, "missing expected filters", http.StatusBadRequest)
			return
		}
		if q.Has("per_page") {
			http.Error(w, "expected per_page to be omitted when PerPage is 0", http.StatusBadRequest)
			return
		}

		page := 1
		if raw := q.Get("page"); raw != "" {
			if p, err := strconv.Atoi(raw); err == nil && p > 0 {
				page = p
			}
		}

		totalPages := (len(allIssues) + pageSize - 1) / pageSize
		start := (page - 1) * pageSize
		end := start + pageSize
		if end > len(allIssues) {
			end = len(allIssues)
		}

		// Deliberately omit per_page in Link headers to verify pagination works when server omits it.
		var linkParts []string
		if page < totalPages {
			linkParts = append(linkParts,
				fmt.Sprintf(`<%s/repos/octocat/hello-world/issues?state=open&labels=bug&page=%d>; rel="next"`, server.URL, page+1),
				fmt.Sprintf(`<%s/repos/octocat/hello-world/issues?state=open&labels=bug&page=%d>; rel="last"`, server.URL, totalPages),
			)
		}
		if page > 1 {
			linkParts = append(linkParts,
				fmt.Sprintf(`<%s/repos/octocat/hello-world/issues?state=open&labels=bug&page=1>; rel="first"`, server.URL),
				fmt.Sprintf(`<%s/repos/octocat/hello-world/issues?state=open&labels=bug&page=%d>; rel="prev"`, server.URL, page-1),
			)
		}
		if len(linkParts) > 0 {
			w.Header().Set("Link", strings.Join(linkParts, ", "))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(allIssues[start:end])
	}))
	defer server.Close()

	client := newTestClient(t, server)
	opts := &IssueListByRepoOptions{
		State:       "open",
		Labels:      []string{"bug"},
		ListOptions: ListOptions{Page: 1, PerPage: 0},
	}

	var got []*Issue
	for {
		issues, resp, err := client.Issues.ListByRepo(context.Background(), "octocat", "hello-world", opts)
		if err != nil {
			t.Fatalf("Issues.ListByRepo page %d failed: %v", opts.Page, err)
		}
		if resp.PerPage != 0 {
			t.Fatalf("expected resp.PerPage == 0 when omitted everywhere, got %d", resp.PerPage)
		}
		got = append(got, issues...)
		if resp.NextPage == 0 {
			break
		}
		opts.ListOptions = resp.NextListOptions(&opts.ListOptions)
	}

	if len(got) != len(allIssues) {
		t.Fatalf("got %d issues, want %d", len(got), len(allIssues))
	}
	for i, issue := range got {
		if issue.Number != allIssues[i].Number {
			t.Fatalf("issue[%d].Number = %d, want %d", i, issue.Number, allIssues[i].Number)
		}
	}
}

func TestPullRequestsList_MultiPage_ExplicitPerPageAndConcurrent(t *testing.T) {
	allPRs := []*PullRequest{
		{ID: 1, Number: 10, Title: "PR 10", State: "open"},
		{ID: 2, Number: 11, Title: "PR 11", State: "closed"},
		{ID: 3, Number: 12, Title: "PR 12", State: "open"},
		{ID: 4, Number: 13, Title: "PR 13", State: "open"},
	}

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/octocat/hello-world/pulls" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		if q.Get("state") != "all" || q.Get("base") != "main" {
			http.Error(w, "missing filter params", http.StatusBadRequest)
			return
		}
		perPage, err := strconv.Atoi(q.Get("per_page"))
		if err != nil || perPage != 2 {
			http.Error(w, "expected per_page=2", http.StatusBadRequest)
			return
		}
		page := 1
		if raw := q.Get("page"); raw != "" {
			if p, err := strconv.Atoi(raw); err == nil && p > 0 {
				page = p
			}
		}

		totalPages := (len(allPRs) + perPage - 1) / perPage
		start := (page - 1) * perPage
		end := start + perPage
		if end > len(allPRs) {
			end = len(allPRs)
		}

		if page < totalPages {
			w.Header().Set("Link", fmt.Sprintf(`<%s/repos/octocat/hello-world/pulls?state=all&base=main&page=%d&per_page=%d>; rel="next", <%s/repos/octocat/hello-world/pulls?state=all&base=main&page=%d&per_page=%d>; rel="last"`,
				server.URL, page+1, perPage, server.URL, totalPages, perPage))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(allPRs[start:end])
	}))
	defer server.Close()

	client := newTestClient(t, server)

	var wg sync.WaitGroup
	errCh := make(chan error, 4)

	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			opts := &PullRequestListOptions{
				State:       "all",
				Base:        "main",
				ListOptions: ListOptions{Page: 1, PerPage: 2},
			}
			var got []*PullRequest
			for {
				prs, resp, err := client.PullRequests.List(context.Background(), "octocat", "hello-world", opts)
				if err != nil {
					errCh <- err
					return
				}
				if resp.PerPage != 2 {
					errCh <- fmt.Errorf("resp.PerPage = %d, want 2", resp.PerPage)
					return
				}
				got = append(got, prs...)
				if resp.NextPage == 0 {
					break
				}
				opts.ListOptions = resp.NextListOptions(&opts.ListOptions)
			}
			if len(got) != len(allPRs) {
				errCh <- fmt.Errorf("got %d PRs, want %d", len(got), len(allPRs))
			}
		}()
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
}
