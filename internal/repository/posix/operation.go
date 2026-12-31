// Package posix implements OS-level build operations using pure Go where
// possible and direct argv execution (no shell) for external tools.
package posix

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/internal/repository"
	"github.com/supanadit/forge/pkg/process"
)

// OperationRunner executes build operations.
type OperationRunner struct{}

// NewOperationRunner creates a POSIX operation runner.
func NewOperationRunner() *OperationRunner {
	return &OperationRunner{}
}

// RunRaw runs a deprecated raw shell command via `sh -c`.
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

// RunExec executes a command directly with argv (never via a shell).
func (r *OperationRunner) RunExec(ctx context.Context, req domain.ExecRequest) error {
	e := req.Op.Exec
	if e == nil || e.Cmd == "" {
		return fmt.Errorf("exec op has no cmd")
	}
	dir := e.Dir
	if dir == "" {
		dir = req.Dir
	}
	if req.Verbose {
		fmt.Println("  >", e.Cmd, strings.Join(e.Args, " "))
	}
	cmd := exec.CommandContext(ctx, e.Cmd, e.Args...)
	env := append([]string(nil), req.Env...)
	if len(e.Env) > 0 {
		if len(env) == 0 {
			env = os.Environ()
		}
		for k, v := range e.Env {
			env = append(env, k+"="+v)
		}
	}
	out, err := process.Run(ctx, cmd, process.Spec{Dir: dir, Env: env, Verbose: req.Verbose})
	if err != nil {
		return fmt.Errorf("exec %s: %w\n%s", e.Cmd, err, out)
	}
	return nil
}

