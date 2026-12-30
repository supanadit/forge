// Package fetch is the use case for acquiring source code.
package fetch

import (
	"context"

	"github.com/supanadit/forge/domain"
)

// FetchRepository is the contract for acquiring source trees.
//
//go:generate mockery --name FetchRepository
type FetchRepository interface {
	FetchArchive(ctx context.Context, spec domain.ArchiveFetch) (sourceDir string, err error)
	FetchGit(ctx context.Context, spec domain.GitFetch, verbose bool) (sourceDir string, err error)
	ClearCache() error
}

// Service is the fetch use case.
type Service struct {
	repo FetchRepository
}

// NewService creates a fetch service backed by the given repository.
func NewService(r FetchRepository) *Service {
	return &Service{repo: r}
}

// FetchArchive downloads and extracts an archive, returning the source dir.
func (s *Service) FetchArchive(ctx context.Context, spec domain.ArchiveFetch) (string, error) {
	return s.repo.FetchArchive(ctx, spec)
}

// FetchGit clones a git repository, returning the source dir.
func (s *Service) FetchGit(ctx context.Context, spec domain.GitFetch, verbose bool) (string, error) {
	return s.repo.FetchGit(ctx, spec, verbose)
}

// ClearCache removes downloaded archives and extracted source trees.
func (s *Service) ClearCache() error {
	return s.repo.ClearCache()
}
