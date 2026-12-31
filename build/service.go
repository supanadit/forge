// Package build orchestrates manifest loading, topological scheduling,
// parallel step execution, and post-build cleanup.
package build

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/pkg/interpolation"
	"github.com/supanadit/forge/pkg/topo"
)

// ManifestSource loads a resolved manifest from a path.
//
//go:generate mockery --name ManifestSource
type ManifestSource interface {
	Load(ctx context.Context, path string) (domain.Manifest, error)
}

// StepExecutor runs steps, prunes stale cache entries, and performs cleanup.
//
//go:generate mockery --name StepExecutor
type StepExecutor interface {
	Execute(ctx context.Context, step domain.Step, sctx domain.StepContext) (domain.StepResult, error)
	Prune(project, cacheDir string, validSteps map[string]bool) error
	Cleanup(ctx context.Context, opts domain.CleanupOptions) error
}

// SBOMGenerator emits an SBOM document from a completed build.
type SBOMGenerator interface {
	GenerateFromManifest(ctx context.Context, in domain.SBOMInput) (domain.SBOMDocument, error)
}

// Service orchestrates the build pipeline.
type Service struct {
	manifest ManifestSource
	executor StepExecutor
	sbom     SBOMGenerator
}

// NewService creates a build service.
func NewService(m ManifestSource, e StepExecutor, sbomGen SBOMGenerator) *Service {
	return &Service{manifest: m, executor: e, sbom: sbomGen}
}

// Build loads the manifest, plans execution order, and runs steps in parallel
// levels respecting opts.Parallel and opts.FailFast.
func (s *Service) Build(ctx context.Context, manifestPath string, opts domain.BuildOptions) (domain.BuildResult, error) {
	start := time.Now()

	m, err := s.manifest.Load(ctx, manifestPath)
	if err != nil {
		return domain.BuildResult{}, err
	}
	opts.NoCache = opts.NoCache || m.Project.NoCache
	opts.Slim = opts.Slim || m.Project.Slim

	plan, err := schedule(m.Steps)
	if err != nil {
		return domain.BuildResult{}, err
	}
	if opts.DryRun {
		return domain.BuildResult{Steps: dryRunResults(plan), TotalDuration: time.Since(start)}, nil
	}

	byName := make(map[string]domain.Step, len(m.Steps))
	valid := make(map[string]bool, len(m.Steps))
	for _, st := range m.Steps {
		byName[st.Name] = st
		valid[st.Name] = true
	}

	if !opts.NoCache {
		_ = s.executor.Prune(m.Project.Name, opts.CacheDir, valid)
	}

	vars := resolveVars(m.Vars, opts.VarOverrides)
	lookup := interpolation.EnvLookup(vars)
	reg := resolveRegistry(m.Registry, lookup)
	state := &runState{
		byName:   byName,
		vars:     vars,
		registry: reg,
		project:  m.Project.Name,
		opts:     opts,
		previous: make(map[string]domain.StepResult, len(m.Steps)),
		failed:   make(map[string]bool),
	}

	results := s.executePlan(ctx, plan, state)
	res := domain.BuildResult{Steps: results, TotalDuration: time.Since(start)}

	if opts.FailFast && state.firstErr != nil {
		return res, state.firstErr
	}
	// Emit SBOM before Cleanup so fetched source trees (for license detection)
	// and OS package copyright files are still present on disk.
	sbomPath := opts.SBOMPath
	if sbomPath == "" {
		sbomPath = m.Project.SBOM
	}
	var prefixes []string
	seenPrefix := map[string]bool{}
	srcDirs := make(map[string]string, len(results))
	for _, r := range results {
		if r.SourceDir != "" {
			srcDirs[r.Name] = r.SourceDir
		}
		if r.Prefix != "" && !seenPrefix[r.Prefix] {
			seenPrefix[r.Prefix] = true
			prefixes = append(prefixes, r.Prefix)
		}
	}
	if sbomPath != "" && s.sbom != nil && state.firstErr == nil {
		if _, err := s.sbom.GenerateFromManifest(ctx, domain.SBOMInput{
			Manifest:   m,
			Vars:       vars,
			SourceDirs: srcDirs,
			Options:    domain.SBOMOptions{OutputPath: sbomPath, PkgManager: opts.PkgManager},
		}); err != nil {
			return res, err
		}
	}
	if err := s.executor.Cleanup(ctx, domain.CleanupOptions{
		Verbose:  opts.Verbose,
		NoCache:  opts.NoCache,
		Slim:     opts.Slim,
		Prefixes: prefixes,
	}); err != nil {
		return res, err
	}
	return res, state.firstErr
}

type runState struct {
	mu       sync.Mutex
	byName   map[string]domain.Step
	vars     map[string]string
	registry domain.Registry
	project  string
	opts     domain.BuildOptions
	previous map[string]domain.StepResult
	failed   map[string]bool
	firstErr error
	stop     bool
}

