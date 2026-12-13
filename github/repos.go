package github

import (
	"context"
	"fmt"
	"net/http"
)

// Repository represents a GitHub repository.
type Repository struct {
	ID       *int64  `json:"id,omitempty"`
	Name     *string `json:"name,omitempty"`
	FullName *string `json:"full_name,omitempty"`
}

// RepositoriesService handles communication with the repository related methods
// of the GitHub API.
type RepositoriesService service

// List lists the repositories of an organization, following the pagination
// parameters in opts.
func (s *RepositoriesService) List(ctx context.Context, org string, opts *ListOptions) ([]*Repository, *Response, error) {
	u := fmt.Sprintf("orgs/%v/repos", org)
	u, err := addOptions(u, opts)
	if err != nil {
		return nil, nil, err
	}

	req, err := s.client.NewRequest(http.MethodGet, u)
	if err != nil {
		return nil, nil, err
	}

	var repos []*Repository
	resp, err := s.client.Do(ctx, req, &repos)
	if err != nil {
		return nil, resp, err
	}
	return repos, resp, nil
}
