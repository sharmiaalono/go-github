package github

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParsePagination(t *testing.T) {
	tests := []struct {
		name          string
		linkHeader    string
		wantNextPage  int
		wantPrevPage  int
		wantFirstPage int
		wantLastPage  int
		wantExplicitFirst bool
		wantExplicitLast  bool
	}{
		{
			name:       "empty link header",
			linkHeader: "",
		},
		{
			name:         "next page only",
			linkHeader:   `<https://api.github.com/repos?page=2&per_page=30>; rel="next"`,
			wantNextPage: 2,
		},
		{
			name:         "prev page only",
			linkHeader:   `<https://api.github.com/repos?page=1&per_page=30>; rel="prev"`,
			wantPrevPage: 1,
		},
		{
			name:               "first and last pages",
			linkHeader:         `<https://api.github.com/repos?page=1&per_page=30>; rel="first", <https://api.github.com/repos?page=10&per_page=30>; rel="last"`,
			wantFirstPage:      1,
			wantLastPage:       10,
			wantExplicitFirst:  true,
			wantExplicitLast:   true,
		},
		{
			name:         "all pagination links",
			linkHeader:   `<https://api.github.com/repos?page=1&per_page=30>; rel="first", <https://api.github.com/repos?page=2&per_page=30>; rel="prev", <https://api.github.com/repos?page=4&per_page=30>; rel="next", <https://api.github.com/repos?page=10&per_page=30>; rel="last"`,
			wantFirstPage: 1,
			wantPrevPage:  2,
			wantNextPage:  4,
			wantLastPage:  10,
			wantExplicitFirst: true,
			wantExplicitLast:  true,
		},
		{
			name:         "link with per_page=0 (default)",
			linkHeader:   `<https://api.github.com/repos?page=2>; rel="next"`,
			wantNextPage: 2,
		},
		{
			name:         "link with custom per_page",
			linkHeader:   `<https://api.github.com/repos?page=3&per_page=50>; rel="next"`,
			wantNextPage: 3,
		},
		{
			name:         "malformed link header",
			linkHeader:   `invalid link header`,
		},
		{
			name:         "link without page parameter",
			linkHeader:   `<https://api.github.com/repos>; rel="next"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := &Response{
				Response: &http.Response{
					Header: http.Header{},
				},
			}
			if tt.linkHeader != "" {
				resp.Response.Header.Set("Link", tt.linkHeader)
			}

			resp.parsePagination()

			if resp.NextPage != tt.wantNextPage {
				t.Errorf("NextPage = %d, want %d", resp.NextPage, tt.wantNextPage)
			}
			if resp.PrevPage != tt.wantPrevPage {
				t.Errorf("PrevPage = %d, want %d", resp.PrevPage, tt.wantPrevPage)
			}
			if resp.FirstPage != tt.wantFirstPage {
				t.Errorf("FirstPage = %d, want %d", resp.FirstPage, tt.wantFirstPage)
			}
			if resp.LastPage != tt.wantLastPage {
				t.Errorf("LastPage = %d, want %d", resp.LastPage, tt.wantLastPage)
			}
			if resp.ExplicitFirstPage != tt.wantExplicitFirst {
				t.Errorf("ExplicitFirstPage = %v, want %v", resp.ExplicitFirstPage, tt.wantExplicitFirst)
			}
			if resp.ExplicitLastPage != tt.wantExplicitLast {
				t.Errorf("ExplicitLastPage = %v, want %v", resp.ExplicitLastPage, tt.wantExplicitLast)
			}
		})
	}
}

func TestParsePagination_NilResponse(t *testing.T) {
	resp := &Response{}
	resp.parsePagination() // Should not panic

	if resp.NextPage != 0 || resp.PrevPage != 0 || resp.FirstPage != 0 || resp.LastPage != 0 {
		t.Error("Expected all pagination fields to be 0 for nil response")
	}
}

func TestAddOptions(t *testing.T) {
	tests := []struct {
		name     string
		baseURL  string
		opt      interface{}
		wantURL  string
		wantErr  bool
	}{
		{
			name:    "nil options",
			baseURL: "https://api.github.com/repos",
			opt:     nil,
			wantURL: "https://api.github.com/repos",
		},
		{
			name:    "ListOptions with PerPage=0 defaults to 30",
			baseURL: "https://api.github.com/repos",
			opt:     &ListOptions{Page: 1, PerPage: 0},
			wantURL: "https://api.github.com/repos?page=1&per_page=30",
		},
		{
			name:    "ListOptions with explicit PerPage",
			baseURL: "https://api.github.com/repos",
			opt:     &ListOptions{Page: 2, PerPage: 50},
			wantURL: "https://api.github.com/repos?page=2&per_page=50",
		},
		{
			name:    "ListOptions with only Page",
			baseURL: "https://api.github.com/repos",
			opt:     &ListOptions{Page: 3},
			wantURL: "https://api.github.com/repos?page=3&per_page=30",
		},
		{
			name:    "ListOptions with only PerPage",
			baseURL: "https://api.github.com/repos",
			opt:     &ListOptions{PerPage: 100},
			wantURL: "https://api.github.com/repos?per_page=100",
		},
		{
			name:    "ListOptions value type with PerPage=0",
			baseURL: "https://api.github.com/repos",
			opt:     ListOptions{Page: 1, PerPage: 0},
			wantURL: "https://api.github.com/repos?page=1&per_page=30",
		},
		{
			name:    "base URL with existing query params",
			baseURL: "https://api.github.com/repos?state=open",
			opt:     &ListOptions{Page: 1, PerPage: 0},
			wantURL: "https://api.github.com/repos?page=1&per_page=30&state=open",
		},
		{
			name:    "empty ListOptions",
			baseURL: "https://api.github.com/repos",
			opt:     &ListOptions{},
			wantURL: "https://api.github.com/repos?per_page=30",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotURL, err := addOptions(tt.baseURL, tt.opt)
			if (err != nil) != tt.wantErr {
				t.Errorf("addOptions() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if gotURL != tt.wantURL {
				t.Errorf("addOptions() = %v, want %v", gotURL, tt.wantURL)
			}
		})
	}
}

func TestAddOptions_BackwardsCompatibility(t *testing.T) {
	// Test that existing code using ListOptions continues to work
	opts := &ListOptions{Page: 1, PerPage: 50}
	url, err := addOptions("https://api.github.com/repos", opts)
	if err != nil {
		t.Fatalf("addOptions() error = %v", err)
	}
	if url != "https://api.github.com/repos?page=1&per_page=50" {
		t.Errorf("addOptions() = %v, want %v", url, "https://api.github.com/repos?page=1&per_page=50")
	}

	// Verify original opts not modified
	if opts.PerPage != 50 {
		t.Errorf("Original opts modified: PerPage = %d, want 50", opts.PerPage)
	}
}

// TestMultiPageFlow tests a complete pagination flow using httptest
func TestMultiPageFlow(t *testing.T) {
	// Mock server that returns paginated results
	requestCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount++
		page := r.URL.Query().Get("page")
		perPage := r.URL.Query().Get("per_page")

		// Verify per_page is always present
		if perPage == "" {
			t.Errorf("Request %d: per_page parameter missing", requestCount)
		}

		switch page {
		case "1", "":
			// First page
			w.Header().Set("Link", `<http://`+r.Host+`/repos?page=2&per_page=30>; rel="next", <http://`+r.Host+`/repos?page=3&per_page=30>; rel="last"`)
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`[{"id": 1}, {"id": 2}]`))
		case "2":
			// Second page
			w.Header().Set("Link", `<http://`+r.Host+`/repos?page=1&per_page=30>; rel="prev", <http://`+r.Host+`/repos?page=3&per_page=30>; rel="next", <http://`+r.Host+`/repos?page=3&per_page=30>; rel="last"`)
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`[{"id": 3}, {"id": 4}]`))
		case "3":
			// Last page
			w.Header().Set("Link", `<http://`+r.Host+`/repos?page=2&per_page=30>; rel="prev", <http://`+r.Host+`/repos?page=1&per_page=30>; rel="first"`)
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`[{"id": 5}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := NewClient(nil)

	// Simulate pagination flow
	opts := &ListOptions{Page: 1, PerPage: 0} // PerPage=0 should default to 30

	// Page 1
	url, err := addOptions(server.URL+"/repos", opts)
	if err != nil {
		t.Fatalf("addOptions() error = %v", err)
	}

	req, _ := http.NewRequest("GET", url, nil)
	resp, err := client.client.Do(req)
	if err != nil {
		t.Fatalf("Request failed: %v", err)
	}

	githubResp := &Response{Response: resp}
	githubResp.parsePagination()

	if githubResp.NextPage != 2 {
		t.Errorf("Page 1: NextPage = %d, want 2", githubResp.NextPage)
	}
	if githubResp.LastPage != 3 {
		t.Errorf("Page 1: LastPage = %d, want 3", githubResp.LastPage)
	}
	resp.Body.Close()

	// Page 2
	opts.Page = githubResp.NextPage
	url, err = addOptions(server.URL+"/repos", opts)
	if err != nil {
		t.Fatalf("addOptions() error = %v", err)
	}

	req, _ = http.NewRequest("GET", url, nil)
	resp, err = client.client.Do(req)
	if err != nil {
		t.Fatalf("Request failed: %v", err)
	}

	githubResp = &Response{Response: resp}
	githubResp.parsePagination()

	if githubResp.PrevPage != 1 {
		t.Errorf("Page 2: PrevPage = %d, want 1", githubResp.PrevPage)
	}
	if githubResp.NextPage != 3 {
		t.Errorf("Page 2: NextPage = %d, want 3", githubResp.NextPage)
	}
	resp.Body.Close()

	// Page 3 (last)
	opts.Page = githubResp.NextPage
	url, err = addOptions(server.URL+"/repos", opts)
	if err != nil {
		t.Fatalf("addOptions() error = %v", err)
	}

	req, _ = http.NewRequest("GET", url, nil)
	resp, err = client.client.Do(req)
	if err != nil {
		t.Fatalf("Request failed: %v", err)
	}

	githubResp = &Response{Response: resp}
	githubResp.parsePagination()

	if githubResp.NextPage != 0 {
		t.Errorf("Page 3: NextPage = %d, want 0 (no next page)", githubResp.NextPage)
	}
	if githubResp.PrevPage != 2 {
		t.Errorf("Page 3: PrevPage = %d, want 2", githubResp.PrevPage)
	}
	if !githubResp.ExplicitFirstPage {
		t.Error("Page 3: ExplicitFirstPage should be true")
	}
	resp.Body.Close()

	if requestCount != 3 {
		t.Errorf("Expected 3 requests, got %d", requestCount)
	}
}

func TestListOptions_DefaultPerPage(t *testing.T) {
	// Test that PerPage=0 is treated as DefaultPerPage
	opts := &ListOptions{Page: 1, PerPage: 0}
	url, err := addOptions("https://api.github.com/repos", opts)
	if err != nil {
		t.Fatalf("addOptions() error = %v", err)
	}

	// Should include per_page=30
	if url != "https://api.github.com/repos?page=1&per_page=30" {
		t.Errorf("URL = %v, want %v", url, "https://api.github.com/repos?page=1&per_page=30")
	}

	// Original opts should not be modified
	if opts.PerPage != 0 {
		t.Errorf("Original opts modified: PerPage = %d, want 0", opts.PerPage)
	}
}
