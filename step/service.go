// Package step executes individual build steps and runs post-build cleanup.
package step

import (
	"context"
	"time"

	"github.com/supanadit/forge/domain"
)

// Operations executes an ordered list of operations.
//
//go:generate mockery --name Operations
type Operations interface {
	RunStep(ctx context.Context, ops []domain.Operation, sctx domain.StepContext) (sourceDir, prefix string, err error)
}

// Cleaner performs end-of-build package cleanup.
//
//go:generate mockery --name Cleaner
type Cleaner interface {
	Cleanup(ctx context.Context, verbose bool) error
}

// FetchCleaner clears the fetch cache when no-cache builds finish.
type FetchCleaner interface {
	ClearCache() error
}

// Service runs build steps and coordinates post-build cleanup.
type Service struct {
	ops          Operations
	pkgCleaner   Cleaner
	fetchCleaner FetchCleaner
}

// NewService creates a step service.
func NewService(ops Operations, pkgCleaner Cleaner, fetchCleaner FetchCleaner) *Service {
	return &Service{
		ops:          ops,
		pkgCleaner:   pkgCleaner,
		fetchCleaner: fetchCleaner,
	}
}

// Execute runs all operations in step sequentially and returns its result.
func (s *Service) Execute(ctx context.Context, st domain.Step, sctx domain.StepContext) (domain.StepResult, error) {
	start := time.Now()
	res := domain.StepResult{
		Name:   st.Name,
		Status: domain.StepStatusSuccess,
	}
	sourceDir, prefix, err := s.ops.RunStep(ctx, st.Ops, sctx)
	res.Duration = time.Since(start)
	if err != nil {
		res.Status = domain.StepStatusFailed
		res.Err = err
		return res, err
	}
	res.SourceDir = sourceDir
	res.Prefix = prefix
	return res, nil
}

// Cleanup clears the fetch cache (when opts.NoCache is true) and runs the
// package cleanup lifecycle.
func (s *Service) Cleanup(ctx context.Context, opts domain.CleanupOptions) error {
	if opts.NoCache && s.fetchCleaner != nil {
		if err := s.fetchCleaner.ClearCache(); err != nil {
			return err
		}
	}
	if s.pkgCleaner != nil {
		return s.pkgCleaner.Cleanup(ctx, opts.Verbose)
	}
	return nil
}
