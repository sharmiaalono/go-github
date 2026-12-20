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

// The core issue: the caller omits per_page (PerPage == 0), the server
// applies its default and reports it in the Link header, and that value
// must be captured so subsequent pages use a consistent page size.
func TestPerPageCapturedFromLinkHeader(t *testing.T) {
	r := responseWithLink(
		`<https://api.github.com/repos/o/r/issues?page=2&per_page=30>; rel="next", ` +
			`<https://api.github.com/repos/o/r/issues?page=5&per_page=30>; rel="last"`)

	if r.NextPage != 2 || r.LastPage != 5 {
		t.Fatalf("pages: got next=%d last=%d, want 2 and 5", r.NextPage, r.LastPage)
	}
	if r.PerPage != 30 {
		t.Fatalf("PerPage: got %d, want 30 (server default from Link header)", r.PerPage)
	}

	next, ok := r.NextListOptions()
	if !ok {
		t.Fatal("NextListOptions: expected ok=true")
	}
	if next.Page != 2 || next.PerPage != 30 {
		t.Fatalf("next options: got %+v, want {Page:2 PerPage:30}", next)
	}
	if got := next.Query().Encode(); got != "page=2&per_page=30" {
		t.Fatalf("next query: got %q, want %q", got, "page=2&per_page=30")
	}
}

func TestExplicitPerPagePreserved(t *testing.T) {
	r := responseWithLink(
		`<https://api.github.com/x?page=3&per_page=100>; rel="next", ` +
			`<https://api.github.com/x?page=1&per_page=100>; rel="prev", ` +
			`<https://api.github.com/x?page=1&per_page=100>; rel="first"`)
	if r.PerPage != 100 || r.PrevPage != 1 || r.FirstPage != 1 {
		t.Fatalf("got PerPage=%d Prev=%d First=%d, want 100/1/1", r.PerPage, r.PrevPage, r.FirstPage)
	}
}

func TestNoPerPageInLinkHeader(t *testing.T) {
	r := responseWithLink(`<https://api.github.com/x?page=2>; rel="next"`)
	if r.NextPage != 2 {
		t.Fatalf("NextPage: got %d, want 2", r.NextPage)
	}
	if r.PerPage != 0 {
		t.Fatalf("PerPage: got %d, want 0 when server reports none", r.PerPage)
	}
	next, ok := r.NextListOptions()
	if !ok || next.Query().Encode() != "page=2" {
		t.Fatalf("next: got %+v ok=%v, want page=2 only", next, ok)
	}
}

func TestNoNextPage(t *testing.T) {
	r := responseWithLink(`<https://api.github.com/x?page=1&per_page=30>; rel="prev"`)
	if _, ok := r.NextListOptions(); ok {
		t.Fatal("NextListOptions: expected ok=false with no next link")
	}
}

func TestMalformedLinkHeaderIgnored(t *testing.T) {
	r := responseWithLink(`not-a-link, <https://api.github.com/x?page=abc&per_page=-5>; rel="next"`)
	if r.NextPage != 0 || r.PerPage != 0 {
		t.Fatalf("malformed header: got NextPage=%d PerPage=%d, want 0/0", r.NextPage, r.PerPage)
	}
}

func TestListOptionsQueryOmitsZeroValues(t *testing.T) {
	if got := (ListOptions{}).Query().Encode(); got != "" {
		t.Fatalf("zero options: got %q, want empty", got)
	}
	if got := (ListOptions{Page: 1}).Query().Encode(); got != "page=1" {
		t.Fatalf("page only: got %q, want page=1", got)
	}
}

func TestNextLinkPerPagePreferred(t *testing.T) {
	r := responseWithLink(
		`<https://api.github.com/x?page=5&per_page=100>; rel="last", ` +
			`<https://api.github.com/x?page=2&per_page=30>; rel="next"`)
	if r.PerPage != 30 {
		t.Fatalf("PerPage: got %d, want 30 from next link", r.PerPage)
	}
}

func TestRelParameterSpacingAndMultipleValues(t *testing.T) {
	r := responseWithLink(`<https://api.github.com/x?page=2&per_page=30>; rel = "next last"`)
	if r.NextPage != 2 || r.LastPage != 2 || r.PerPage != 30 {
		t.Fatalf("got next=%d last=%d perPage=%d, want 2/2/30", r.NextPage, r.LastPage, r.PerPage)
	}
}

func TestCommaInsideLinkURL(t *testing.T) {
	r := responseWithLink(
		`<https://api.github.com/x?filter=a,b&page=2&per_page=30>; rel="next", ` +
			`<https://api.github.com/x?page=5&per_page=30>; rel="last"`)
	if r.NextPage != 2 || r.LastPage != 5 || r.PerPage != 30 {
		t.Fatalf("got next=%d last=%d perPage=%d, want 2/5/30", r.NextPage, r.LastPage, r.PerPage)
	}
}

func TestNegativeOptionsOmitted(t *testing.T) {
	if got := (ListOptions{Page: -1, PerPage: -30}).Query().Encode(); got != "" {
		t.Fatalf("negative options: got %q, want empty", got)
	}
}
