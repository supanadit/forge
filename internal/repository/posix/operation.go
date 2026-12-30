// Package posix implements OS-level build operations using POSIX commands.
package posix

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/pkg/process"
)

// OperationRunner executes POSIX shell, user, filesystem, generate, and verify ops.
type OperationRunner struct{}

// NewOperationRunner creates a POSIX operation runner.
func NewOperationRunner() *OperationRunner {
	return &OperationRunner{}
}

// RunRaw runs a shell command via `sh -c`.
func (r *OperationRunner) RunRaw(ctx context.Context, req domain.ExecRequest) error {
	if req.Verbose {
		fmt.Println("  $", req.Op.Raw)
	}
	cmd := exec.Command("sh", "-c", req.Op.Raw)
	out, err := process.Run(ctx, cmd, process.Spec{Dir: req.Dir, Env: req.Env, Verbose: req.Verbose})
	if err != nil {
		return fmt.Errorf("sh %q: %w\n%s", req.Op.Raw, err, out)
	}
	return nil
}

// RunUser creates a system user idempotently via useradd.
func (r *OperationRunner) RunUser(ctx context.Context, u *domain.UserOp, verbose bool) error {
	if u == nil || u.Name == "" {
		return fmt.Errorf("user step has no user")
	}
	if _, err := process.Quiet(ctx, exec.Command("id", "-u", u.Name)); err == nil {
		return nil
	}
	args := []string{}
	if u.System {
		args = append(args, "-r")
	}
	if u.CreateHome {
		args = append(args, "-m")
	}
	if u.Shell != "" {
		args = append(args, "-s", u.Shell)
	}
	args = append(args, u.Name)
	out, err := process.Run(ctx, exec.Command("useradd", args...), process.Spec{Verbose: verbose})
	if err != nil {
		if strings.Contains(string(out), "already exists") {
			return nil
		}
		return fmt.Errorf("useradd %s: %w\n%s", u.Name, err, out)
	}
	return nil
}

// RunFS performs mkdir, chown, chmod, touch, and copy operations in order.
func (r *OperationRunner) RunFS(ctx context.Context, req domain.ExecRequest) error {
	spec := process.Spec{Dir: req.Dir, Env: req.Env, Verbose: req.Verbose}
	for _, m := range req.Op.Mkdir {
		args := []string{"-p"}
		if m.Mode != "" {
			args = append(args, "-m", m.Mode)
		}
		args = append(args, m.Path)
		if err := runCmd(ctx, exec.Command("mkdir", args...), spec); err != nil {
			return fmt.Errorf("mkdir %s: %w", m.Path, err)
		}
		if m.Owner != "" {
			if err := runCmd(ctx, exec.Command("chown", m.Owner, m.Path), spec); err != nil {
				return fmt.Errorf("chown %s: %w", m.Path, err)
			}
		}
	}
	for _, c := range req.Op.Chown {
		args := []string{}
		if c.Recursive {
			args = append(args, "-R")
		}
		owner := c.Owner
		if c.Group != "" {
			owner += ":" + c.Group
		}
		args = append(args, owner, c.Path)
		if err := runCmd(ctx, exec.Command("chown", args...), spec); err != nil {
			return fmt.Errorf("chown %s: %w", c.Path, err)
		}
	}
	for _, c := range req.Op.Chmod {
		if err := runCmd(ctx, exec.Command("chmod", c.Mode, c.Path), spec); err != nil {
			return fmt.Errorf("chmod %s: %w", c.Path, err)
		}
	}
	for _, p := range req.Op.Touch {
		if err := runCmd(ctx, exec.Command("touch", p), spec); err != nil {
			return fmt.Errorf("touch %s: %w", p, err)
		}
	}
	for _, c := range req.Op.Copy {
		if err := runCmd(ctx, exec.Command("cp", c.From, c.To), spec); err != nil {
			return fmt.Errorf("cp %s %s: %w", c.From, c.To, err)
		}
		if c.Mode != "" {
			if err := runCmd(ctx, exec.Command("chmod", c.Mode, c.To), spec); err != nil {
				return fmt.Errorf("chmod %s: %w", c.To, err)
			}
		}
	}
	return nil
}

// RunGenerate runs a code generator, creating its output directory first.
func (r *OperationRunner) RunGenerate(ctx context.Context, req domain.ExecRequest) error {
	g := req.Op.Generate
	if g == nil || g.Tool == "" {
		return fmt.Errorf("generate op has no tool")
	}
	if g.Out != "" {
		outDir := filepath.Join(req.Dir, g.Out)
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			return fmt.Errorf("generate mkdir %s: %w", outDir, err)
		}
	}
	args := append([]string{}, g.Flags...)
	if g.Out != "" && g.Tool == "protoc-c" {
		args = append(args, "--c_out="+g.Out)
	}
	if g.Input != "" {
		args = append(args, g.Input)
	}
	if err := runCmd(ctx, exec.Command(g.Tool, args...), process.Spec{Dir: req.Dir, Env: req.Env, Verbose: req.Verbose}); err != nil {
		return fmt.Errorf("generate %s: %w", g.Tool, err)
	}
	return nil
}

// Verify asserts every listed file exists.
func (r *OperationRunner) Verify(checks []domain.VerifyCheck) error {
	for _, c := range checks {
		if _, err := os.Stat(c.File); err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("verify: expected file not found: %s", c.File)
			}
			return fmt.Errorf("verify %s: %w", c.File, err)
		}
	}
	return nil
}

// CopyFile copies src to dst (creating parent dirs) and applies mode if non-zero.
func (r *OperationRunner) CopyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if mode != 0 {
		return os.Chmod(dst, mode)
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
