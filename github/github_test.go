package github

import (
	"net/http"
	"testing"
)

func responseWithLink(link string) *Response {
	header := http.Header{}
	if link != "" {
		header.Set("Link", link)
	}
	return NewResponse(&http.Response{Header: header})
}

func TestListOptionsPerPageZeroDefaults(t *testing.T) {
	opts := ListOptions{}
	if got := opts.EffectivePerPage(); got != DefaultPerPage {
		t.Errorf("EffectivePerPage() = %d, want %d", got, DefaultPerPage)
	}
	if q := opts.Query(); len(q) != 0 {
		t.Errorf("zero ListOptions Query() = %v, want empty (server default applies)", q)
	}
	if got := (ListOptions{PerPage: 100}).EffectivePerPage(); got != 100 {
		t.Errorf("EffectivePerPage() = %d, want 100", got)
	}
}

func TestParsePaginationWithoutPerPage(t *testing.T) {
	resp := responseWithLink(
		`<https://api.github.com/repos/o/r/issues?page=2>; rel="next", ` +
			`<https://api.github.com/repos/o/r/issues?page=5>; rel="last"`)
	if resp.NextPage != 2 || resp.LastPage != 5 {
		t.Errorf("NextPage/LastPage = %d/%d, want 2/5", resp.NextPage, resp.LastPage)
	}
	if resp.PerPage != 0 {
		t.Errorf("PerPage = %d, want 0 when links omit per_page", resp.PerPage)
	}
}

func TestParsePaginationCapturesPerPage(t *testing.T) {
	// Server echoes its default page size even though the request
	// omitted per_page (ListOptions.PerPage was 0).
	resp := responseWithLink(
		`<https://api.github.com/repos/o/r/issues?page=2&per_page=30>; rel="next", ` +
			`<https://api.github.com/repos/o/r/issues?page=1&per_page=30>; rel="prev", ` +
			`<https://api.github.com/repos/o/r/issues?page=1&per_page=30>; rel="first", ` +
			`<https://api.github.com/repos/o/r/issues?page=9&per_page=30>; rel="last"`)
	if resp.NextPage != 2 || resp.PrevPage != 1 || resp.FirstPage != 1 || resp.LastPage != 9 {
		t.Errorf("pages = %d/%d/%d/%d, want 2/1/1/9",
			resp.NextPage, resp.PrevPage, resp.FirstPage, resp.LastPage)
	}
	if resp.PerPage != 30 {
		t.Errorf("PerPage = %d, want 30 captured from Link header", resp.PerPage)
	}
}

func TestNextListOptionsPreservesPageSize(t *testing.T) {
	resp := responseWithLink(
		`<https://api.github.com/repos/o/r/issues?page=3&per_page=30>; rel="next"`)
	next, ok := resp.NextListOptions(ListOptions{Page: 2}) // PerPage was 0
	if !ok {
		t.Fatal("NextListOptions ok = false, want true")
	}
	if next.Page != 3 || next.PerPage != 30 {
		t.Errorf("next = %+v, want Page 3 PerPage 30 (server size carried forward)", next)
	}

	last := responseWithLink(
		`<https://api.github.com/repos/o/r/issues?page=1&per_page=30>; rel="prev"`)
	if _, ok := last.NextListOptions(ListOptions{Page: 2, PerPage: 30}); ok {
		t.Error("NextListOptions on last page ok = true, want false")
	}
}

func TestAddOptions(t *testing.T) {
	tests := []struct {
		name string
		path string
		opts ListOptions
		want string
	}{
		{"zero options leave path unchanged", "repos/o/r/issues", ListOptions{}, "repos/o/r/issues"},
		{"page only", "repos/o/r/issues", ListOptions{Page: 2}, "repos/o/r/issues?page=2"},
		{"page and per_page", "repos/o/r/issues", ListOptions{Page: 2, PerPage: 30},
			"repos/o/r/issues?page=2&per_page=30"},
		{"existing params preserved", "repos/o/r/issues?state=open", ListOptions{Page: 2, PerPage: 30},
			"repos/o/r/issues?page=2&per_page=30&state=open"},
		{"existing page replaced not duplicated", "repos/o/r/issues?page=1&per_page=10",
			ListOptions{Page: 2, PerPage: 30}, "repos/o/r/issues?page=2&per_page=30"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := AddOptions(tt.path, tt.opts)
			if err != nil {
				t.Fatalf("AddOptions error: %v", err)
			}
			if got != tt.want {
				t.Errorf("AddOptions(%q, %+v) = %q, want %q", tt.path, tt.opts, got, tt.want)
			}
		})
	}
}

func TestEmbeddedListOptions(t *testing.T) {
	// Endpoint option structs embedding ListOptions keep working.
	type IssueListOptions struct {
		ListOptions
		State string
	}
	opts := IssueListOptions{ListOptions: ListOptions{Page: 1}, State: "open"}
	if opts.EffectivePerPage() != DefaultPerPage {
		t.Errorf("embedded EffectivePerPage() = %d, want %d", opts.EffectivePerPage(), DefaultPerPage)
	}
	got, err := AddOptions("repos/o/r/issues", opts.ListOptions)
	if err != nil || got != "repos/o/r/issues?page=1" {
		t.Errorf("AddOptions with embedded options = %q, %v", got, err)
	}
}
