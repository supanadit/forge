// Package operation executes ordered lists of build operations with uniform
// variable and prior-step interpolation.
package operation

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/pkg/interpolation"
)

// Runtime executes OS-level operations (shell, user, fs, exec, seed, generate, verify).
//
//go:generate mockery --name Runtime
type Runtime interface {
	RunRaw(ctx context.Context, req domain.ExecRequest) error
	RunExec(ctx context.Context, req domain.ExecRequest) error
	RunSeedPkg(ctx context.Context, sp *domain.SeedPkgOp, verbose bool) error
	RunUser(ctx context.Context, user *domain.UserOp, verbose bool) error
	RunFS(ctx context.Context, req domain.ExecRequest) error
	RunGenerate(ctx context.Context, req domain.ExecRequest) error
	Verify(checks []domain.VerifyCheck) error
	CopyFile(src, dst string, mode os.FileMode) error
}

// PackageInstaller installs packages via the detected OS package manager.
//
//go:generate mockery --name PackageInstaller
type PackageInstaller interface {
	Install(ctx context.Context, op *domain.PackagesOp, sctx domain.StepContext) error
	InstallOCI(ctx context.Context, op *domain.PkgOp, sctx domain.StepContext) error
}

// SourceFetcher acquires source trees or archives.
type SourceFetcher interface {
	FetchArchive(ctx context.Context, spec domain.ArchiveFetch) (string, error)
	FetchGit(ctx context.Context, spec domain.GitFetch, verbose bool) (string, error)
}

// SourceCompiler compiles and installs source trees.
type SourceCompiler interface {
	Build(ctx context.Context, req domain.CompileRequest) (domain.CompileResult, error)
	Install(ctx context.Context, req domain.InstallRequest) error
}

// RunResult returns the source dir and prefix of the first source_install run.
type RunResult struct {
	SourceDir string
	Prefix    string
}

// RunRequest configures a call to Service.Run.
type RunRequest struct {
	Ops     []domain.Operation
	Dir     string
	Env     []string
	Context domain.StepContext
}

// Service orchestrates execution of declarative operations.
type Service struct {
	runtime  Runtime
	packages PackageInstaller
	fetcher  SourceFetcher
	compiler SourceCompiler
}

// NewService creates an operation service.
func NewService(rt Runtime, pk PackageInstaller, ft SourceFetcher, cp SourceCompiler) *Service {
	return &Service{
		runtime:  rt,
		packages: pk,
		fetcher:  ft,
		compiler: cp,
	}
}

// RunStep executes a step's top-level operations and returns the source dir
// and prefix of the first source_install run.
func (s *Service) RunStep(ctx context.Context, ops []domain.Operation, sctx domain.StepContext) (string, string, error) {
	res, err := s.Run(ctx, RunRequest{Ops: ops, Context: sctx})
	return res.SourceDir, res.Prefix, err
}

// Run executes ops sequentially with uniform placeholder interpolation.
func (s *Service) Run(ctx context.Context, req RunRequest) (RunResult, error) {
	lookup := makeLookup(req.Context)
	env := req.Env
	if req.Context.DestDir != "" {
		env = append(append([]string(nil), env...), "DESTDIR="+req.Context.DestDir, "FORGE_DESTDIR="+req.Context.DestDir)
	}
	var out RunResult

	for _, op := range req.Ops {
		switch {
		case op.Raw != "":
			rawOp := domain.Operation{Raw: interpolation.Replace(op.Raw, lookup)}
			if err := s.runtime.RunRaw(ctx, domain.ExecRequest{Op: rawOp, Dir: req.Dir, Env: env, Verbose: req.Context.Verbose}); err != nil {
				return out, err
			}
		case op.Exec != nil:
			execOp := domain.Operation{Exec: interpolateExec(op.Exec, lookup)}
			if err := s.runtime.RunExec(ctx, domain.ExecRequest{Op: execOp, Dir: req.Dir, Env: env, Verbose: req.Context.Verbose}); err != nil {
				return out, err
			}
		case op.SeedPkg != nil:
			if err := s.runtime.RunSeedPkg(ctx, interpolateSeedPkg(op.SeedPkg, lookup), req.Context.Verbose); err != nil {
				return out, err
			}
		case op.User != nil:
			u := interpolateUser(op.User, lookup)
			if err := s.runtime.RunUser(ctx, u, req.Context.Verbose); err != nil {
				return out, err
			}
		case hasFSOps(op):
			fsOp := interpolateFS(op, lookup)
			if err := s.runtime.RunFS(ctx, domain.ExecRequest{Op: fsOp, Dir: req.Dir, Env: env, Verbose: req.Context.Verbose}); err != nil {
				return out, err
			}
		case op.Pkg != nil:
			if err := s.packages.InstallOCI(ctx, interpolatePkg(op.Pkg, lookup), req.Context); err != nil {
				return out, err
			}
		case op.Packages != nil:
			if err := s.packages.Install(ctx, op.Packages, req.Context); err != nil {
				return out, err
			}
		case op.SourceInstall != nil:
			res, err := s.runSourceInstall(ctx, op.SourceInstall, req.Context, lookup)
			if err != nil {
				return out, err
			}
			if out.SourceDir == "" {
				out = res
			}
		case op.BinaryInstall != nil:
			if err := s.runBinaryInstall(ctx, op.BinaryInstall, req.Context, lookup); err != nil {
				return out, err
			}
		case len(op.Verify) > 0:
			checks := stageVerifyChecks(interpolateVerify(op.Verify, lookup), req.Context.DestDir)
			if err := s.runtime.Verify(checks); err != nil {
				return out, err
			}
		case op.Generate != nil:
			genOp := domain.Operation{Generate: interpolateGenerate(op.Generate, lookup)}
			if err := s.runtime.RunGenerate(ctx, domain.ExecRequest{Op: genOp, Dir: req.Dir, Env: env, Verbose: req.Context.Verbose}); err != nil {
				return out, err
			}
		}
	}
	return out, nil
}

