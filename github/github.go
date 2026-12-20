// Package github provides a client for the GitHub API.
package github

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/go-querystring/query"
)

// DefaultPerPage is the default page size used when PerPage is 0.
// This matches GitHub API's default behavior.
const DefaultPerPage = 30

// Client manages communication with the GitHub API.
type Client struct {
	client *http.Client
}

// NewClient returns a new GitHub API client.
func NewClient(httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &Client{client: httpClient}
}

// ListOptions specifies common optional parameters to various list API methods.
type ListOptions struct {
	// For paginated result sets, the page number to request.
	Page int `url:"page,omitempty"`

	// For paginated result sets, the number of results to include per page.
	// When PerPage is 0, it defaults to DefaultPerPage (30) to match GitHub API behavior.
	PerPage int `url:"per_page,omitempty"`
}

// Response is a GitHub API response. It wraps the standard http.Response
// and provides convenient access to pagination values.
type Response struct {
	*http.Response

	// ExplicitFirstPage indicates whether the response explicitly states it's the first page.
	ExplicitFirstPage bool
	// ExplicitLastPage indicates whether the response explicitly states it's the last page.
	ExplicitLastPage bool

	// NextPage is the page number of the next page of results, or 0 if there is no next page.
	NextPage int
	// PrevPage is the page number of the previous page of results, or 0 if there is no previous page.
	PrevPage int
	// FirstPage is the page number of the first page of results, or 0 if not explicitly provided.
	FirstPage int
	// LastPage is the page number of the last page of results, or 0 if not explicitly provided.
	LastPage int

	// PageCount is the total number of pages if provided by the API.
	PageCount int
}

// parsePagination parses the Link header from the response and populates
// the pagination fields in the Response struct.
//
// The Link header format is:
// <https://api.github.com/resource?page=2&per_page=30>; rel="next",
// <https://api.github.com/resource?page=5&per_page=30>; rel="last"
func (r *Response) parsePagination() {
	// Reset all pagination fields
	r.ExplicitFirstPage = false
	r.ExplicitLastPage = false
	r.NextPage = 0
	r.PrevPage = 0
	r.FirstPage = 0
	r.LastPage = 0
	r.PageCount = 0

	if r.Response == nil || r.Response.Header == nil {
		return
	}

	linkHeader := r.Response.Header.Get("Link")
	if linkHeader == "" {
		return
	}

	// Parse each link in the Link header
	// Format: <url>; rel="relation", <url>; rel="relation"
	links := strings.Split(linkHeader, ",")
	for _, link := range links {
		link = strings.TrimSpace(link)
		if link == "" {
			continue
		}

		// Split into URL and rel parts
		parts := strings.Split(link, ";")
		if len(parts) < 2 {
			continue
		}

		urlPart := strings.TrimSpace(parts[0])
		relPart := strings.TrimSpace(parts[1])

		// Extract URL from angle brackets
		if !strings.HasPrefix(urlPart, "<") || !strings.HasSuffix(urlPart, ">") {
			continue
		}
		urlStr := urlPart[1 : len(urlPart)-1]

		// Extract relation type
		relMatch := regexp.MustCompile(`rel="([^"]+)"`).FindStringSubmatch(relPart)
		if len(relMatch) < 2 {
			continue
		}
		rel := relMatch[1]

		// Parse the URL to extract page parameter
		parsedURL, err := url.Parse(urlStr)
		if err != nil {
			continue
		}

		pageStr := parsedURL.Query().Get("page")
		if pageStr == "" {
			continue
		}

		page, err := strconv.Atoi(pageStr)
		if err != nil {
			continue
		}

		// Set the appropriate pagination field based on relation
		switch rel {
		case "next":
			r.NextPage = page
		case "prev":
			r.PrevPage = page
		case "first":
			r.ExplicitFirstPage = true
			r.FirstPage = page
		case "last":
			r.ExplicitLastPage = true
			r.LastPage = page
		}
	}
}

// addOptions adds the parameters in opt as URL query parameters to s.
// opt must be a struct. If opt is nil, no parameters are added.
//
// This function handles the special case where ListOptions.PerPage is 0,
// treating it as DefaultPerPage to ensure consistent pagination behavior.
func addOptions(s string, opt interface{}) (string, error) {
	v := url.Values{}

	if opt != nil {
		// Check if this is a ListOptions and handle PerPage=0 specially
		if listOpts, ok := opt.(*ListOptions); ok {
			if listOpts.PerPage == 0 {
				// Create a copy with default value to avoid modifying the original
				defaultOpts := *listOpts
				defaultOpts.PerPage = DefaultPerPage
				opt = &defaultOpts
			}
		} else if listOpts, ok := opt.(ListOptions); ok {
			if listOpts.PerPage == 0 {
				defaultOpts := listOpts
				defaultOpts.PerPage = DefaultPerPage
				opt = defaultOpts
			}
		}

		q, err := query.Values(opt)
		if err != nil {
			return s, err
		}
		for key, values := range q {
			for _, value := range values {
				v.Add(key, value)
			}
		}
	}

	// Parse the base URL
	u, err := url.Parse(s)
	if err != nil {
		return s, err
	}

	// Merge existing query parameters
	existingQuery := u.Query()
	for key, values := range existingQuery {
		for _, value := range values {
			v.Add(key, value)
		}
	}

	u.RawQuery = v.Encode()
	return u.String(), nil
}
