// Package github provides pagination types and helpers for GitHub API
// list endpoints.
//
// Pagination contract (issue #5): ListOptions.PerPage == 0 means "use the
// server default" and is omitted from the request query string
// (omitempty). The effective page size the server actually used is
// reported back in the Link header; parsePagination captures it in
// Response.PerPage so callers can carry it into follow-up requests
// (see Response.NextListOptions) instead of silently dropping back to a
// possibly different default on the next page.
package github

import (
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
)

// ListOptions specifies the optional parameters to various List methods
// that support pagination.
type ListOptions struct {
	// Page of results to retrieve. Zero omits the parameter, which the
	// GitHub API treats as page 1.
	Page int `url:"page,omitempty"`

	// PerPage is the number of results per page. Zero omits the
	// parameter and lets the server apply its default page size
	// (typically 30). The effective size is echoed in the Link header
	// and exposed as Response.PerPage; copy it into the ListOptions of
	// follow-up requests (or use Response.NextListOptions) so every
	// page of a walk uses the same page size.
	PerPage int `url:"per_page,omitempty"`
}

// Response wraps an http.Response and carries the pagination state parsed
// from its Link header. Page fields are zero when the corresponding rel
// is absent.
type Response struct {
	*http.Response

	NextPage  int
	PrevPage  int
	FirstPage int
	LastPage  int

	// PerPage is the effective per_page value parsed from the Link
	// header, i.e. the page size the server actually used — including
	// when the request left ListOptions.PerPage at 0 and relied on the
	// server default. It is 0 when the Link header carries no valid
	// per_page; no default is invented in that case.
	PerPage int
}

// NextListOptions returns ListOptions for the next page that preserve the
// effective page size reported by the server. ok is false when there is
// no next page.
func (r *Response) NextListOptions() (opts ListOptions, ok bool) {
	if r == nil || r.NextPage == 0 {
		return ListOptions{}, false
	}
	return ListOptions{Page: r.NextPage, PerPage: r.PerPage}, true
}

// newResponse builds a Response from an http.Response, parsing pagination
// links when present. A malformed Link header never fails the response;
// unparseable entries are skipped.
func newResponse(r *http.Response) *Response {
	resp := &Response{Response: r}
	resp.parsePagination()
	return resp
}

// parsePagination extracts page numbers and the effective per_page from
// the Link header. per_page is taken from the first rel link that carries
// a valid positive value; later links repeat the same value, and keeping
// the first avoids a malformed later link overwriting a good one.
func (r *Response) parsePagination() {
	if r.Response == nil {
		return
	}
	for _, link := range strings.Split(r.Header.Get("Link"), ",") {
		segments := strings.Split(strings.TrimSpace(link), ";")
		if len(segments) < 2 {
			continue
		}
		href := strings.TrimSpace(segments[0])
		if len(href) < 2 || href[0] != '<' || href[len(href)-1] != '>' {
			continue
		}
		u, err := url.Parse(href[1 : len(href)-1])
		if err != nil {
			continue
		}
		q := u.Query()
		if r.PerPage == 0 {
			if pp, err := strconv.Atoi(q.Get("per_page")); err == nil && pp > 0 {
				r.PerPage = pp
			}
		}
		page, err := strconv.Atoi(q.Get("page"))
		if err != nil || page <= 0 {
			continue
		}
		for _, segment := range segments[1:] {
			segment = strings.TrimSpace(segment)
			if !strings.HasPrefix(segment, "rel=") {
				continue
			}
			switch strings.Trim(strings.TrimPrefix(segment, "rel="), `"`) {
			case "next":
				r.NextPage = page
			case "prev":
				r.PrevPage = page
			case "first":
				r.FirstPage = page
			case "last":
				r.LastPage = page
			}
		}
	}
}

// addOptions encodes opts (a struct, or pointer to one, whose fields carry
// `url` tags) into the query string of s. Fields tagged omitempty are
// skipped at their zero value — in particular ListOptions{PerPage: 0}
// produces no per_page parameter, deferring to the server default.
// Embedded structs such as an embedded ListOptions are flattened.
// Existing query parameters in s are preserved; an option field with the
// same name replaces them.
func addOptions(s string, opts any) (string, error) {
	v := reflect.ValueOf(opts)
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return s, nil
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return s, fmt.Errorf("addOptions: expected struct or pointer to struct, got %T", opts)
	}
	u, err := url.Parse(s)
	if err != nil {
		return s, err
	}
	q := u.Query()
	if err := encodeOptions(q, v); err != nil {
		return s, err
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func encodeOptions(q url.Values, v reflect.Value) error {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if field.PkgPath != "" && !field.Anonymous {
			continue // unexported
		}
		fv := v.Field(i)
		tag := field.Tag.Get("url")
		name, tagOpts, _ := strings.Cut(tag, ",")
		if name == "-" {
			continue
		}
		if field.Anonymous && name == "" {
			ev := fv
			if ev.Kind() == reflect.Pointer {
				if ev.IsNil() {
					continue
				}
				ev = ev.Elem()
			}
			if ev.Kind() == reflect.Struct {
				if err := encodeOptions(q, ev); err != nil {
					return err
				}
				continue
			}
		}
		if name == "" {
			name = strings.ToLower(field.Name)
		}
		if strings.Contains(tagOpts, "omitempty") && fv.IsZero() {
			continue
		}
		switch fv.Kind() {
		case reflect.String:
			q.Set(name, fv.String())
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			q.Set(name, strconv.FormatInt(fv.Int(), 10))
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			q.Set(name, strconv.FormatUint(fv.Uint(), 10))
		case reflect.Bool:
			q.Set(name, strconv.FormatBool(fv.Bool()))
		default:
			return fmt.Errorf("addOptions: unsupported field type %s for %q", fv.Type(), name)
		}
	}
	return nil
}
