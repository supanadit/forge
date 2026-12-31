// Package packages installs OS packages via the detected package manager,
// evaluates structured version conditions, and performs end-of-build cleanup.
package packages

import (
	"context"
	"fmt"
	"sync"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/pkg/packaging"
	"github.com/supanadit/forge/pkg/version"
)

type pkgRecord struct {
	build   []string
	runtime []string
	remove  []string
	group   string
}

// OCIInstaller pulls and removes FROM scratch forge OCI package images.
//
//go:generate mockery --name OCIInstaller
type OCIInstaller interface {
	Install(ctx context.Context, req domain.OCIInstallRequest) ([]string, error)
	Remove(ctx context.Context, names []string, root string, verbose bool) error
}

// Service manages package installation and deferred end-of-build cleanup.
type Service struct {
	mu         sync.Mutex
	mgr        packaging.Manager
	mgrErr     error
	mgrDone    bool
	records    []pkgRecord
	oci        OCIInstaller
	ociRoot    string
	ociBuild   []string
	ociRuntime []string
	ociRemove  []string
}

// NewService creates a packages service.
func NewService() *Service {
	return &Service{}
}

// SetOCIInstaller attaches the OCI package provider for declarative `pkg` ops.
func (s *Service) SetOCIInstaller(i OCIInstaller) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.oci = i
}

// InstallOCI pulls OCI package images (build + runtime) and schedules build and
// remove lists for receipt-based cleanup at the end of the build.
func (s *Service) InstallOCI(ctx context.Context, op *domain.PkgOp, sctx domain.StepContext) error {
	if op == nil {
		return fmt.Errorf("pkg op has no config")
	}
	if len(op.Build) == 0 && len(op.Runtime) == 0 && len(op.Remove) == 0 {
		return nil
	}
	s.mu.Lock()
	oci := s.oci
	s.mu.Unlock()
	if oci == nil {
		return fmt.Errorf("OCI package installer is not configured")
	}
	reg := sctx.Registry
	if reg.Root == "" && sctx.DestDir != "" {
		reg.Root = sctx.DestDir
	}

	var installedBuild, installedRuntime []string
	if len(op.Build) > 0 {
		names, err := oci.Install(ctx, domain.OCIInstallRequest{Registry: reg, Specs: op.Build, Verbose: sctx.Verbose})
		if err != nil {
			return err
		}
		installedBuild = names
	}
	if len(op.Runtime) > 0 {
		names, err := oci.Install(ctx, domain.OCIInstallRequest{Registry: reg, Specs: op.Runtime, Verbose: sctx.Verbose})
		if err != nil {
			return err
		}
		installedRuntime = names
	}

	s.mu.Lock()
	if reg.Root != "" {
		s.ociRoot = reg.Root
	}
	s.ociBuild = append(s.ociBuild, installedBuild...)
	s.ociRuntime = append(s.ociRuntime, installedRuntime...)
	s.ociRemove = append(s.ociRemove, op.Remove...)
	s.mu.Unlock()
	return nil
}

// Install installs packages described by op using the context's vars and
// package manager override.
func (s *Service) Install(ctx context.Context, op *domain.PackagesOp, sctx domain.StepContext) error {
	if op == nil {
		return fmt.Errorf("packages op has no config")
	}
	build, runtime, err := installLists(op, sctx.Vars)
	if err != nil {
		return err
	}
	if len(build) == 0 && len(runtime) == 0 && len(op.Remove) == 0 {
		return nil
	}

	mgr, err := s.manager(sctx.PkgManager)
	if err != nil {
		return err
	}

	build = packaging.ResolveNames(mgr.ID(), build)
	runtime = packaging.ResolveNames(mgr.ID(), runtime)
	remove := packaging.ResolveNames(mgr.ID(), op.Remove)

	var group string
	if len(build) > 0 {
		group = packaging.VirtualGroup(build)
		if !allInstalled(mgr, build) {
			if err := mgr.InstallBuild(ctx, group, build, sctx.Verbose); err != nil {
				return err
			}
		}
	}
	if len(runtime) > 0 && !allInstalled(mgr, runtime) {
		if err := mgr.Install(ctx, runtime, sctx.Verbose); err != nil {
			return err
		}
	}
	s.record(pkgRecord{build: build, runtime: runtime, remove: remove, group: group})
	return nil
}