func (s *Service) runSourceInstall(ctx context.Context, src *domain.SourceInstall, sctx domain.StepContext, lookup interpolation.Lookup) (RunResult, error) {
	prefix := interpolation.Replace(src.Prefix, lookup)
	verifyChecks := stageVerifyChecks(interpolateVerify(src.Verify, lookup), sctx.DestDir)
	// Idempotency: when explicit verify assertions are already satisfied on
	// disk (and not staging into a fresh DESTDIR), skip re-fetching/compiling.
	if sctx.DestDir == "" && len(verifyChecks) > 0 && s.runtime.Verify(verifyChecks) == nil {
		return RunResult{Prefix: prefix}, nil
	}

	url := interpolation.Replace(src.URL, lookup)
	var sourceDir string
	var err error
	switch src.Type {
	case "archive":
		sourceDir, err = s.fetcher.FetchArchive(ctx, domain.ArchiveFetch{
			URL:          url,
			Checksum:     interpolation.Replace(src.Checksum, lookup),
			ChecksumType: src.ChecksumType,
		})
	case "git":
		sourceDir, err = s.fetcher.FetchGit(ctx, domain.GitFetch{
			URL: url,
			Ref: interpolation.Replace(src.Ref, lookup),
		}, sctx.Verbose)
	default:
		return RunResult{}, fmt.Errorf("install step: %w: %q", domain.ErrUnknownStepKind, src.Type)
	}
	if err != nil {
		return RunResult{}, err
	}

	res := RunResult{SourceDir: sourceDir, Prefix: prefix}
	env := buildStepEnv(src.Env, sctx.Vars, lookup)
	if sctx.DestDir != "" {
		env = append(env, "DESTDIR="+sctx.DestDir, "FORGE_DESTDIR="+sctx.DestDir)
	}

	if len(src.Before) > 0 {
		if _, err := s.Run(ctx, RunRequest{Ops: src.Before, Dir: sourceDir, Env: env, Context: sctx}); err != nil {
			return res, err
		}
	}

	buildSpec := domain.BuildSpec{
		Strategy:        domain.BuildStrategy(src.Strategy),
		ConfigureScript: interpolation.Replace(src.ConfigureScript, lookup),
		BuildTarget:     interpolation.Replace(src.BuildTarget, lookup),
		Prefix:          prefix,
		Flags:           interpolation.ReplaceAll(src.Flags, lookup),
		Jobs:            src.Jobs,
		InstallTarget:   interpolation.Replace(src.InstallTarget, lookup),
		Verbose:         sctx.Verbose,
	}
	compRes, err := s.compiler.Build(ctx, domain.CompileRequest{
		Spec:      buildSpec,
		SourceDir: sourceDir,
		Env:       env,
	})
	if err != nil {
		return res, err
	}
	buildSpec.Strategy = compRes.Strategy

	if err := s.compiler.Install(ctx, domain.InstallRequest{
		BuildDir: compRes.BuildDir,
		DestDir:  sctx.DestDir,
		Spec:     buildSpec,
		Env:      env,
		Verbose:  sctx.Verbose,
	}); err != nil {
		return res, err
	}

	if len(src.After) > 0 {
		if _, err := s.Run(ctx, RunRequest{Ops: src.After, Dir: sourceDir, Env: env, Context: sctx}); err != nil {
			return res, err
		}
	}

	if len(verifyChecks) > 0 {
		if err := s.runtime.Verify(verifyChecks); err != nil {
			return res, err
		}
	}
	return res, nil
}

