package disk

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/internal/repository"
	"github.com/supanadit/forge/pkg/abi"
	"github.com/supanadit/forge/pkg/process"
	"github.com/supanadit/forge/pkg/version"
)

const defaultReceiptRelDir = "var/lib/forge/installed"

// PackRepository splits a staged DESTDIR into runtime and -dev trees, strips
// runtime ELFs, inspects ELF DT_NEEDED / GLIBC symbol versions, and writes
// /var/lib/forge/installed/<name>.json receipts.
type PackRepository struct{}

// NewPackRepository creates a filesystem-backed pack writer.
func NewPackRepository() *PackRepository {
	return &PackRepository{}
}

// WritePackage materializes runtime/ and (when SplitDev is true and dev files
// exist) dev/ under req.OutDir along with their receipts.
func (r *PackRepository) WritePackage(ctx context.Context, req domain.PackWriteRequest) (domain.PackResult, error) {
	runtimeDir := filepath.Join(req.OutDir, "runtime")
	devDir := filepath.Join(req.OutDir, "dev")

	for _, d := range []string{runtimeDir, devDir} {
		if err := os.RemoveAll(d); err != nil {
			return domain.PackResult{}, err
		}
	}
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		return domain.PackResult{}, err
	}

	var hasDev bool
	err := filepath.WalkDir(req.StageDir, func(src string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(req.StageDir, src)
		if err != nil || rel == "." {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if isPrunedDocPath(relSlash) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}
		targetRoot := runtimeDir
		if req.SplitDev && isDevPath(relSlash, info.Mode()) {
			targetRoot = devDir
			hasDev = true
		}
		return copyStagedEntry(src, filepath.Join(targetRoot, rel), info.Mode())
	})
	if err != nil {
		return domain.PackResult{}, fmt.Errorf("pack split %s: %w", req.StageDir, err)
	}

	stripELFDir(ctx, runtimeDir)

	rtMeta, err := inspectAndHashTree(runtimeDir)
	if err != nil {
		return domain.PackResult{}, err
	}

	rtReceipt := req.Receipt
	rtReceipt.Needed = rtMeta.needed
	rtReceipt.Provides = rtMeta.provides
	rtReceipt.Libc = rtMeta.libc
	rtReceipt.MinGLIBC = rtMeta.minGLIBC
	rtReceipt.MinGLIBCBinary = rtMeta.minGLIBCBinary
	rtReceipt.MinGLIBCXX = rtMeta.minGLIBCXX
	rtReceipt.MinCXXABI = rtMeta.minCXXABI
	rtReceipt.Files = rtMeta.files
	if rtReceipt.Arch == "" && rtMeta.arch != "" {
		rtReceipt.Arch = rtMeta.arch
	}
	if err := writeReceiptFile(runtimeDir, rtReceipt); err != nil {
		return domain.PackResult{}, err
	}

	res := domain.PackResult{
		Name:           rtReceipt.Name,
		Version:        rtReceipt.Version,
		RuntimeDir:     runtimeDir,
		RuntimeReceipt: rtReceipt,
	}

	if hasDev {
		devMeta, err := inspectAndHashTree(devDir)
		if err != nil {
			return domain.PackResult{}, err
		}
		devReceipt := req.Receipt
		devReceipt.Name = req.Receipt.Name + "-dev"
		devReceipt.Deps = append([]string{fmt.Sprintf("%s@%s", req.Receipt.Name, req.Receipt.Version)}, req.Receipt.Deps...)
		devReceipt.Needed = devMeta.needed
		devReceipt.Provides = devMeta.provides
		devReceipt.Libc = devMeta.libc
		devReceipt.MinGLIBC = devMeta.minGLIBC
		devReceipt.MinGLIBCBinary = devMeta.minGLIBCBinary
		devReceipt.MinGLIBCXX = devMeta.minGLIBCXX
		devReceipt.MinCXXABI = devMeta.minCXXABI
		devReceipt.Files = devMeta.files
		if err := writeReceiptFile(devDir, devReceipt); err != nil {
			return domain.PackResult{}, err
		}
		res.DevDir = devDir
		res.DevReceipt = &devReceipt
	}

	return res, nil
}

func isPrunedDocPath(relSlash string) bool {
	parts := strings.Split(relSlash, "/")
	for i := 0; i < len(parts)-1; i++ {
		if parts[i] == "share" && (parts[i+1] == "doc" || parts[i+1] == "man" || parts[i+1] == "info") {
			return true
		}
	}
	return false
}