func allInstalled(mgr packaging.Manager, pkgs []string) bool {
	for _, p := range pkgs {
		if !mgr.Installed(p) {
			return false
		}
	}
	return len(pkgs) > 0
}

// Cleanup executes the end-of-build package cleanup lifecycle once across all
// recorded installs, preserving each recorded virtual group for apk.
func (s *Service) Cleanup(ctx context.Context, verbose bool) error {
	s.mu.Lock()
	records := make([]pkgRecord, len(s.records))
	copy(records, s.records)
	oci := s.oci
	ociRoot := s.ociRoot
	ociBuild := append([]string(nil), s.ociBuild...)
	ociRuntime := append([]string(nil), s.ociRuntime...)
	ociRemove := append([]string(nil), s.ociRemove...)
	s.mu.Unlock()

	if oci != nil && (len(ociBuild) > 0 || len(ociRemove) > 0) {
		keep := make(map[string]bool, len(ociRuntime))
		for _, r := range ociRuntime {
			keep[r] = true
		}
		seen := map[string]bool{}
		var toRemove []string
		for _, name := range append(ociBuild, ociRemove...) {
			if keep[name] || seen[name] {
				continue
			}
			seen[name] = true
			toRemove = append(toRemove, name)
		}
		if len(toRemove) > 0 {
			if err := oci.Remove(ctx, toRemove, ociRoot, verbose); err != nil {
				return err
			}
		}
	}

	if len(records) == 0 {
		return nil
	}

	mgr, err := s.manager("")
	if err != nil {
		return err
	}

	var req packaging.CleanupRequest
	req.Verbose = verbose
	seenBuild := map[string]bool{}
	seenRuntime := map[string]bool{}
	seenRemove := map[string]bool{}
	seenGroup := map[string]bool{}

	for _, r := range records {
		req.Build = appendUnique(req.Build, seenBuild, r.build)
		req.Runtime = appendUnique(req.Runtime, seenRuntime, r.runtime)
		req.Remove = appendUnique(req.Remove, seenRemove, r.remove)
		if r.group != "" && !seenGroup[r.group] {
			seenGroup[r.group] = true
			req.Groups = append(req.Groups, r.group)
		}
	}
	return mgr.Cleanup(ctx, req)
}

func (s *Service) manager(override string) (packaging.Manager, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.mgrDone {
		s.mgr, s.mgrErr = packaging.Detect(override)
		s.mgrDone = true
	}
	return s.mgr, s.mgrErr
}

func (s *Service) record(r pkgRecord) {
	if len(r.build) == 0 && len(r.runtime) == 0 && len(r.remove) == 0 {
		return
	}
	s.mu.Lock()
	s.records = append(s.records, r)
	s.mu.Unlock()
}

func appendUnique(dst []string, seen map[string]bool, items []string) []string {
	for _, p := range items {
		if !seen[p] {
			seen[p] = true
			dst = append(dst, p)
		}
	}
	return dst
}

func installLists(p *domain.PackagesOp, vars map[string]string) (build, runtime []string, err error) {
	build = append(build, p.Build...)
	runtime = append(runtime, p.Runtime...)
	for _, c := range p.Conditional {
		value, ok := vars[c.When.Var]
		if !ok {
			return nil, nil, fmt.Errorf("package conditional references unknown var %q", c.When.Var)
		}
		if !EvalCondition(c.When, value) {
			continue
		}
		if c.Category == "build" {
			build = append(build, c.Packages...)
		} else {
			runtime = append(runtime, c.Packages...)
		}
	}
	return build, runtime, nil
}

// EvalCondition reports whether cond holds for value.
func EvalCondition(c domain.VersionCondition, value string) bool {
	switch {
	case c.Gte != "":
		return CompareVersion(value, c.Gte) >= 0
	case c.Lte != "":
		return CompareVersion(value, c.Lte) <= 0
	case c.Gt != "":
		return CompareVersion(value, c.Gt) > 0
	case c.Lt != "":
		return CompareVersion(value, c.Lt) < 0
	case c.Eq != "":
		return CompareVersion(value, c.Eq) == 0
	default:
		return false
	}
}

// CompareVersion compares two version strings (-1, 0, or 1).
func CompareVersion(a, b string) int {
	return version.Compare(a, b)
}
