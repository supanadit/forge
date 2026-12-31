package disk

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/pkg/process"
)

// CompileRepository compiles source trees using autotools, cmake, meson, or make.
type CompileRepository struct{}

// NewCompileRepository creates a filesystem-backed compile repository.
func NewCompileRepository() *CompileRepository {
	return &CompileRepository{}
}

// Build compiles the source tree in req and returns the build directory and
// resolved build strategy.
func (r *CompileRepository) Build(ctx context.Context, req domain.CompileRequest) (domain.CompileResult, error) {
	strategy := req.Spec.Strategy
	if strategy == "" || strategy == domain.BuildStrategyDetect {
		strategy = detectStrategy(req.SourceDir)
	}
	req.Spec.Strategy = strategy

	var buildDir string
	var err error
	switch strategy {
	case domain.BuildStrategyConfigure:
		buildDir, err = r.buildConfigure(ctx, req)
	case domain.BuildStrategyAutogen:
		buildDir, err = r.buildAutogen(ctx, req)
	case domain.BuildStrategyCMake:
		buildDir, err = r.buildCMake(ctx, req)
	case domain.BuildStrategyMeson:
		buildDir, err = r.buildMeson(ctx, req)
	case domain.BuildStrategyMake:
		buildDir, err = r.buildMake(ctx, req)
	case domain.BuildStrategyNone:
		buildDir = req.SourceDir
	default:
		return domain.CompileResult{}, fmt.Errorf("unsupported build strategy %q", strategy)
	}
	if err != nil {
		return domain.CompileResult{}, err
	}
	return domain.CompileResult{BuildDir: buildDir, Strategy: strategy}, nil
}

// Install installs a previously built tree honoring the resolved strategy and env.
func (r *CompileRepository) Install(ctx context.Context, req domain.InstallRequest) error {
	if req.Spec.Strategy == domain.BuildStrategyNone || req.Spec.InstallTarget == "none" {
		return nil
	}
	env := append([]string(nil), req.Env...)
	if req.DestDir != "" {
		env = append(env, "DESTDIR="+req.DestDir, "FORGE_DESTDIR="+req.DestDir)
	}
	if req.Spec.Strategy == domain.BuildStrategyMeson {
		cmd := exec.Command("ninja", "-C", req.BuildDir, "install")
		if err := runCmd(ctx, cmd, process.Spec{Dir: req.BuildDir, Env: mergeEnv(env), Verbose: req.Verbose}); err != nil {
			return fmt.Errorf("ninja install: %w", err)
		}
		return nil
	}
	target := "install"
	if req.Spec.InstallTarget != "" {
		target = req.Spec.InstallTarget
	}
	args := []string{target}
	if req.DestDir != "" {
		args = append(args, "DESTDIR="+req.DestDir)
	}
	if req.Spec.Jobs > 0 {
		args = append(args, fmt.Sprintf("-j%d", req.Spec.Jobs))
	}
	args = append(args, req.Spec.MakeFlags...)
	if req.Spec.Strategy == domain.BuildStrategyMake {
		args = append(args, req.Spec.Flags...)
	}
	cmd := exec.Command("make", args...)
	if err := runCmd(ctx, cmd, process.Spec{Dir: req.BuildDir, Env: mergeEnv(env), Verbose: req.Verbose}); err != nil {
		return fmt.Errorf("make %s: %w", target, err)
	}
	return nil
}

func (r *CompileRepository) buildConfigure(ctx context.Context, req domain.CompileRequest) (string, error) {
	scriptName := req.Spec.ConfigureScript
	if scriptName == "" {
		scriptName = "configure"
	}
	configure := filepath.Join(req.SourceDir, filepath.Clean(scriptName))
	if _, err := os.Stat(configure); err != nil {
		return "", fmt.Errorf("%s not found in %s", scriptName, req.SourceDir)
	}
	if err := os.Chmod(configure, 0o755); err != nil {
		return "", err
	}
	args := []string{}
	if req.Spec.Prefix != "" {
		args = append(args, "--prefix="+req.Spec.Prefix)
	}
	args = append(args, req.Spec.Flags...)
	spec := process.Spec{Dir: req.SourceDir, Env: mergeEnv(req.Env), Verbose: req.Spec.Verbose}
	if err := runCmd(ctx, exec.CommandContext(ctx, configure, args...), spec); err != nil {
		return "", fmt.Errorf("%s: %w", scriptName, err)
	}
	if err := r.runMake(ctx, req.Spec, req.SourceDir, req.Env); err != nil {
		return "", err
	}
	return req.SourceDir, nil
}

