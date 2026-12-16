// Copyright 2013 The go-github AUTHORS. All rights reserved.
//
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package github

import (
	"context"
	"fmt"
)

// Repository represents a GitHub repository.
type Repository struct {
	ID   *int64  `json:"id,omitempty"`
	Name *string `json:"name,omitempty"`
}

// RepositoriesService handles communication with the repository related
// methods of the GitHub API.
type RepositoriesService service

// List lists the repositories of a user.
//
// GitHub API docs: https://docs.github.com/rest/repos/repos#list-repositories-for-a-user
func (s *RepositoriesService) List(ctx context.Context, user string, opts *ListOptions) ([]*Repository, *Response, error) {
	u := fmt.Sprintf("users/%v/repos", user)
	req, err := s.client.NewRequest("GET", u, opts)
	if err != nil {
		return nil, nil, err
	}

	var repos []*Repository
	resp, err := s.client.Do(ctx, req, &repos)
	if err != nil {
		return repos, resp, err
	}
	return repos, resp, nil
}
