// Package cache manages step-level build caching, content-key hashing, and
// artifact restoration through consumer-owned storage and verification ports.
package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/pkg/interpolation"
	"github.com/supanadit/forge/pkg/version"
)

// CacheStore persists cache metadata entries and artifact archives.
//
//go:generate mockery --name CacheStore
type CacheStore interface {
	Lookup(ref domain.CacheRef) (domain.CacheEntry, bool)
	Save(ref domain.CacheRef, entry domain.CacheEntry) error
	Prune(dir, project string, validSteps map[string]bool) error
	List(dir, project string) ([]string, error)
	SaveArtifact(ctx context.Context, ref domain.CacheRef, paths []string) error
	RestoreArtifact(ctx context.Context, ref domain.CacheRef) error
}

// PackageChecker reports whether a package is installed on the current OS.
//
//go:generate mockery --name PackageChecker
type PackageChecker interface {
	Installed(pkg string) bool
}

// StepRunner is the underlying step executor wrapped by CachedExecutor.
type StepRunner interface {
	Execute(ctx context.Context, step domain.Step, sctx domain.StepContext) (domain.StepResult, error)
	Cleanup(ctx context.Context, opts domain.CleanupOptions) error
}

// Service manages cache maintenance and exposes the store for CachedExecutor.
type Service struct {
	store   CacheStore
	checker PackageChecker
}

// NewService creates a cache service backed by store and optional checker.
func NewService(store CacheStore, checker PackageChecker) *Service {
	return &Service{store: store, checker: checker}
}

// Prune removes cache entries for steps not in validSteps (all when nil).
func (s *Service) Prune(project string, validSteps map[string]bool) error {
	return s.store.Prune("", project, validSteps)
}

// List returns cache entry paths for a project.
func (s *Service) List(project string) ([]string, error) {
	return s.store.List("", project)
}

// CachedExecutor wraps a StepRunner with content-addressed caching and
// artifact restore.
type CachedExecutor struct {
	inner StepRunner
	cache *Service
}

// NewCachedExecutor wraps inner with cache svc.
func NewCachedExecutor(inner StepRunner, svc *Service) *CachedExecutor {
	return &CachedExecutor{inner: inner, cache: svc}
}

// Execute checks the cache before running step, restoring artifacts if the
// filesystem was reset.
func (e *CachedExecutor) Execute(ctx context.Context, step domain.Step, sctx domain.StepContext) (domain.StepResult, error) {
	if sctx.NoCache || !Cacheable(step) {
		return e.exec(ctx, step, sctx)
	}
	deps := SortedDeps(step, sctx.Previous)
	key := ComputeKey(step, sctx.Vars, deps)
	ref := domain.CacheRef{Dir: sctx.CacheDir, Project: sctx.Project, Name: step.Name, Key: key}

	if entry, ok := e.cache.store.Lookup(ref); ok {
		if Verify(step, entry, sctx, e.cache.checker) {
			return cachedResult(step.Name, entry, key), nil
		}
		if err := e.cache.store.RestoreArtifact(ctx, ref); err == nil && Verify(step, entry, sctx, e.cache.checker) {
			return cachedResult(step.Name, entry, key), nil
		}
	}

	res, err := e.exec(ctx, step, sctx)
	if err != nil {
		return res, err
	}
	res.CacheKey = key
	if res.Status == domain.StepStatusSuccess {
		_ = e.cache.store.Save(ref, domain.CacheEntry{
			SourceDir: res.SourceDir, Prefix: res.Prefix, Deps: deps, Outputs: res.Outputs,
		})
		paths := res.Outputs
		if len(paths) == 0 {
			paths = OutputPaths(step, sctx)
		}
		_ = e.cache.store.SaveArtifact(ctx, ref, paths)
	}
	return res, nil
}

// Prune removes stale cache entries for a project, honoring cacheDir override.
func (e *CachedExecutor) Prune(project, cacheDir string, validSteps map[string]bool) error {
	return e.cache.store.Prune(cacheDir, project, validSteps)
}

// Cleanup forwards post-build cleanup to the underlying runner.
func (e *CachedExecutor) Cleanup(ctx context.Context, opts domain.CleanupOptions) error {
	return e.inner.Cleanup(ctx, opts)
}

func (e *CachedExecutor) exec(ctx context.Context, step domain.Step, sctx domain.StepContext) (domain.StepResult, error) {
	res, err := e.inner.Execute(ctx, step, sctx)
	if err != nil {
		return res, fmt.Errorf("step %q: %w", step.Name, err)
	}
	return res, nil
}

func cachedResult(name string, entry domain.CacheEntry, key string) domain.StepResult {
	return domain.StepResult{
		Name: name, Status: domain.StepStatusCached, SourceDir: entry.SourceDir,
		Prefix: entry.Prefix, Outputs: entry.Outputs, CacheKey: key,
	}
}

// Cacheable reports whether a step can be cached.
func Cacheable(step domain.Step) bool { return len(step.Ops) > 0 }

// Verify checks whether all recorded or inferred outputs for step still exist.
func Verify(step domain.Step, entry domain.CacheEntry, sctx domain.StepContext, checker PackageChecker) bool {
	if len(entry.Outputs) > 0 {
		return allPathsExist(entry.Outputs)
	}
	lookup := interpolation.EnvLookup(sctx.Vars)
	checked := false
	for _, op := range step.Ops {
		if op.Packages == nil && op.SourceInstall == nil && op.BinaryInstall == nil {
			continue
		}
		checked = true
		if !verifyOp(op, lookup, sctx.Vars, checker) {
			return false
		}
	}
	return checked
}