// RunSeedPkg copies runtime libraries from a seed distro package database and
// emits /var/lib/forge/installed/base-<pkg>.json receipts in batched queries.
func (r *OperationRunner) RunSeedPkg(ctx context.Context, sp *domain.SeedPkgOp, verbose bool) error {
	if sp == nil || sp.Dest == "" {
		return fmt.Errorf("seed_pkg op requires dest")
	}
	root := sp.Dest
	multiarchOut, err := exec.CommandContext(ctx, "dpkg-architecture", "-qDEB_HOST_MULTIARCH").Output()
	if err != nil {
		return fmt.Errorf("seed_pkg dpkg-architecture: %w", err)
	}
	multiarch := strings.TrimSpace(string(multiarchOut))
	archOut, err := exec.CommandContext(ctx, "dpkg", "--print-architecture").Output()
	if err != nil {
		return fmt.Errorf("seed_pkg dpkg --print-architecture: %w", err)
	}
	arch := strings.TrimSpace(string(archOut))

	// Preserve Debian usr-merge symlinks so ELF interpreters resolve cleanly.
	if err := os.MkdirAll(filepath.Join(root, "usr", "lib", multiarch), 0o755); err != nil {
		return err
	}
	if err := forceSymlink("usr/lib", filepath.Join(root, "lib")); err != nil {
		return err
	}
	if fi, err := os.Lstat("/lib64"); err == nil && (fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0) {
		if err := os.MkdirAll(filepath.Join(root, "usr", "lib64"), 0o755); err != nil {
			return err
		}
		if err := forceSymlink("usr/lib64", filepath.Join(root, "lib64")); err != nil {
			return err
		}
	}

	if len(sp.Runtime) > 0 {
		keepGconv := make(map[string]bool, len(sp.KeepGconv))
		for _, g := range sp.KeepGconv {
			keepGconv[g] = true
		}
		gconvPrefix := "/usr/lib/" + multiarch + "/gconv/"
		if err := copySeedRuntimeFiles(ctx, root, gconvPrefix, sp.Runtime, keepGconv, verbose); err != nil {
			return err
		}
	}

	if len(sp.Receipts) > 0 {
		versions, err := queryDpkgVersions(ctx, sp.Receipts)
		if err != nil {
			return err
		}
		origin := sp.Origin
		if origin == "" {
			origin = "debian:bookworm-seed"
		}
		receiptDir := filepath.Join(root, "var", "lib", "forge", "installed")
		if err := os.MkdirAll(receiptDir, 0o755); err != nil {
			return err
		}
		for _, pkg := range sp.Receipts {
			ver := versions[pkg]
			data, err := repository.EncodeReceipt(domain.PackageReceipt{
				Name:    pkg,
				Version: ver,
				Arch:    arch,
				ABI:     sp.ABI,
				Origin:  origin,
				PURL:    fmt.Sprintf("pkg:deb/debian/%s@%s", pkg, ver),
			})
			if err != nil {
				return err
			}
			if err := writeFileAtomic(filepath.Join(receiptDir, "base-"+pkg+".json"), data, 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

func copySeedRuntimeFiles(ctx context.Context, root, gconvPrefix string, pkgs []string, keepGconv map[string]bool, verbose bool) error {
	for _, pkg := range pkgs {
		if verbose {
			fmt.Println("  + seed_pkg", pkg)
		}
		out, err := exec.CommandContext(ctx, "dpkg", "-L", pkg).Output()
		if err != nil {
			return fmt.Errorf("seed_pkg dpkg -L %s: %w", pkg, err)
		}
		for _, f := range strings.Split(string(out), "\n") {
			f = strings.TrimSpace(f)
			if f == "" || strings.HasPrefix(f, "/usr/share/") || strings.HasPrefix(f, "/etc/") || strings.Contains(f, "/audit/") {
				continue
			}
			if strings.HasPrefix(f, gconvPrefix) {
				base := filepath.Base(f)
				if !strings.HasPrefix(base, "gconv-modules") && !keepGconv[base] {
					continue
				}
			}
			info, err := os.Lstat(f)
			if err != nil || info.IsDir() {
				continue
			}
			dest := f
			if strings.HasPrefix(dest, "/lib/") || strings.HasPrefix(dest, "/lib64/") {
				dest = "/usr" + dest
			}
			if err := copyEntry(f, filepath.Join(root, dest), info.Mode(), true); err != nil {
				return fmt.Errorf("seed_pkg copy %s: %w", f, err)
			}
		}
	}
	return nil
}

func queryDpkgVersions(ctx context.Context, pkgs []string) (map[string]string, error) {
	args := append([]string{"-W", "-f=${Package}\t${Version}\n"}, pkgs...)
	out, err := exec.CommandContext(ctx, "dpkg-query", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("seed_pkg dpkg-query: %w", err)
	}
	versions := make(map[string]string, len(pkgs))
	for _, line := range strings.Split(string(out), "\n") {
		name, ver, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if ok && name != "" {
			versions[name] = ver
		}
	}
	return versions, nil
}

// RunUser creates a system user idempotently via useradd.
func (r *OperationRunner) RunUser(ctx context.Context, u *domain.UserOp, verbose bool) error {
	if u == nil || u.Name == "" {
		return fmt.Errorf("user step has no user")
	}
	if _, err := user.Lookup(u.Name); err == nil {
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
	out, err := process.Run(ctx, exec.CommandContext(ctx, "useradd", args...), process.Spec{Verbose: verbose})
	if err != nil {
		if strings.Contains(string(out), "already exists") {
			return nil
		}
		return fmt.Errorf("useradd %s: %w\n%s", u.Name, err, out)
	}
	return nil
}

// RunFS performs mkdir, write, symlink, copy, move, chown, chmod, touch,
// remove, and prune operations in pure Go (zero shell forks).
func (r *OperationRunner) RunFS(_ context.Context, req domain.ExecRequest) error {
	base := req.Dir
	for _, m := range req.Op.Mkdir {
		p := resolvePath(base, m.Path)
		if err := os.MkdirAll(p, 0o755); err != nil {
			return fmt.Errorf("mkdir %s: %w", p, err)
		}
		if m.Mode != "" {
			mode, err := parseMode(m.Mode)
			if err != nil {
				return fmt.Errorf("mkdir %s mode: %w", p, err)
			}
			if err := os.Chmod(p, mode); err != nil {
				return fmt.Errorf("chmod %s: %w", p, err)
			}
		}
		if m.Owner != "" {
			owner, group, _ := strings.Cut(m.Owner, ":")
			if err := chownPath(p, owner, group, false); err != nil {
				return fmt.Errorf("chown %s: %w", p, err)
			}
		}
	}
	for _, w := range req.Op.Write {
		p := resolvePath(base, w.Path)
		mode := os.FileMode(0o644)
		if w.Mode != "" {
			parsed, err := parseMode(w.Mode)
			if err != nil {
				return fmt.Errorf("write %s mode: %w", p, err)
			}
			mode = parsed
		}
		if w.Append {
			if err := appendFile(p, []byte(w.Content), mode); err != nil {
				return fmt.Errorf("write append %s: %w", p, err)
			}
		} else if err := writeFileAtomic(p, []byte(w.Content), mode); err != nil {
			return fmt.Errorf("write %s: %w", p, err)
		}
		if w.Owner != "" {
			owner, group, _ := strings.Cut(w.Owner, ":")
			if err := chownPath(p, owner, group, false); err != nil {
				return fmt.Errorf("write chown %s: %w", p, err)
			}
		}
	}
	for _, sl := range req.Op.Symlink {
		link := resolvePath(base, sl.Link)
		if sl.Force {
			if err := forceSymlink(sl.Target, link); err != nil {
				return fmt.Errorf("symlink %s -> %s: %w", link, sl.Target, err)
			}
		} else {
			if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
				return fmt.Errorf("symlink mkdir %s: %w", link, err)
			}
			if err := os.Symlink(sl.Target, link); err != nil {
				return fmt.Errorf("symlink %s -> %s: %w", link, sl.Target, err)
			}
		}
	}
	for _, c := range req.Op.Copy {
		src := resolvePath(base, c.From)
		dst := resolvePath(base, c.To)
		if c.Recursive {
			if err := copyTree(src, dst, c.PreserveLinks); err != nil {
				return fmt.Errorf("copy %s -> %s: %w", src, dst, err)
			}
		} else {
			mode := os.FileMode(0)
			if c.Mode != "" {
				parsed, err := parseMode(c.Mode)
				if err != nil {
					return fmt.Errorf("copy %s mode: %w", dst, err)
				}
				mode = parsed
			}
			if err := r.CopyFile(src, dst, mode); err != nil {
				return fmt.Errorf("copy %s -> %s: %w", src, dst, err)
			}
		}
	}
	for _, mv := range req.Op.Move {
		src := resolvePath(base, mv.From)
		dst := resolvePath(base, mv.To)
		if err := movePath(src, dst); err != nil {
			return fmt.Errorf("move %s -> %s: %w", src, dst, err)
		}
	}
	for _, c := range req.Op.Chown {
		if err := chownPath(resolvePath(base, c.Path), c.Owner, c.Group, c.Recursive); err != nil {
			return fmt.Errorf("chown %s: %w", c.Path, err)
		}
	}
	for _, c := range req.Op.Chmod {
		mode, err := parseMode(c.Mode)
		if err != nil {
			return fmt.Errorf("chmod %s mode: %w", c.Path, err)
		}
		if err := os.Chmod(resolvePath(base, c.Path), mode); err != nil {
			return fmt.Errorf("chmod %s: %w", c.Path, err)
		}
	}
	for _, rawPath := range req.Op.Touch {
		p := resolvePath(base, rawPath)
		if err := touchFile(p); err != nil {
			return fmt.Errorf("touch %s: %w", p, err)
		}
	}
	for _, rawPath := range req.Op.Remove {
		p := resolvePath(base, rawPath)
		if err := os.RemoveAll(p); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove %s: %w", p, err)
		}
	}
	if req.Op.Prune != nil {
		if err := pruneTree(base, req.Op.Prune); err != nil {
			return fmt.Errorf("prune %s: %w", req.Op.Prune.Root, err)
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
	if err := runCmd(ctx, exec.CommandContext(ctx, g.Tool, args...), process.Spec{Dir: req.Dir, Env: req.Env, Verbose: req.Verbose}); err != nil {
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
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if mode == 0 {
		mode = info.Mode().Perm()
	}
	return copyRegularFile(src, dst, mode)
}

func resolvePath(base, p string) string {
	if base == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(base, p)
}

func parseMode(s string) (os.FileMode, error) {
	parsed, err := strconv.ParseUint(s, 8, 32)
	if err != nil {
		return 0, fmt.Errorf("parse mode %q: %w", s, err)
	}
	return os.FileMode(parsed), nil
}

func forceSymlink(target, link string) error {
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	_ = os.Remove(link)
	return os.Symlink(target, link)
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".forge-write-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

func appendFile(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, mode.Perm())
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func touchFile(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	_ = f.Close()
	now := time.Now()
	return os.Chtimes(path, now, now)
}

func copyRegularFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode.Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Chmod(mode); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func copyEntry(src, dst string, mode fs.FileMode, preserveLinks bool) error {
	if preserveLinks && mode&fs.ModeSymlink != 0 {
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return forceSymlink(target, dst)
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	return copyRegularFile(src, dst, info.Mode())
}

func copyTree(src, dst string, preserveLinks bool) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return copyEntry(p, target, info.Mode(), preserveLinks)
	})
}

func movePath(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	} else if !strings.Contains(err.Error(), "cross-device") && err != syscall.EXDEV {
		return err
	}
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.IsDir() {
		if err := copyTree(src, dst, true); err != nil {
			return err
		}
	} else if err := copyEntry(src, dst, info.Mode(), true); err != nil {
		return err
	}
	return os.RemoveAll(src)
}

func pruneTree(base string, p *domain.PruneOp) error {
	root := resolvePath(base, p.Root)
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return nil
	}
	dirSet := make(map[string]bool, len(p.Dirs))
	for _, d := range p.Dirs {
		dirSet[d] = true
	}
	return filepath.WalkDir(root, func(cur string, d fs.DirEntry, err error) error {
		if err != nil || cur == root {
			return nil
		}
		name := d.Name()
		for _, k := range p.Keep {
			if ok, _ := filepath.Match(k, name); ok {
				return nil
			}
		}
		if d.IsDir() && dirSet[name] {
			_ = os.RemoveAll(cur)
			return filepath.SkipDir
		}
		for _, pat := range p.Names {
			if ok, _ := filepath.Match(pat, name); ok {
				_ = os.RemoveAll(cur)
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		return nil
	})
}

func chownPath(path, owner, group string, recursive bool) error {
	uid, gid, err := resolveUIDGID(owner, group)
	if err != nil {
		return err
	}
	if !recursive {
		return os.Lchown(path, uid, gid)
	}
	return filepath.WalkDir(path, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Lchown(p, uid, gid)
	})
}

func resolveUIDGID(owner, group string) (uid, gid int, err error) {
	uid, gid = -1, -1
	if owner != "" {
		if n, parseErr := strconv.Atoi(owner); parseErr == nil {
			uid = n
		} else {
			u, lookupErr := user.Lookup(owner)
			if lookupErr != nil {
				return -1, -1, fmt.Errorf("lookup user %q: %w", owner, lookupErr)
			}
			uid, _ = strconv.Atoi(u.Uid)
			if group == "" {
				gid, _ = strconv.Atoi(u.Gid)
			}
		}
	}
	if group != "" {
		if n, parseErr := strconv.Atoi(group); parseErr == nil {
			gid = n
		} else {
			g, lookupErr := user.LookupGroup(group)
			if lookupErr != nil {
				return -1, -1, fmt.Errorf("lookup group %q: %w", group, lookupErr)
			}
			gid, _ = strconv.Atoi(g.Gid)
		}
	}
	return uid, gid, nil
}

func runCmd(ctx context.Context, cmd *exec.Cmd, spec process.Spec) error {
	out, err := process.Run(ctx, cmd, spec)
	if err != nil {
		return fmt.Errorf("%v: %w\n%s", cmd.Args, err, out)
	}
	return nil
}