func (s *Service) runBinaryInstall(ctx context.Context, bin *domain.BinaryInstall, sctx domain.StepContext, lookup interpolation.Lookup) error {
	if bin.URL == "" {
		return fmt.Errorf("binary install has no url")
	}
	// Idempotency: if all copy targets already exist on disk, skip download.
	if sctx.DestDir == "" && len(bin.Copy) > 0 {
		checks := make([]domain.VerifyCheck, len(bin.Copy))
		for i, c := range bin.Copy {
			checks[i] = domain.VerifyCheck{File: interpolation.Replace(c.To, lookup)}
		}
		if s.runtime.Verify(checks) == nil {
			return nil
		}
	}
	extractDir, err := s.fetcher.FetchArchive(ctx, domain.ArchiveFetch{
		URL: interpolation.Replace(bin.URL, lookup),
	})
	if err != nil {
		return err
	}
	for _, c := range bin.Copy {
		from := interpolation.Replace(c.From, lookup)
		dst := interpolation.Replace(c.To, lookup)
		if sctx.DestDir != "" && filepath.IsAbs(dst) {
			dst = filepath.Join(sctx.DestDir, dst)
		}
		var mode os.FileMode
		if c.Mode != "" {
			parsed, err := strconv.ParseUint(c.Mode, 8, 32)
			if err != nil {
				return fmt.Errorf("parse mode %q: %w", c.Mode, err)
			}
			mode = os.FileMode(parsed)
		}
		if err := s.runtime.CopyFile(filepath.Join(extractDir, from), dst, mode); err != nil {
			return fmt.Errorf("copy %s -> %s: %w", from, dst, err)
		}
	}
	return nil
}

func makeLookup(sctx domain.StepContext) interpolation.Lookup {
	return func(name string) (string, bool) {
		if v, ok := sctx.Vars[name]; ok {
			return v, true
		}
		if sctx.DestDir != "" && (name == "DESTDIR" || name == "FORGE_DESTDIR") {
			return sctx.DestDir, true
		}
		return stepField(name, sctx)
	}
}

func stageVerifyChecks(checks []domain.VerifyCheck, destDir string) []domain.VerifyCheck {
	if destDir == "" {
		return checks
	}
	out := make([]domain.VerifyCheck, len(checks))
	cleanDest := filepath.Clean(destDir)
	for i, c := range checks {
		f := c.File
		if filepath.IsAbs(f) && f != cleanDest && !strings.HasPrefix(f, cleanDest+string(filepath.Separator)) {
			f = filepath.Join(cleanDest, f)
		}
		out[i] = domain.VerifyCheck{File: f}
	}
	return out
}

func stepField(name string, sctx domain.StepContext) (string, bool) {
	const prefix = "step:"
	if !strings.HasPrefix(name, prefix) {
		return "", false
	}
	stepName, field, ok := strings.Cut(strings.TrimPrefix(name, prefix), ".")
	if !ok {
		return "", false
	}
	prev, ok := sctx.Previous[stepName]
	if !ok {
		return "", false
	}
	switch field {
	case "source":
		return prev.SourceDir, prev.SourceDir != ""
	case "prefix":
		return prev.Prefix, prev.Prefix != ""
	default:
		return "", false
	}
}

func buildStepEnv(stepEnv, vars map[string]string, lookup interpolation.Lookup) []string {
	merged := interpolation.MergeVars(interpolation.EnvToVars(os.Environ()), vars)
	for k, v := range stepEnv {
		merged[k] = interpolation.Replace(v, lookup)
	}
	return interpolation.VarsToEnv(merged)
}

func hasFSOps(op domain.Operation) bool {
	return len(op.Mkdir) > 0 || len(op.Chown) > 0 || len(op.Chmod) > 0 ||
		len(op.Copy) > 0 || len(op.Move) > 0 || len(op.Symlink) > 0 ||
		len(op.Write) > 0 || len(op.Remove) > 0 || op.Prune != nil ||
		len(op.Touch) > 0
}