func verifyOp(op domain.Operation, lookup interpolation.Lookup, vars map[string]string, checker PackageChecker) bool {
	if op.Packages != nil {
		if checker == nil {
			return false
		}
		for _, pkg := range runtimePackages(op.Packages, vars) {
			if !checker.Installed(pkg) {
				return false
			}
		}
		return true
	}
	if op.SourceInstall != nil {
		if len(op.SourceInstall.Verify) > 0 {
			for _, v := range op.SourceInstall.Verify {
				if !pathExists(interpolation.Replace(v.File, lookup)) {
					return false
				}
			}
			return true
		}
		if op.SourceInstall.Prefix != "" {
			return dirNonEmpty(interpolation.Replace(op.SourceInstall.Prefix, lookup))
		}
		return false
	}
	if op.BinaryInstall != nil && len(op.BinaryInstall.Copy) > 0 {
		for _, c := range op.BinaryInstall.Copy {
			if !pathExists(interpolation.Replace(c.To, lookup)) {
				return false
			}
		}
		return true
	}
	return false
}

func runtimePackages(p *domain.PackagesOp, vars map[string]string) []string {
	out := append([]string{}, p.Runtime...)
	for _, c := range p.Conditional {
		if c.Category == "runtime" {
			if val, ok := vars[c.When.Var]; ok && evalCondition(c.When, val) {
				out = append(out, c.Packages...)
			}
		}
	}
	return out
}

// OutputPaths returns all static filesystem paths produced by step's ops.
func OutputPaths(step domain.Step, sctx domain.StepContext) []string {
	lookup := interpolation.EnvLookup(sctx.Vars)
	var out []string
	for _, op := range step.Ops {
		if op.SourceInstall != nil {
			for _, v := range op.SourceInstall.Verify {
				out = append(out, interpolation.Replace(v.File, lookup))
			}
			if op.SourceInstall.Prefix != "" {
				out = append(out, interpolation.Replace(op.SourceInstall.Prefix, lookup))
			}
		}
		if op.BinaryInstall != nil {
			for _, c := range op.BinaryInstall.Copy {
				out = append(out, interpolation.Replace(c.To, lookup))
			}
		}
	}
	return out
}

// SortedDeps returns the cache keys of step's dependencies.
func SortedDeps(step domain.Step, previous map[string]domain.StepResult) map[string]string {
	deps := make(map[string]string, len(step.DependsOn))
	for _, dep := range step.DependsOn {
		if res, ok := previous[dep]; ok {
			deps[dep] = res.CacheKey
		}
	}
	return deps
}

// ComputeKey computes a deterministic SHA-256 hash of step, referenced vars
// (including bare conditional var names), and dependency cache keys.
func ComputeKey(step domain.Step, vars map[string]string, deps map[string]string) string {
	h := sha256.New()
	write := func(v ...string) {
		for _, s := range v {
			h.Write([]byte(s))
			h.Write([]byte{0})
		}
	}
	// encoding/json marshals struct fields in declaration order and map keys sorted.
	opsJSON, _ := json.Marshal(step.Ops)
	write("name", step.Name, string(opsJSON))

	varNames := map[string]bool{}
	for _, name := range interpolation.ReferencedVars(string(opsJSON)) {
		varNames[name] = true
	}
	collectConditionVars(step.Ops, varNames)
	sortedNames := make([]string, 0, len(varNames))
	for name := range varNames {
		sortedNames = append(sortedNames, name)
	}
	sort.Strings(sortedNames)
	for _, name := range sortedNames {
		if v, ok := vars[name]; ok {
			write("var", name, v)
		}
	}

	depKeys := make([]string, 0, len(deps))
	for name, key := range deps {
		depKeys = append(depKeys, name+"="+key)
	}
	sort.Strings(depKeys)
	for _, dk := range depKeys {
		write("dep", dk)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func collectConditionVars(ops []domain.Operation, out map[string]bool) {
	for _, op := range ops {
		if op.Packages != nil {
			for _, c := range op.Packages.Conditional {
				if c.When.Var != "" {
					out[c.When.Var] = true
				}
			}
		}
		if op.SourceInstall != nil {
			collectConditionVars(op.SourceInstall.Before, out)
			collectConditionVars(op.SourceInstall.After, out)
		}
	}
}

func evalCondition(c domain.VersionCondition, value string) bool {
	switch {
	case c.Gte != "":
		return version.Compare(value, c.Gte) >= 0
	case c.Lte != "":
		return version.Compare(value, c.Lte) <= 0
	case c.Gt != "":
		return version.Compare(value, c.Gt) > 0
	case c.Lt != "":
		return version.Compare(value, c.Lt) < 0
	case c.Eq != "":
		return version.Compare(value, c.Eq) == 0
	}
	return false
}

func allPathsExist(paths []string) bool {
	for _, p := range paths {
		if !pathExists(p) {
			return false
		}
	}
	return true
}

func pathExists(path string) bool { _, err := os.Stat(path); return err == nil }
func dirNonEmpty(path string) bool {
	entries, err := os.ReadDir(path)
	return err == nil && len(entries) > 0
}
