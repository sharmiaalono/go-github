package github

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

type issueOptions struct {
	ListOptions
	State  string   `url:"state,omitempty"`
	Labels []string `url:"labels,omitempty"`
}

func TestAddOptions(t *testing.T) {
	for _, tc := range []struct {
		name, url string
		opts      any
		want      string
	}{
		{"API default", "issues", ListOptions{Page: 1, PerPage: 0}, "issues?page=1"},
		{"explicit size", "issues", &ListOptions{Page: 2, PerPage: 50}, "issues?page=2&per_page=50"},
		{"URL size", "issues?page=1&per_page=25", ListOptions{Page: 2}, "issues?page=2&per_page=25"},
		{"URL zero", "issues?per_page=0", ListOptions{}, "issues"},
		{"duplicate page", "issues?page=3&page=5", ListOptions{}, "issues?page=3"},
		{"typed nil", "issues?state=open", (*issueOptions)(nil), "issues?state=open"},
		{"embedded", "issues?labels=old&sort=created&page=1&page=3&per_page=10&per_page=20#results",
			&issueOptions{ListOptions{Page: 4, PerPage: 50}, "open", []string{"c++", "a b"}},
			"issues?labels=c%2B%2B&labels=a+b&page=4&per_page=50&sort=created&state=open#results"},
		{"preserve repeated filters", "issues?labels=a&labels=b&per_page=0&per_page=17",
			ListOptions{Page: 2}, "issues?labels=a&labels=b&page=2&per_page=17"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := addOptions(tc.url, tc.opts)
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestAddOptionsErrors(t *testing.T) {
	for _, raw := range []string{"%zz", "issues?labels=%zz"} {
		if _, err := addOptions(raw, ListOptions{Page: 2}); err == nil {
			t.Errorf("expected error for %q", raw)
		}
	}
	if _, err := addOptions("issues", 42); err == nil {
		t.Error("expected error for non-struct options")
	}
}

func TestParsePagination(t *testing.T) {
	for _, size := range []string{"", "&per_page=0", "&per_page=50", "&per_page=bad"} {
		t.Run("size"+size, func(t *testing.T) {
			header := make(http.Header)
			header.Add("Link", `<issues?labels=a,b&page=3`+size+`>; title="say \"hi\", again"; rel="next", <issues?page=8&per_page=99>; rel="last"`)
			header.Add("Link", `<issues?page=1>; rel="prev first"`)
			resp := NewResponse(&http.Response{Header: header})
			if resp.FirstPage != 1 || resp.PrevPage != 1 || resp.NextPage != 3 || resp.LastPage != 8 {
				t.Fatalf("wrong page numbers: %+v", resp)
			}
			current := ListOptions{Page: 2, PerPage: 12}
			want := ListOptions{Page: 3, PerPage: 12}
			if size == "&per_page=50" {
				want.PerPage = 50
			}
			if got, ok := resp.NextOptions(current); !ok || got != want {
				t.Fatalf("got %+v, %v; want %+v, true", got, ok, want)
			}
			header.Del("Link")
			resp.parsePagination()
			if got, ok := resp.NextOptions(current); ok || got != current || resp.LastPage != 0 {
				t.Errorf("stale pagination after clearing links: %+v", resp)
			}
		})
	}
}

func TestMissingAndInvalidLinks(t *testing.T) {
	links := `invalid, <%zz>; rel="next", <?page=-1>; rel="prev", <?page=1>; rel, <?page=5>; rel="last"`
	r := NewResponse(&http.Response{Header: http.Header{"Link": {links}}})
	if r.LastPage != 5 || r.NextPage != 0 || r.PrevPage != 0 {
		t.Errorf("unexpected pages: %+v", r)
	}
	if _, ok := NewResponse(nil).NextOptions(ListOptions{}); ok {
		t.Error("unexpected next page without an HTTP response")
	}
}

func TestNextOptionsFallback(t *testing.T) {
	for _, tc := range []struct {
		query string
		want  int
	}{{"", 0}, {"?per_page=25", 25}} {
		req := httptest.NewRequest(http.MethodGet, "/issues"+tc.query, nil)
		r := NewResponse(&http.Response{Request: req, Header: http.Header{"Link": {`<?page=2>; rel=next`}}})
		if next, ok := r.NextOptions(ListOptions{}); !ok || next.Page != 2 || next.PerPage != tc.want {
			t.Errorf("request %q: got %+v, %v", tc.query, next, ok)
		}
	}
}

func TestListIssuesAcrossPages(t *testing.T) {
	// The first request leaves the size up to the server. The second
	// response omits the size, so the client must remember it for page 3.
	pages := []struct{ query, link, body string }{
		{"labels=c%2B%2B&labels=go&page=1&sort=created&state=open", `</issues?page=2&per_page=2>; rel="next", </issues?page=3>; rel="last"`, "[1,2]"},
		{"labels=c%2B%2B&labels=go&page=2&per_page=2&sort=created&state=open", `</issues?page=3>; rel="next"`, "[3,4]"},
		{"labels=c%2B%2B&labels=go&page=3&per_page=2&sort=created&state=open", `</issues?page=2>; rel="prev"`, "[5]"},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		for _, p := range pages {
			if req.URL.Path == "/issues" && req.URL.RawQuery == p.query {
				w.Header().Set("Link", p.link)
				fmt.Fprint(w, p.body)
				return
			}
		}
		t.Errorf("unexpected request: %s", req.URL)
		http.Error(w, "unexpected request", http.StatusBadRequest)
	}))
	defer server.Close()

	base := server.URL + "/issues?sort=created"
	opts := issueOptions{ListOptions{Page: 1}, "open", []string{"c++", "go"}}
	var ids []int
	for i := range pages {
		raw, err := AddOptions(base, &opts)
		if err != nil {
			t.Fatal(err)
		}
		res, err := server.Client().Get(raw)
		if err != nil {
			t.Fatal(err)
		}
		var records []int
		err = json.NewDecoder(res.Body).Decode(&records)
		res.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, records...)
		next, ok := NewResponse(res).NextOptions(opts.ListOptions)
		if ok != (i+1 < len(pages)) {
			t.Fatalf("page %d: unexpected next page flag %v", i+1, ok)
		}
		opts.ListOptions = next
	}
	if !reflect.DeepEqual(ids, []int{1, 2, 3, 4, 5}) {
		t.Fatalf("got records %v", ids)
	}
}
