// Package archive extracts compressed archives safely and packs/restores tar
// artifact archives.
package archive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Extract extracts .tar.gz, .tgz, .tar, .tar.xz, .tar.bz2, and .zip archives
// into dest. Formats the Go standard library cannot decode are delegated to the
// system tar, which refuses absolute paths and members that escape dest.
func Extract(path, dest string) error {
	switch {
	case strings.HasSuffix(path, ".tar.gz"), strings.HasSuffix(path, ".tgz"):
		return extractTarGz(path, dest)
	case strings.HasSuffix(path, ".tar"):
		return extractTar(path, dest)
	case strings.HasSuffix(path, ".tar.xz"), strings.HasSuffix(path, ".txz"):
		return extractViaTar(path, dest, "xJf")
	case strings.HasSuffix(path, ".tar.bz2"), strings.HasSuffix(path, ".tbz2"), strings.HasSuffix(path, ".tbz"):
		return extractViaTar(path, dest, "xjf")
	case strings.HasSuffix(path, ".zip"):
		return extractZip(path, dest)
	default:
		return fmt.Errorf("unsupported archive format: %s", path)
	}
}

// extractViaTar uses the system tar for compression formats the Go standard
// library cannot decode. GNU tar rejects members with absolute paths or ".."
// components, so extraction stays inside dest.
func extractViaTar(path, dest, flags string) error {
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	cmd := exec.Command("tar", flags, path, "-C", dest)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("extract %s: %w: %s", filepath.Base(path), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ResolveSourceDir returns a single nested directory containing a build file,
// or dir itself otherwise.
func ResolveSourceDir(dir string) string {
	if hasBuildFile(dir) {
		return dir
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return dir
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			dirs = append(dirs, e.Name())
		}
	}
	if len(dirs) == 1 {
		candidate := filepath.Join(dir, dirs[0])
		if hasBuildFile(candidate) {
			return candidate
		}
	}
	return dir
}

// PackPaths tars the given absolute paths relative to "/" into outPath using a
// temp file and atomic rename. Returns nil when no valid paths are given.
func PackPaths(ctx context.Context, outPath string, paths []string) error {
	rels := collectRelativePaths(paths)
	if len(rels) == 0 {
		return nil
	}
	dir := filepath.Dir(outPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(dir, ".artifact-*.tmp")
	if err != nil {
		return err
	}
	tmp := tmpFile.Name()
	_ = tmpFile.Close()
	defer os.Remove(tmp)

	args := append([]string{"czf", tmp, "-C", "/"}, rels...)
	cmd := exec.CommandContext(ctx, "tar", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("tar pack %s: %w: %s", outPath, err, stderr.String())
	}
	return os.Rename(tmp, outPath)
}

// RestoreTarGz extracts a tar.gz artifact archive into destRoot.
func RestoreTarGz(ctx context.Context, archivePath, destRoot string) error {
	if _, err := os.Stat(archivePath); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "tar", "xzf", archivePath, "-C", destRoot)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("tar restore %s: %w: %s", archivePath, err, stderr.String())
	}
	return nil
}

func collectRelativePaths(paths []string) []string {
	var rels []string
	seen := make(map[string]bool, len(paths))
	for _, p := range paths {
		if p == "" || p == "/" {
			continue
		}
		cleaned := filepath.Clean(p)
		if !filepath.IsAbs(cleaned) || seen[cleaned] {
			continue
		}
		seen[cleaned] = true
		rels = append(rels, cleaned[1:])
	}
	return rels
}

func safeJoin(dest, name string) (string, error) {
	cleanDest := filepath.Clean(dest)
	target := filepath.Join(cleanDest, name)
	rel, err := filepath.Rel(cleanDest, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("archive entry %q escapes destination %q", name, dest)
	}
	return target, nil
}

func extractTarGz(path, dest string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	return untar(gz, dest)
}

func extractTar(path, dest string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return untar(f, dest)
}

func untar(r io.Reader, dest string) error {
	tr := tar.NewReader(r)
	type dirTime struct {
		path    string
		modTime time.Time
	}
	var dirTimes []dirTime
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		target, err := safeJoin(dest, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			if !hdr.ModTime.IsZero() {
				dirTimes = append(dirTimes, dirTime{path: target, modTime: hdr.ModTime})
			}
		case tar.TypeReg:
			if err := writeReaderToFile(target, tr, os.FileMode(hdr.Mode)); err != nil {
				return err
			}
			if !hdr.ModTime.IsZero() {
				_ = os.Chtimes(target, hdr.ModTime, hdr.ModTime)
			}
		case tar.TypeSymlink:
			if err := createSafeSymlink(dest, target, hdr.Linkname); err != nil {
				return err
			}
		}
	}
	// Restore directory timestamps in reverse order so creating children does
	// not clobber parent mtimes (prevents autotools from falsely re-running).
	for i := len(dirTimes) - 1; i >= 0; i-- {
		_ = os.Chtimes(dirTimes[i].path, dirTimes[i].modTime, dirTimes[i].modTime)
	}
	return nil
}

func createSafeSymlink(dest, target, linkname string) error {
	resolved := linkname
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(filepath.Dir(target), linkname)
	}
	cleanDest := filepath.Clean(dest)
	rel, err := filepath.Rel(cleanDest, filepath.Clean(resolved))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("symlink %q -> %q escapes destination %q", target, linkname, dest)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	_ = os.Remove(target)
	return os.Symlink(linkname, target)
}

func extractZip(path, dest string) error {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		target, err := safeJoin(dest, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := extractZipFile(f, target); err != nil {
			return err
		}
	}
	return nil
}

func extractZipFile(f *zip.File, target string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	return writeReaderToFile(target, rc, f.Mode())
}

func writeReaderToFile(target string, r io.Reader, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, r); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func hasBuildFile(dir string) bool {
	for _, name := range []string{"configure", "Configure", "CMakeLists.txt", "Makefile", "makefile", "meson.build"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}
