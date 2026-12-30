// Package step executes individual build steps and runs post-build cleanup.
package step

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/pkg/process"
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

// Cleanup clears the fetch cache (when NoCache or Slim is set), runs the
// package cleanup lifecycle, and when Slim is true prunes docs/static libs and
// strips ELF debug symbols under installed prefixes.
func (s *Service) Cleanup(ctx context.Context, opts domain.CleanupOptions) error {
	if (opts.NoCache || opts.Slim) && s.fetchCleaner != nil {
		if err := s.fetchCleaner.ClearCache(); err != nil {
			return err
		}
	}
	if s.pkgCleaner != nil {
		if err := s.pkgCleaner.Cleanup(ctx, opts.Verbose); err != nil {
			return err
		}
	}
	if opts.Slim {
		slimPrefixes(ctx, opts.Prefixes)
	}
	return nil
}

func slimPrefixes(ctx context.Context, prefixes []string) {
	stripBin, _ := exec.LookPath("strip")
	for _, prefix := range prefixes {
		if prefix == "" || prefix == "/" {
			continue
		}
		for _, sub := range []string{"share/doc", "share/man", "share/info"} {
			_ = os.RemoveAll(filepath.Join(prefix, sub))
		}
		_ = filepath.WalkDir(prefix, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if strings.HasSuffix(p, ".a") || strings.HasSuffix(p, ".la") {
				_ = os.Remove(p)
				return nil
			}
			if stripBin != "" && isELF(p) {
				_, _ = process.Quiet(ctx, exec.Command(stripBin, "--strip-unneeded", p))
			}
			return nil
		})
	}
}

func isELF(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var magic [4]byte
	n, _ := f.Read(magic[:])
	return n == 4 && magic[0] == 0x7f && magic[1] == 'E' && magic[2] == 'L' && magic[3] == 'F'
}