func (r *CompileRepository) buildAutogen(ctx context.Context, req domain.CompileRequest) (string, error) {
	spec := process.Spec{Dir: req.SourceDir, Env: mergeEnv(req.Env), Verbose: req.Spec.Verbose}
	if err := runCmd(ctx, exec.Command("autoreconf", "-fi"), spec); err != nil {
		return "", fmt.Errorf("autoreconf: %w", err)
	}
	return r.buildConfigure(ctx, req)
}

func (r *CompileRepository) buildCMake(ctx context.Context, req domain.CompileRequest) (string, error) {
	buildDir := filepath.Join(req.SourceDir, "build")
	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		return "", err
	}
	args := []string{req.SourceDir}
	if req.Spec.Prefix != "" {
		args = append(args, "-DCMAKE_INSTALL_PREFIX="+req.Spec.Prefix)
	}
	args = append(args, "-DCMAKE_BUILD_TYPE=Release")
	args = append(args, req.Spec.Flags...)
	spec := process.Spec{Dir: buildDir, Env: mergeEnv(req.Env), Verbose: req.Spec.Verbose}
	if err := runCmd(ctx, exec.Command("cmake", args...), spec); err != nil {
		return "", fmt.Errorf("cmake: %w", err)
	}
	if err := r.runMake(ctx, req.Spec, buildDir, req.Env); err != nil {
		return "", err
	}
	return buildDir, nil
}

func (r *CompileRepository) buildMeson(ctx context.Context, req domain.CompileRequest) (string, error) {
	buildDir := filepath.Join(req.SourceDir, "build")
	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		return "", err
	}
	args := []string{"setup", buildDir, req.SourceDir}
	if _, err := os.Stat(filepath.Join(buildDir, "meson-private")); err == nil {
		args = append(args, "--reconfigure")
	}
	if req.Spec.Prefix != "" {
		args = append(args, "--prefix="+req.Spec.Prefix)
	}
	args = append(args, req.Spec.Flags...)
	env := mergeEnv(req.Env)
	if err := runCmd(ctx, exec.Command("meson", args...), process.Spec{Dir: req.SourceDir, Env: env, Verbose: req.Spec.Verbose}); err != nil {
		return "", fmt.Errorf("meson setup: %w", err)
	}
	if err := runCmd(ctx, exec.Command("ninja", "-C", buildDir), process.Spec{Dir: buildDir, Env: env, Verbose: req.Spec.Verbose}); err != nil {
		return "", fmt.Errorf("ninja: %w", err)
	}
	return buildDir, nil
}

func (r *CompileRepository) buildMake(ctx context.Context, req domain.CompileRequest) (string, error) {
	if err := r.runMake(ctx, req.Spec, req.SourceDir, req.Env); err != nil {
		return "", err
	}
	return req.SourceDir, nil
}

func (r *CompileRepository) runMake(ctx context.Context, spec domain.BuildSpec, dir string, env []string) error {
	jobs := spec.Jobs
	if jobs <= 0 {
		jobs = runtime.NumCPU()
	}
	args := []string{fmt.Sprintf("-j%d", jobs)}
	args = append(args, spec.MakeFlags...)
	if spec.BuildTarget != "" {
		args = append(args, spec.BuildTarget)
	}
	if spec.Strategy == domain.BuildStrategyMake {
		args = append(args, spec.Flags...)
	}
	if err := runCmd(ctx, exec.CommandContext(ctx, "make", args...), process.Spec{Dir: dir, Env: mergeEnv(env), Verbose: spec.Verbose}); err != nil {
		return fmt.Errorf("make: %w", err)
	}
	return nil
}

func runCmd(ctx context.Context, cmd *exec.Cmd, spec process.Spec) error {
	out, err := process.Run(ctx, cmd, spec)
	if err != nil {
		return fmt.Errorf("%v: %w\n%s", cmd.Args, err, out)
	}
	return nil
}

func mergeEnv(extra []string) []string {
	if len(extra) == 0 {
		return nil
	}
	return append(os.Environ(), extra...)
}

func detectStrategy(src string) domain.BuildStrategy {
	for _, pair := range []struct {
		file     string
		strategy domain.BuildStrategy
	}{
		{"CMakeLists.txt", domain.BuildStrategyCMake},
		{"meson.build", domain.BuildStrategyMeson},
		{"configure", domain.BuildStrategyConfigure},
		{"Makefile", domain.BuildStrategyMake},
	} {
		if _, err := os.Stat(filepath.Join(src, pair.file)); err == nil {
			return pair.strategy
		}
	}
	return domain.BuildStrategyMake
}