func (s *Service) executePlan(ctx context.Context, plan domain.ExecutionPlan, st *runState) []domain.StepResult {
	results := make([]domain.StepResult, 0, len(plan.Order))
	var sem chan struct{}
	if st.opts.Parallel > 0 {
		sem = make(chan struct{}, st.opts.Parallel)
	}

	for _, level := range plan.Levels {
		if st.shouldAbort() {
			break
		}
		var wg sync.WaitGroup
		levelResults := make([]domain.StepResult, len(level))
		for i, name := range level {
			wg.Add(1)
			go func(idx int, stepName string) {
				defer wg.Done()
				if sem != nil {
					sem <- struct{}{}
					defer func() { <-sem }()
				}
				levelResults[idx] = s.runOne(ctx, stepName, st)
			}(i, name)
		}
		wg.Wait()
		results = append(results, levelResults...)
	}
	return results
}

func (s *Service) runOne(ctx context.Context, name string, st *runState) domain.StepResult {
	step := st.byName[name]
	st.mu.Lock()
	if st.stop || hasFailedDep(step.DependsOn, st.failed) {
		st.mu.Unlock()
		st.markFailed(name, nil, false)
		return domain.StepResult{Name: name, Status: domain.StepStatusSkipped}
	}
	prevCopy := make(map[string]domain.StepResult, len(st.previous))
	for k, v := range st.previous {
		prevCopy[k] = v
	}
	st.mu.Unlock()

	sctx := domain.StepContext{
		Vars:       st.vars,
		Previous:   prevCopy,
		Verbose:    st.opts.Verbose,
		Project:    st.project,
		CacheDir:   st.opts.CacheDir,
		NoCache:    st.opts.NoCache,
		PkgManager: st.opts.PkgManager,
		DestDir:    st.opts.DestDir,
		Registry:   st.registry,
	}
	res, err := s.executor.Execute(ctx, step, sctx)
	if err != nil {
		res.Name = name
		res.Status = domain.StepStatusFailed
		res.Err = err
		st.markFailed(name, err, st.opts.FailFast)
		return res
	}
	st.mu.Lock()
	st.previous[name] = res
	st.mu.Unlock()
	return res
}

func (st *runState) shouldAbort() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.stop && st.opts.FailFast
}

func (st *runState) markFailed(name string, err error, triggerStop bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.failed[name] = true
	if err != nil && st.firstErr == nil {
		st.firstErr = err
	}
	if triggerStop {
		st.stop = true
	}
}

func hasFailedDep(deps []string, failed map[string]bool) bool {
	for _, d := range deps {
		if failed[d] {
			return true
		}
	}
	return false
}

func schedule(steps []domain.Step) (domain.ExecutionPlan, error) {
	nodes := make([]topo.Node, len(steps))
	for i, st := range steps {
		nodes[i] = topo.Node{Name: st.Name, Deps: st.DependsOn}
	}
	plan, err := topo.Sort(nodes)
	if err != nil {
		switch {
		case errors.Is(err, topo.ErrDuplicateNode):
			return domain.ExecutionPlan{}, fmt.Errorf("%w: %v", domain.ErrDuplicateStep, err)
		case errors.Is(err, topo.ErrUnknownDep):
			return domain.ExecutionPlan{}, fmt.Errorf("%w: %v", domain.ErrUnknownDependency, err)
		case errors.Is(err, topo.ErrCycle):
			return domain.ExecutionPlan{}, fmt.Errorf("%w: %v", domain.ErrCircularDependency, err)
		default:
			return domain.ExecutionPlan{}, err
		}
	}
	return domain.ExecutionPlan{Levels: plan.Levels, Order: plan.Order}, nil
}

func dryRunResults(plan domain.ExecutionPlan) []domain.StepResult {
	res := make([]domain.StepResult, 0, len(plan.Order))
	for _, name := range plan.Order {
		res = append(res, domain.StepResult{Name: name, Status: domain.StepStatusPending})
	}
	return res
}

func resolveRegistry(reg domain.Registry, lookup interpolation.Lookup) domain.Registry {
	out := domain.Registry{
		URL:  interpolation.Replace(reg.URL, lookup),
		ABI:  interpolation.Replace(reg.ABI, lookup),
		Arch: interpolation.Replace(reg.Arch, lookup),
		Root: interpolation.Replace(reg.Root, lookup),
	}
	if out.URL == "" {
		out.URL = os.Getenv("FORGE_REGISTRY")
	}
	if out.ABI == "" {
		out.ABI = os.Getenv("FORGE_ABI")
	}
	if out.Arch == "" {
		out.Arch = os.Getenv("FORGE_ARCH")
	}
	if out.Root == "" {
		out.Root = os.Getenv("FORGE_ROOT")
	}
	return out
}

func resolveVars(manifestVars map[string]string, overrides []string) map[string]string {
	envVars := interpolation.EnvToVars(os.Environ())
	merged := interpolation.MergeVars(manifestVars, envVars)
	for _, kv := range overrides {
		if k, v, ok := strings.Cut(kv, "="); ok {
			merged[k] = v
		}
	}
	return merged
}