func interpolateExec(e *domain.ExecOp, l interpolation.Lookup) *domain.ExecOp {
	out := &domain.ExecOp{
		Cmd:  interpolation.Replace(e.Cmd, l),
		Args: interpolation.ReplaceAll(e.Args, l),
		Dir:  interpolation.Replace(e.Dir, l),
	}
	if len(e.Env) > 0 {
		out.Env = make(map[string]string, len(e.Env))
		for k, v := range e.Env {
			out.Env[k] = interpolation.Replace(v, l)
		}
	}
	return out
}

func interpolatePkg(p *domain.PkgOp, l interpolation.Lookup) *domain.PkgOp {
	return &domain.PkgOp{
		Build:   interpolation.ReplaceAll(p.Build, l),
		Runtime: interpolation.ReplaceAll(p.Runtime, l),
		Remove:  interpolation.ReplaceAll(p.Remove, l),
	}
}

func interpolateSeedPkg(sp *domain.SeedPkgOp, l interpolation.Lookup) *domain.SeedPkgOp {
	return &domain.SeedPkgOp{
		Dest:      interpolation.Replace(sp.Dest, l),
		ABI:       interpolation.Replace(sp.ABI, l),
		Origin:    interpolation.Replace(sp.Origin, l),
		Runtime:   interpolation.ReplaceAll(sp.Runtime, l),
		Receipts:  interpolation.ReplaceAll(sp.Receipts, l),
		KeepGconv: interpolation.ReplaceAll(sp.KeepGconv, l),
	}
}

func interpolateUser(u *domain.UserOp, lookup interpolation.Lookup) *domain.UserOp {
	return &domain.UserOp{
		Name:       interpolation.Replace(u.Name, lookup),
		CreateHome: u.CreateHome,
		System:     u.System,
		Shell:      interpolation.Replace(u.Shell, lookup),
	}
}

func interpolateFS(op domain.Operation, l interpolation.Lookup) domain.Operation {
	r := func(s string) string { return interpolation.Replace(s, l) }
	out := domain.Operation{}
	for _, m := range op.Mkdir {
		out.Mkdir = append(out.Mkdir, domain.MkdirOp{Path: r(m.Path), Mode: r(m.Mode), Owner: r(m.Owner)})
	}
	for _, c := range op.Chown {
		out.Chown = append(out.Chown, domain.ChownOp{Path: r(c.Path), Owner: r(c.Owner), Group: r(c.Group), Recursive: c.Recursive})
	}
	for _, c := range op.Chmod {
		out.Chmod = append(out.Chmod, domain.ChmodOp{Path: r(c.Path), Mode: r(c.Mode)})
	}
	for _, c := range op.Copy {
		out.Copy = append(out.Copy, domain.CopyOp{From: r(c.From), To: r(c.To), Mode: r(c.Mode), Recursive: c.Recursive, PreserveLinks: c.PreserveLinks})
	}
	for _, mv := range op.Move {
		out.Move = append(out.Move, domain.MoveOp{From: r(mv.From), To: r(mv.To)})
	}
	for _, sl := range op.Symlink {
		out.Symlink = append(out.Symlink, domain.SymlinkOp{Target: r(sl.Target), Link: r(sl.Link), Force: sl.Force})
	}
	for _, w := range op.Write {
		out.Write = append(out.Write, domain.WriteOp{Path: r(w.Path), Content: r(w.Content), Mode: r(w.Mode), Owner: r(w.Owner), Append: w.Append})
	}
	if len(op.Remove) > 0 {
		out.Remove = interpolation.ReplaceAll(op.Remove, l)
	}
	if op.Prune != nil {
		out.Prune = &domain.PruneOp{
			Root:  r(op.Prune.Root),
			Dirs:  interpolation.ReplaceAll(op.Prune.Dirs, l),
			Names: interpolation.ReplaceAll(op.Prune.Names, l),
			Keep:  interpolation.ReplaceAll(op.Prune.Keep, l),
		}
	}
	if len(op.Touch) > 0 {
		out.Touch = interpolation.ReplaceAll(op.Touch, l)
	}
	return out
}

func interpolateVerify(checks []domain.VerifyCheck, l interpolation.Lookup) []domain.VerifyCheck {
	out := make([]domain.VerifyCheck, len(checks))
	for i, c := range checks {
		out[i] = domain.VerifyCheck{File: interpolation.Replace(c.File, l)}
	}
	return out
}

func interpolateGenerate(g *domain.GenerateOp, l interpolation.Lookup) *domain.GenerateOp {
	return &domain.GenerateOp{
		Tool: interpolation.Replace(g.Tool, l), Input: interpolation.Replace(g.Input, l),
		Out: interpolation.Replace(g.Out, l), Flags: interpolation.ReplaceAll(g.Flags, l),
	}
}
