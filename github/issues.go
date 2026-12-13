package github

import (
	"context"
	"fmt"
	"net/http"
)

// Issue represents a GitHub issue.
type Issue struct {
	Number *int    `json:"number,omitempty"`
	Title  *string `json:"title,omitempty"`
}

// IssuesService handles communication with the issue related methods of the
// GitHub API.
type IssuesService service

// ListByRepo lists the issues of a repository, following the pagination
// parameters in opts.
func (s *IssuesService) ListByRepo(ctx context.Context, owner, repo string, opts *ListOptions) ([]*Issue, *Response, error) {
	u := fmt.Sprintf("repos/%v/%v/issues", owner, repo)
	u, err := addOptions(u, opts)
	if err != nil {
		return nil, nil, err
	}

	req, err := s.client.NewRequest(http.MethodGet, u)
	if err != nil {
		return nil, nil, err
	}

	var issues []*Issue
	resp, err := s.client.Do(ctx, req, &issues)
	if err != nil {
		return nil, resp, err
	}
	return issues, resp, nil
}
