package disk

import (
	"context"
	"crypto/sha256"
	"debug/elf"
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

	needed, minGLIBC, runtimeFiles, err := inspectAndHashTree(runtimeDir)
	if err != nil {
		return domain.PackResult{}, err
	}

	rtReceipt := req.Receipt
	rtReceipt.Needed = needed
	rtReceipt.MinGLIBC = minGLIBC
	rtReceipt.Files = runtimeFiles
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
		_, _, devFiles, err := inspectAndHashTree(devDir)
		if err != nil {
			return domain.PackResult{}, err
		}
		devReceipt := req.Receipt
		devReceipt.Name = req.Receipt.Name + "-dev"
		devReceipt.Deps = append([]string{fmt.Sprintf("%s@%s", req.Receipt.Name, req.Receipt.Version)}, req.Receipt.Deps...)
		devReceipt.Files = devFiles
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
	for _, seg := range parts[:len(parts)-1] {
		switch seg {
		case "include", "pkgconfig", "cmake", "aclocal":
			return true
		}
	}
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

func inspectAndHashTree(root string) (needed []string, minGLIBC string, files []domain.ReceiptFile, err error) {
	seenNeeded := map[string]bool{}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		absPath := "/" + filepath.ToSlash(rel)
		if d.Type()&fs.ModeSymlink != 0 {
			files = append(files, domain.ReceiptFile{Path: absPath})
			return nil
		}
		digest, err := sha256File(p)
		if err != nil {
			return err
		}
		files = append(files, domain.ReceiptFile{Path: absPath, SHA256: digest})

		if isELFFile(p) {
			elfNeeded, elfGLIBC := inspectELF(p)
			for _, lib := range elfNeeded {
				if !seenNeeded[lib] {
					seenNeeded[lib] = true
					needed = append(needed, lib)
				}
			}
			if elfGLIBC != "" && (minGLIBC == "" || version.Compare(elfGLIBC, minGLIBC) > 0) {
				minGLIBC = elfGLIBC
			}
		}
		return nil
	})
	if err != nil {
		return nil, "", nil, err
	}
	slices.Sort(needed)
	return needed, minGLIBC, files, nil
}

func inspectELF(path string) (needed []string, maxGLIBC string) {
	f, err := elf.Open(path)
	if err != nil {
		return nil, ""
	}
	defer f.Close()

	if libs, err := f.ImportedLibraries(); err == nil {
		needed = libs
	}
	if syms, err := f.DynamicSymbols(); err == nil {
		for _, sym := range syms {
			if strings.HasPrefix(sym.Version, "GLIBC_") {
				v := strings.TrimPrefix(sym.Version, "GLIBC_")
				if maxGLIBC == "" || version.Compare(v, maxGLIBC) > 0 {
					maxGLIBC = v
				}
			}
		}
	}
	return needed, maxGLIBC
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
