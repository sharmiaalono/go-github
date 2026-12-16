// Copyright 2013 The go-github AUTHORS. All rights reserved.
//
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package github

import (
	"context"
	"fmt"
)

// PullRequest represents a GitHub pull request.
type PullRequest struct {
	Number *int    `json:"number,omitempty"`
	Title  *string `json:"title,omitempty"`
	State  *string `json:"state,omitempty"`
}

// PullRequestListOptions specifies the optional parameters to the
// PullsService list methods.
type PullRequestListOptions struct {
	ListOptions

	// State filters pull requests by state: "open", "closed" or "all".
	State string `url:"state,omitempty"`

	// Sort orders the results: "created", "updated", "popularity" or
	// "long-running".
	Sort string `url:"sort,omitempty"`
}

// PullsService handles communication with the pull request related methods of
// the GitHub API.
type PullsService service

// List lists the pull requests of a repository.
//
// GitHub API docs: https://docs.github.com/rest/pulls/pulls#list-pull-requests
func (s *PullsService) List(ctx context.Context, owner, repo string, opts *PullRequestListOptions) ([]*PullRequest, *Response, error) {
	u := fmt.Sprintf("repos/%v/%v/pulls", owner, repo)
	req, err := s.client.NewRequest("GET", u, opts)
	if err != nil {
		return nil, nil, err
	}

	var pulls []*PullRequest
	resp, err := s.client.Do(ctx, req, &pulls)
	if err != nil {
		return pulls, resp, err
	}
	return pulls, resp, nil
}
