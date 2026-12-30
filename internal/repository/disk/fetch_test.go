package disk

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/domain"
)

func makeTarGz(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	require.NoError(t, err)
	defer f.Close()
	gz := gzip.NewWriter(f)
	defer gz.Close()
	tw := tar.NewWriter(gz)
	defer tw.Close()
	for name, content := range files {
		body := []byte(content)
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body))}))
		_, err := tw.Write(body)
		require.NoError(t, err)
	}
}

func TestFetchArchive_DownloadChecksumAndClearCache(t *testing.T) {
	cacheDir := t.TempDir()
	tarPath := filepath.Join(t.TempDir(), "hello-1.0.tar.gz")
	makeTarGz(t, tarPath, map[string]string{"hello-1.0/configure": "#!/bin/sh\n"})

	f, err := os.Open(tarPath)
	require.NoError(t, err)
	h := sha256.New()
	_, err = io.Copy(h, f)
	require.NoError(t, err)
	_ = f.Close()
	sum := hex.EncodeToString(h.Sum(nil))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, tarPath)
	}))
	defer srv.Close()

	repo := NewFetchRepository()
	repo.SetCacheDir(cacheDir)
	src, err := repo.FetchArchive(context.Background(), domain.ArchiveFetch{
		URL:      srv.URL + "/hello-1.0.tar.gz",
		Checksum: sum + "  hello-1.0.tar.gz",
	})
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(src, "configure"))
	require.NoError(t, err)

	// URL-hashed cache prevents collisions between same-basename URLs.
	_, err = os.Stat(repo.archiveCachePath(srv.URL + "/hello-1.0.tar.gz"))
	require.NoError(t, err)

	require.NoError(t, repo.ClearCache())
	_, err = os.Stat(cacheDir)
	assert.True(t, os.IsNotExist(err))
}

func TestFetchArchive_ChecksumMismatch(t *testing.T) {
	cacheDir := t.TempDir()
	tarPath := filepath.Join(t.TempDir(), "x.tar.gz")
	makeTarGz(t, tarPath, map[string]string{"x/file": "data"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, tarPath)
	}))
	defer srv.Close()

	repo := NewFetchRepository()
	repo.SetCacheDir(cacheDir)
	_, err := repo.FetchArchive(context.Background(), domain.ArchiveFetch{
		URL:      srv.URL + "/x.tar.gz",
		Checksum: "deadbeef",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "checksum mismatch")
}
