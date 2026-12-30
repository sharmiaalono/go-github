package main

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

func TestEffectivePerPage(t *testing.T) {
	if got := (ListOptions{}).EffectivePerPage(); got != DefaultPerPage {
		t.Errorf("PerPage 0: got %d, want default %d", got, DefaultPerPage)
	}
	if got := (ListOptions{PerPage: 100}).EffectivePerPage(); got != 100 {
		t.Errorf("PerPage 100: got %d, want 100", got)
	}
}

func TestPopulatePaginationCapturesPerPage(t *testing.T) {
	// Request omitted per_page; server applied its default and reports
	// it explicitly in the Link header.
	r := responseWithLink(
		`<https://api.github.com/items?page=2&per_page=30>; rel="next", ` +
			`<https://api.github.com/items?page=5&per_page=30>; rel="last"`)
	if r.NextPage != 2 || r.LastPage != 5 {
		t.Errorf("pages: got next=%d last=%d, want 2 and 5", r.NextPage, r.LastPage)
	}
	if r.PerPage != 30 {
		t.Errorf("PerPage: got %d, want 30 carried from Link header", r.PerPage)
	}
	// The captured size feeds the next request unchanged.
	next := ListOptions{Page: r.NextPage, PerPage: r.PerPage}
	if next.EffectivePerPage() != 30 {
		t.Errorf("next request page size: got %d, want 30", next.EffectivePerPage())
	}
}

func TestPopulatePaginationExplicitPerPage(t *testing.T) {
	r := responseWithLink(
		`<https://api.github.com/items?page=1&per_page=100>; rel="prev", ` +
			`<https://api.github.com/items?page=3&per_page=100>; rel="next", ` +
			`<https://api.github.com/items?page=1&per_page=100>; rel="first", ` +
			`<https://api.github.com/items?page=9&per_page=100>; rel="last"`)
	if r.PrevPage != 1 || r.NextPage != 3 || r.FirstPage != 1 || r.LastPage != 9 {
		t.Errorf("pages: got prev=%d next=%d first=%d last=%d",
			r.PrevPage, r.NextPage, r.FirstPage, r.LastPage)
	}
	if r.PerPage != 100 {
		t.Errorf("PerPage: got %d, want 100", r.PerPage)
	}
	if r.NextPageURL != "https://api.github.com/items?page=3&per_page=100" {
		t.Errorf("NextPageURL: got %q", r.NextPageURL)
	}
}

func TestPopulatePaginationNoPerPage(t *testing.T) {
	r := responseWithLink(`<https://api.github.com/items?page=2>; rel="next"`)
	if r.NextPage != 2 {
		t.Errorf("NextPage: got %d, want 2", r.NextPage)
	}
	if r.PerPage != 0 {
		t.Errorf("PerPage: got %d, want 0 when header omits per_page", r.PerPage)
	}
}

func TestPopulatePaginationNoHeader(t *testing.T) {
	r := responseWithLink("")
	if r.NextPage != 0 || r.PerPage != 0 {
		t.Errorf("empty header: got next=%d perPage=%d, want zeros", r.NextPage, r.PerPage)
	}
	if got := NewResponse(nil); got.PerPage != 0 {
		t.Errorf("nil response: got PerPage %d, want 0", got.PerPage)
	}
}
