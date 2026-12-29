package github

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func responseWithLink(link string) *Response {
	h := http.Header{}
	if link != "" {
		h.Set("Link", link)
	}
	return newResponse(&http.Response{Header: h})
}

func TestResponse_parsePagination_perPage(t *testing.T) {
	tests := []struct {
		name     string
		link     string
		wantNext int
		wantLast int
		wantPP   int
	}{
		{
			name:     "explicit per_page",
			link:     `<https://api.github.com/repos?page=2&per_page=50>; rel="next", <https://api.github.com/repos?page=5&per_page=50>; rel="last"`,
			wantNext: 2, wantLast: 5, wantPP: 50,
		},
		{
			// PerPage was 0 in the request; the server applied its
			// default (30) and echoes it in the Link header.
			name:     "server default echoed",
			link:     `<https://api.github.com/repos?page=2&per_page=30>; rel="next"`,
			wantNext: 2, wantPP: 30,
		},
		{
			name:     "no per_page invents nothing",
			link:     `<https://api.github.com/repos?page=2>; rel="next"`,
			wantNext: 2, wantPP: 0,
		},
		{
			name:     "invalid per_page ignored, page still parsed",
			link:     `<https://api.github.com/repos?page=2&per_page=abc>; rel="next"`,
			wantNext: 2, wantPP: 0,
		},
		{
			name:     "zero and negative per_page ignored",
			link:     `<https://api.github.com/repos?page=2&per_page=0>; rel="next", <https://api.github.com/repos?page=5&per_page=-10>; rel="last"`,
			wantNext: 2, wantLast: 5, wantPP: 0,
		},
		{
			name:     "first valid per_page wins",
			link:     `<https://api.github.com/repos?page=2&per_page=50>; rel="next", <https://api.github.com/repos?page=5&per_page=100>; rel="last"`,
			wantNext: 2, wantLast: 5, wantPP: 50,
		},
		{name: "no link header", link: "", wantPP: 0},
		{name: "malformed link", link: `not-a-link`, wantPP: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := responseWithLink(tt.link)
			if resp.NextPage != tt.wantNext || resp.LastPage != tt.wantLast || resp.PerPage != tt.wantPP {
				t.Errorf("got NextPage=%d LastPage=%d PerPage=%d, want %d/%d/%d",
					resp.NextPage, resp.LastPage, resp.PerPage, tt.wantNext, tt.wantLast, tt.wantPP)
			}
		})
	}
}

func TestResponse_parsePagination_allRels(t *testing.T) {
	resp := responseWithLink(
		`<https://api.github.com/r?page=3&per_page=10>; rel="next", ` +
			`<https://api.github.com/r?page=1&per_page=10>; rel="prev", ` +
			`<https://api.github.com/r?page=1&per_page=10>; rel="first", ` +
			`<https://api.github.com/r?page=9&per_page=10>; rel="last"`)
	if resp.NextPage != 3 || resp.PrevPage != 1 || resp.FirstPage != 1 || resp.LastPage != 9 || resp.PerPage != 10 {
		t.Errorf("got %+v", resp)
	}
}

func TestAddOptions_listOptions(t *testing.T) {
	tests := []struct {
		name string
		opts any
		want string
	}{
		// PerPage 0 is omitted: server default applies.
		{"perPage zero omitted", ListOptions{Page: 1, PerPage: 0}, "repos?page=1"},
		{"both zero omitted", ListOptions{}, "repos"},
		{"explicit perPage kept", ListOptions{Page: 2, PerPage: 50}, "repos?page=2&per_page=50"},
		{"pointer", &ListOptions{Page: 2, PerPage: 50}, "repos?page=2&per_page=50"},
		{"nil pointer", (*ListOptions)(nil), "repos"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := addOptions("repos", tt.opts)
			if err != nil {
				t.Fatalf("addOptions: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

type issueListOptions struct {
	ListOptions
	State string `url:"state,omitempty"`
}

func TestAddOptions_embeddedListOptions(t *testing.T) {
	got, err := addOptions("repos/o/r/issues?state=open", issueListOptions{
		ListOptions: ListOptions{Page: 2, PerPage: 50},
		State:       "closed",
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := "repos/o/r/issues?page=2&per_page=50&state=closed"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestPaginationWalk_perPageZero is the multi-page flow from issue #5:
// the first request leaves PerPage at 0, the server defaults to 30 and
// says so in the Link header, and the follow-up request must carry
// per_page=30 explicitly instead of dropping the context.
func TestPaginationWalk_perPageZero(t *testing.T) {
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		if r.URL.Query().Get("page") == "2" {
			w.Header().Set("Link", fmt.Sprintf(`<%s/repos?page=1&per_page=30>; rel="prev"`, "http://"+r.Host))
		} else {
			w.Header().Set("Link", fmt.Sprintf(`<%s/repos?page=2&per_page=30>; rel="next", <%s/repos?page=2&per_page=30>; rel="last"`, "http://"+r.Host, "http://"+r.Host))
		}
		fmt.Fprint(w, `[]`)
	}))
	defer srv.Close()

	fetch := func(opts ListOptions) *Response {
		u, err := addOptions(srv.URL+"/repos", opts)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.Get(u) //nolint:noctx // test server
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		return newResponse(res)
	}

	resp := fetch(ListOptions{Page: 1, PerPage: 0})
	if resp.PerPage != 30 || resp.NextPage != 2 {
		t.Fatalf("first page: PerPage=%d NextPage=%d, want 30/2", resp.PerPage, resp.NextPage)
	}
	next, ok := resp.NextListOptions()
	if !ok {
		t.Fatal("NextListOptions: ok=false, want true")
	}
	resp = fetch(next)
	if resp.PrevPage != 1 || resp.PerPage != 30 {
		t.Fatalf("second page: PrevPage=%d PerPage=%d, want 1/30", resp.PrevPage, resp.PerPage)
	}
	if _, ok := resp.NextListOptions(); ok {
		t.Error("NextListOptions on last page: ok=true, want false")
	}
	if len(queries) != 2 || queries[0] != "page=1" || !strings.Contains(queries[1], "per_page=30") {
		t.Errorf("queries = %v, want [page=1 page=2&per_page=30]", queries)
	}
}
