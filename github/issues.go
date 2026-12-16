// Copyright 2013 The go-github AUTHORS. All rights reserved.
//
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package github

import (
	"context"
	"fmt"
)

// Issue represents a GitHub issue.
type Issue struct {
	Number *int    `json:"number,omitempty"`
	Title  *string `json:"title,omitempty"`
	State  *string `json:"state,omitempty"`
}

// IssueListOptions specifies the optional parameters to the IssuesService
// list methods. It embeds ListOptions, so pagination fields are flattened into
// the same query string as the endpoint-specific ones.
type IssueListOptions struct {
	ListOptions

	// State filters issues by state: "open", "closed" or "all".
	State string `url:"state,omitempty"`

	// Sort orders the results: "created", "updated" or "comments".
	Sort string `url:"sort,omitempty"`
}

// IssuesService handles communication with the issue related methods of the
// GitHub API.
type IssuesService service

// ListByRepo lists the issues for a repository.
//
// GitHub API docs: https://docs.github.com/rest/issues/issues#list-repository-issues
func (s *IssuesService) ListByRepo(ctx context.Context, owner, repo string, opts *IssueListOptions) ([]*Issue, *Response, error) {
	u := fmt.Sprintf("repos/%v/%v/issues", owner, repo)
	req, err := s.client.NewRequest("GET", u, opts)
	if err != nil {
		return nil, nil, err
	}

	var issues []*Issue
	resp, err := s.client.Do(ctx, req, &issues)
	if err != nil {
		return issues, resp, err
	}
	return issues, resp, nil
}
