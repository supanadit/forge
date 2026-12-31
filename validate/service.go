// Package validate checks a manifest is well-formed without executing steps.
package validate

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/pkg/checksum"
	"github.com/supanadit/forge/pkg/topo"
)

// ManifestReader loads a resolved manifest from a path.
//
//go:generate mockery --name ManifestReader
type ManifestReader interface {
	Load(ctx context.Context, path string) (domain.Manifest, error)
}

// Service validates manifests without executing them.
type Service struct {
	reader ManifestReader
}

// NewService creates a validate service.
func NewService(r ManifestReader) *Service {
	return &Service{reader: r}
}

// Validate loads the manifest at path and checks it for structural problems.
func (s *Service) Validate(ctx context.Context, path string) (domain.ValidationResult, error) {
	return s.validate(ctx, path, false)
}

// ValidateNoRaw validates the manifest and rejects any raw shell operation.
func (s *Service) ValidateNoRaw(ctx context.Context, path string) (domain.ValidationResult, error) {
	return s.validate(ctx, path, true)
}

func (s *Service) validate(ctx context.Context, path string, noRaw bool) (domain.ValidationResult, error) {
	m, err := s.reader.Load(ctx, path)
	if err != nil {
		return domain.ValidationResult{}, err
	}

	res := domain.ValidationResult{
		StepCount:    len(m.Steps),
		IncludeCount: len(m.Includes),
	}

	for _, st := range m.Steps {
		if st.Name == "" {
			res.Errors = append(res.Errors, "step has an empty name")
		}
		if len(st.Ops) == 0 {
			res.Errors = append(res.Errors, fmt.Sprintf("step %q has no operations", st.Name))
			continue
		}
		validateOps(st.Name, st.Ops, noRaw, &res)
	}

	if err := checkGraph(m.Steps); err != nil {
		res.Errors = append(res.Errors, err.Error())
	}
	return res, nil
}

func validateOps(stepName string, ops []domain.Operation, noRaw bool, res *domain.ValidationResult) {
	for _, op := range ops {
		if noRaw && op.Raw != "" {
			res.Errors = append(res.Errors, fmt.Sprintf("step %q: raw shell op is disallowed (--no-raw)", stepName))
		}
		if op.Pkg != nil {
			validatePkg(stepName, op.Pkg, res)
		}
		if op.Packages != nil {
			validatePackages(stepName, op.Packages, res)
		}
		if src := op.SourceInstall; src != nil {
			if src.Checksum != "" && !strings.Contains(src.Checksum, "${") {
				if err := checksum.ValidateFormat(src.Checksum, src.ChecksumType); err != nil {
					res.Errors = append(res.Errors, fmt.Sprintf("step %q: %s", stepName, err.Error()))
				}
			}
			validateOps(stepName, src.Before, noRaw, res)
			validateOps(stepName, src.After, noRaw, res)
		}
	}
}

func validatePkg(stepName string, p *domain.PkgOp, res *domain.ValidationResult) {
	if len(p.Build) == 0 && len(p.Runtime) == 0 && len(p.Remove) == 0 {
		res.Errors = append(res.Errors, fmt.Sprintf("step %q: pkg op requires build, runtime, or remove packages", stepName))
		return
	}
	build := toSet(p.Build)
	for _, spec := range p.Runtime {
		if build[spec] {
			res.Errors = append(res.Errors, fmt.Sprintf("step %q: pkg %q appears in both build and runtime", stepName, spec))
		}
	}
}

func validatePackages(stepName string, p *domain.PackagesOp, res *domain.ValidationResult) {
	if len(p.Build) == 0 && len(p.Runtime) == 0 && len(p.Remove) == 0 && len(p.Conditional) == 0 {
		res.Errors = append(res.Errors, fmt.Sprintf("step %q: packages op requires build, runtime, remove, or conditional packages", stepName))
		return
	}
	build := toSet(p.Build)
	runtime := toSet(p.Runtime)
	remove := toSet(p.Remove)
	for pkg := range build {
		if runtime[pkg] {
			res.Errors = append(res.Errors, fmt.Sprintf("step %q: package %q appears in both build and runtime", stepName, pkg))
		}
		if remove[pkg] {
			res.Errors = append(res.Errors, fmt.Sprintf("step %q: package %q appears in both build and remove", stepName, pkg))
		}
	}
	for pkg := range runtime {
		if remove[pkg] {
			res.Errors = append(res.Errors, fmt.Sprintf("step %q: package %q appears in both runtime and remove", stepName, pkg))
		}
	}
	for _, c := range p.Conditional {
		if c.Category != "build" && c.Category != "runtime" {
			res.Errors = append(res.Errors, fmt.Sprintf("step %q: package conditional category must be \"build\" or \"runtime\", got %q", stepName, c.Category))
			continue
		}
		allowed := build
		if c.Category == "runtime" {
			allowed = runtime
		}
		for _, pkg := range c.Packages {
			if !allowed[pkg] {
				res.Errors = append(res.Errors, fmt.Sprintf("step %q: conditional package %q is not listed in %s", stepName, pkg, c.Category))
			}
		}
	}
}

func toSet(items []string) map[string]bool {
	s := make(map[string]bool, len(items))
	for _, it := range items {
		s[it] = true
	}
	return s
}

func checkGraph(steps []domain.Step) error {
	nodes := make([]topo.Node, len(steps))
	for i, st := range steps {
		nodes[i] = topo.Node{Name: st.Name, Deps: st.DependsOn}
	}
	_, err := topo.Sort(nodes)
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, topo.ErrDuplicateNode):
		return fmt.Errorf("%w: %v", domain.ErrDuplicateStep, err)
	case errors.Is(err, topo.ErrUnknownDep):
		return fmt.Errorf("%w: %v", domain.ErrUnknownDependency, err)
	case errors.Is(err, topo.ErrCycle):
		return fmt.Errorf("%w: %v", domain.ErrCircularDependency, err)
	default:
		return err
	}
}