func isDevPath(relSlash string, mode fs.FileMode) bool {
	parts := strings.Split(relSlash, "/")
	for i, seg := range parts[:len(parts)-1] {
		switch seg {
		case "include", "pkgconfig":
			return true
		case "cmake":
			// CMake package configs live in lib/cmake or share/cmake, and only
			// those are development files. Matching any directory merely named
			// "cmake" stripped runtime payload from tools: meson's
			// mesonbuild/cmake package is imported at runtime, so dropping it
			// broke every consumer with ModuleNotFoundError: mesonbuild.cmake.
			if i > 0 && (parts[i-1] == "lib" || parts[i-1] == "share") {
				return true
			}
		}
	}
	// "aclocal" is deliberately absent: distributions ship aclocal macro
	// directories (e.g. /usr/share/aclocal/libtool.m4) in the runtime package
	// because autoreconf needs them, and a tool that loses them cannot work.
	base := parts[len(parts)-1]
	if strings.HasSuffix(base, ".a") || strings.HasSuffix(base, ".la") || strings.HasSuffix(base, ".pc") {
		return true
	}
	// Unversioned libfoo.so symlinks (e.g. libfoo.so -> libfoo.so.1) are
	// link-time artifacts; versioned libfoo.so.1* stay in runtime.
	if mode&fs.ModeSymlink != 0 && strings.HasSuffix(base, ".so") {
		return true
	}
	return false
}

func copyStagedEntry(src, dst string, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if mode&fs.ModeSymlink != 0 {
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		_ = os.Remove(dst)
		return os.Symlink(target, dst)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode.Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func stripELFDir(ctx context.Context, root string) {
	stripBin, err := exec.LookPath("strip")
	if err != nil || stripBin == "" {
		return
	}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if isELFFile(p) {
			_, _ = process.Quiet(ctx, exec.Command(stripBin, "--strip-unneeded", p))
		}
		return nil
	})
}

func isELFFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var magic [4]byte
	n, _ := f.Read(magic[:])
	return n == 4 && magic[0] == 0x7f && magic[1] == 'E' && magic[2] == 'L' && magic[3] == 'F'
}

type treeMeta struct {
	arch           string
	libc           string
	needed         []string
	provides       []string
	minGLIBC       string
	minGLIBCBinary string
	minGLIBCXX     string
	minCXXABI      string
	files          []domain.ReceiptFile
}

func inspectAndHashTree(root string) (treeMeta, error) {
	var meta treeMeta
	seenNeeded := map[string]struct{}{}
	seenProvides := map[string]struct{}{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		absPath := "/" + filepath.ToSlash(rel)
		if d.Type()&fs.ModeSymlink != 0 {
			meta.files = append(meta.files, domain.ReceiptFile{Path: absPath})
			return nil
		}
		digest, err := sha256File(p)
		if err != nil {
			return err
		}
		meta.files = append(meta.files, domain.ReceiptFile{Path: absPath, SHA256: digest})

		if !isELFFile(p) {
			return nil
		}
		info, err := abi.DetectELF(p)
		if err != nil {
			return nil
		}
		if meta.arch == "" && info.Arch != "" {
			meta.arch = info.Arch
		}
		meta.libc = abi.MergeLibc(meta.libc, info.Libc)
		for _, lib := range info.Needed {
			if _, ok := seenNeeded[lib]; !ok {
				seenNeeded[lib] = struct{}{}
				meta.needed = append(meta.needed, lib)
			}
		}
		for _, soname := range info.Provides {
			if _, ok := seenProvides[soname]; !ok {
				seenProvides[soname] = struct{}{}
				meta.provides = append(meta.provides, soname)
			}
		}
		if info.MinGLIBC != "" && (meta.minGLIBC == "" || version.Compare(info.MinGLIBC, meta.minGLIBC) > 0) {
			meta.minGLIBC = info.MinGLIBC
			meta.minGLIBCBinary = absPath
		}
		if info.MinGLIBCXX != "" && (meta.minGLIBCXX == "" || version.Compare(info.MinGLIBCXX, meta.minGLIBCXX) > 0) {
			meta.minGLIBCXX = info.MinGLIBCXX
		}
		if info.MinCXXABI != "" && (meta.minCXXABI == "" || version.Compare(info.MinCXXABI, meta.minCXXABI) > 0) {
			meta.minCXXABI = info.MinCXXABI
		}
		return nil
	})
	if err != nil {
		return treeMeta{}, err
	}
	slices.Sort(meta.needed)
	slices.Sort(meta.provides)
	return meta, nil
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func writeReceiptFile(treeRoot string, receipt domain.PackageReceipt) error {
	data, err := repository.EncodeReceipt(receipt)
	if err != nil {
		return err
	}
	dir := filepath.Join(treeRoot, defaultReceiptRelDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, receipt.Name+".json"), data, 0o644)
}
