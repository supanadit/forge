package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtract_RejectsTarSlip(t *testing.T) {
	tarPath := filepath.Join(t.TempDir(), "evil.tar.gz")
	f, err := os.Create(tarPath)
	require.NoError(t, err)
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	body := []byte("pwned")
	require.NoError(t, tw.WriteHeader(&tar.Header{Name: "../escape.txt", Mode: 0o644, Size: int64(len(body))}))
	_, err = tw.Write(body)
	require.NoError(t, err)
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	require.NoError(t, f.Close())

	err = Extract(tarPath, t.TempDir())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "escapes destination")
}

func TestExtract_RejectsZipSlip(t *testing.T) {
	zipPath := filepath.Join(t.TempDir(), "evil.zip")
	f, err := os.Create(zipPath)
	require.NoError(t, err)
	zw := zip.NewWriter(f)
	w, err := zw.Create("../../escape.txt")
	require.NoError(t, err)
	_, err = w.Write([]byte("pwned"))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	require.NoError(t, f.Close())

	err = Extract(zipPath, t.TempDir())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "escapes destination")
}

func TestPackPaths_SkipsEmptyValidPaths(t *testing.T) {
	out := filepath.Join(t.TempDir(), "artifact.tar.gz")
	require.NoError(t, PackPaths(context.Background(), out, []string{"", "/", "relative/path"}))
	_, err := os.Stat(out)
	assert.True(t, os.IsNotExist(err))
}

func TestExtract_PreservesTarModTime(t *testing.T) {
	tarPath := filepath.Join(t.TempDir(), "times.tar.gz")
	dirTime := time.Date(2024, 5, 1, 12, 0, 0, 0, time.UTC)
	fileTime := time.Date(2023, 8, 15, 6, 30, 0, 0, time.UTC)

	f, err := os.Create(tarPath)
	require.NoError(t, err)
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	require.NoError(t, tw.WriteHeader(&tar.Header{
		Name:     "pkg/",
		Typeflag: tar.TypeDir,
		Mode:     0o755,
		ModTime:  dirTime,
	}))
	body := []byte("hello")
	require.NoError(t, tw.WriteHeader(&tar.Header{
		Name:     "pkg/configure",
		Typeflag: tar.TypeReg,
		Mode:     0o755,
		Size:     int64(len(body)),
		ModTime:  fileTime,
	}))
	_, err = tw.Write(body)
	require.NoError(t, err)
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	require.NoError(t, f.Close())

	dest := t.TempDir()
	require.NoError(t, Extract(tarPath, dest))

	fi, err := os.Stat(filepath.Join(dest, "pkg", "configure"))
	require.NoError(t, err)
	assert.Equal(t, fileTime, fi.ModTime().UTC())

	di, err := os.Stat(filepath.Join(dest, "pkg"))
	require.NoError(t, err)
	assert.Equal(t, dirTime, di.ModTime().UTC())
}

func TestExtract_TarXz(t *testing.T) {
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("tar not available")
	}
	if _, err := exec.LookPath("xz"); err != nil {
		t.Skip("xz not available")
	}

	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	require.NoError(t, os.MkdirAll(filepath.Join(src, "pkg-1.0"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(src, "pkg-1.0", "README"), []byte("hello"), 0o644))

	archivePath := filepath.Join(dir, "pkg-1.0.tar.xz")
	cmd := exec.Command("tar", "cJf", archivePath, "-C", src, "pkg-1.0")
	require.NoError(t, cmd.Run())

	dest := filepath.Join(dir, "out")
	require.NoError(t, Extract(archivePath, dest))

	got, err := os.ReadFile(filepath.Join(dest, "pkg-1.0", "README"))
	require.NoError(t, err)
	assert.Equal(t, "hello", string(got))
}
