// Package compile is the use case for compiling and installing source trees.
package compile

import (
	"context"

	"github.com/supanadit/forge/domain"
)

// CompileRepository is the contract for compiling and installing source trees.
//
//go:generate mockery --name CompileRepository
type CompileRepository interface {
	Build(ctx context.Context, req domain.CompileRequest) (domain.CompileResult, error)
	Install(ctx context.Context, req domain.InstallRequest) error
}

// Service is the compile use case.
type Service struct {
	repo CompileRepository
}

// NewService creates a compile service backed by the given repository.
func NewService(r CompileRepository) *Service {
	return &Service{repo: r}
}

// Build compiles the source tree described by req and returns the build dir
// and resolved build strategy.
func (s *Service) Build(ctx context.Context, req domain.CompileRequest) (domain.CompileResult, error) {
	return s.repo.Build(ctx, req)
}

// Install installs a previously built tree described by req.
func (s *Service) Install(ctx context.Context, req domain.InstallRequest) error {
	return s.repo.Install(ctx, req)
}
