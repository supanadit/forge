package oci

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/internal/repository"
)

func buildLayerTarGz(t *testing.T, files map[string][]byte) (blob []byte, digest string) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for path, content := range files {
		hdr := &tar.Header{
			Name: strings.TrimPrefix(path, "/"),
			Mode: 0o644,
			Size: int64(len(content)),
		}
		require.NoError(t, tw.WriteHeader(hdr))
		_, err := tw.Write(content)
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	sum := sha256.Sum256(buf.Bytes())
	return buf.Bytes(), "sha256:" + hex.EncodeToString(sum[:])
}

type fakeImage struct {
	blob   []byte
	digest string
	arch   string
}

func newFakeRegistry(t *testing.T, images map[string]fakeImage, requireBearer bool) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"test-tok"}`))
			return
		}
		if requireBearer && r.Header.Get("Authorization") != "Bearer test-tok" {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="%s/token",service="fake",scope="pull"`, srv.URL))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.Contains(r.URL.Path, "/manifests/") {
			rest := strings.TrimPrefix(r.URL.Path, "/v2/")
			repo, tag, _ := strings.Cut(rest, "/manifests/")
			// Platform digest lookup
			if strings.HasPrefix(tag, "sha256:") {
				for _, img := range images {
					if img.digest+"-m" == tag || img.digest == tag {
						w.Header().Set("Content-Type", mediaOCIManifest)
						_ = json.NewEncoder(w).Encode(map[string]any{
							"layers": []map[string]any{{"mediaType": "application/vnd.oci.image.layer.v1.tar+gzip", "digest": img.digest}},
						})
						return
					}
				}
				w.WriteHeader(http.StatusNotFound)
				return
			}
			img, ok := images[repo+":"+tag]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			arch := img.arch
			if arch == "" {
				arch = "amd64"
			}
			w.Header().Set("Content-Type", mediaOCIIndex)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"manifests": []map[string]any{{
					"mediaType": mediaOCIManifest,
					"digest":    img.digest,
					"platform":  map[string]any{"os": "linux", "architecture": arch},
				}},
			})
			return
		}
		if strings.Contains(r.URL.Path, "/blobs/") {
			_, dig, _ := strings.Cut(r.URL.Path, "/blobs/")
			for _, img := range images {
				if img.digest == dig {
					_, _ = w.Write(img.blob)
					return
				}
			}
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestPackagesRepository_InstallDepsAuthAndSafeRemove(t *testing.T) {
	sharedPath := "/opt/forge/lib/shared.so"
	opensslRec, err := repository.EncodeReceipt(domain.PackageReceipt{
		Name: "openssl", Version: "3.0.22", ABI: "v1",
		Files: []domain.ReceiptFile{
			{Path: "/opt/forge/lib/libssl.so.3"},
			{Path: sharedPath},
		},
	})
	require.NoError(t, err)
	libeventRec, err := repository.EncodeReceipt(domain.PackageReceipt{
		Name: "libevent", Version: "2.1.12", ABI: "v1",
		Deps: []string{"openssl@3.0.22-r1"},
		Files: []domain.ReceiptFile{
			{Path: "/opt/forge/lib/libevent.so"},
		},
	})
	require.NoError(t, err)
	devRec, err := repository.EncodeReceipt(domain.PackageReceipt{
		Name: "openssl-dev", Version: "3.0.22", ABI: "v1",
		Files: []domain.ReceiptFile{
			{Path: "/opt/forge/include/ssl.h"},
			{Path: sharedPath}, // intentionally overlaps runtime file to verify protection
		},
	})
	require.NoError(t, err)

	ob, od := buildLayerTarGz(t, map[string][]byte{
		"/opt/forge/lib/libssl.so.3":                  []byte("ssl"),
		sharedPath:                                    []byte("shared"),
		"/var/lib/forge/installed/openssl.json":       opensslRec,
	})
	lb, ld := buildLayerTarGz(t, map[string][]byte{
		"/opt/forge/lib/libevent.so":                  []byte("ev"),
		"/var/lib/forge/installed/libevent.json":      libeventRec,
	})
	db, dd := buildLayerTarGz(t, map[string][]byte{
		"/opt/forge/include/ssl.h":                    []byte("#pragma once"),
		sharedPath:                                    []byte("shared"),
		"/var/lib/forge/installed/openssl-dev.json":   devRec,
	})

	srv := newFakeRegistry(t, map[string]fakeImage{
		"pkg/openssl:3.0.22-r1":     {blob: ob, digest: od},
		"pkg/libevent:2.1.12-r1":    {blob: lb, digest: ld},
		"pkg/openssl:3.0.22-dev-r1": {blob: db, digest: dd},
	}, true)

	root := t.TempDir()
	reg := domain.Registry{URL: srv.URL + "/pkg", ABI: "v1", Arch: "amd64", Root: root}
	repo := NewPackagesRepository()

	// Install libevent -> transitively pulls openssl via bearer auth.
	installed, err := repo.Install(context.Background(), domain.OCIInstallRequest{
		Registry: reg,
		Specs:    []string{"libevent@2.1.12-r1", "openssl@3.0.22-dev-r1"},
	})
	require.NoError(t, err)
	assert.Contains(t, installed, "libevent")
	assert.Contains(t, installed, "openssl")
	assert.Contains(t, installed, "openssl-dev")
	_, err = os.Stat(filepath.Join(root, "opt/forge/lib/libssl.so.3"))
	assert.NoError(t, err)
	_, err = os.Stat(filepath.Join(root, "opt/forge/include/ssl.h"))
	assert.NoError(t, err)

	// Re-installing skips already present receipts idempotently.
	again, err := repo.Install(context.Background(), domain.OCIInstallRequest{
		Registry: reg,
		Specs:    []string{"openssl@3.0.22-r1"},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"openssl"}, again)

	// Removing openssl-dev deletes ssl.h but protects shared.so owned by openssl.
	require.NoError(t, repo.Remove(context.Background(), []string{"openssl-dev"}, root, false))
	_, err = os.Stat(filepath.Join(root, "opt/forge/include/ssl.h"))
	assert.True(t, os.IsNotExist(err))
	_, err = os.Stat(filepath.Join(root, "opt/forge/lib/shared.so"))
	assert.NoError(t, err)
}

func TestPackagesRepository_RejectsABIMismatch(t *testing.T) {
	rec, err := repository.EncodeReceipt(domain.PackageReceipt{
		Name: "php", Version: "4.4.9", ABI: "legacy",
		Files: []domain.ReceiptFile{{Path: "/opt/forge/bin/php"}},
	})
	require.NoError(t, err)
	blob, dig := buildLayerTarGz(t, map[string][]byte{
		"/opt/forge/bin/php":                []byte("php"),
		"/var/lib/forge/installed/php.json": rec,
	})
	srv := newFakeRegistry(t, map[string]fakeImage{
		"pkg/php:4.4.9-r1": {blob: blob, digest: dig},
	}, false)

	root := t.TempDir()
	repo := NewPackagesRepository()
	_, err = repo.Install(context.Background(), domain.OCIInstallRequest{
		Registry: domain.Registry{URL: srv.URL + "/pkg", ABI: "v1", Arch: "amd64", Root: root},
		Specs:    []string{"php@4.4.9-r1"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "incompatible with registry ABI")
	_, statErr := os.Stat(filepath.Join(root, "opt/forge/bin/php"))
	assert.True(t, os.IsNotExist(statErr), "incompatible package files must be cleaned up")
}

func TestParsePackageRef(t *testing.T) {
	ref, err := parsePackageRef("openssl@3.0.22-r1", "oci://ghcr.io/supanadit/containers/pkg")
	require.NoError(t, err)
	assert.Equal(t, packageRef{scheme: "https", host: "ghcr.io", repo: "supanadit/containers/pkg/openssl", tag: "3.0.22-r1"}, ref)

	full, err := parsePackageRef("ghcr.io/supanadit/containers/base:v1-r1", "")
	require.NoError(t, err)
	assert.Equal(t, packageRef{scheme: "https", host: "ghcr.io", repo: "supanadit/containers/base", tag: "v1-r1"}, full)
}

func TestPackagesRepository_EnforcesABIProfileAndConflicts(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "var/lib/forge"), 0o755))
	abiJSON := `{"abi":"glibc228","arch":"amd64","libc":"glibc","libc_version":"2.28"}`
	require.NoError(t, os.WriteFile(filepath.Join(root, "var/lib/forge/abi.json"), []byte(abiJSON), 0o644))

	muslRec, _ := repository.EncodeReceipt(domain.PackageReceipt{
		Name: "mtool", Version: "1.0.0", Revision: "r1", Arch: "amd64", ABI: "musl12", Libc: "musl",
		Files: []domain.ReceiptFile{{Path: "/opt/forge/bin/mtool"}},
	})
	mb, md := buildLayerTarGz(t, map[string][]byte{
		"/opt/forge/bin/mtool":                []byte("m"),
		"/var/lib/forge/installed/mtool.json": muslRec,
	})
	staticRec, _ := repository.EncodeReceipt(domain.PackageReceipt{
		Name: "ztool", Version: "1.0.0", Revision: "r1", Arch: "amd64", Libc: "static",
		Files: []domain.ReceiptFile{{Path: "/opt/forge/bin/ztool"}},
	})
	sb, sd := buildLayerTarGz(t, map[string][]byte{
		"/opt/forge/bin/ztool":                []byte("z"),
		"/var/lib/forge/installed/ztool.json": staticRec,
	})
	srv := newFakeRegistry(t, map[string]fakeImage{
		"pkg/mtool:1.0.0-r1": {blob: mb, digest: md},
		"pkg/ztool:1.0.0-r1": {blob: sb, digest: sd},
	}, false)

	repo := NewPackagesRepository()
	_, err := repo.Install(context.Background(), domain.OCIInstallRequest{
		Registry: domain.Registry{URL: srv.URL + "/pkg", ABI: "glibc228", Arch: "amd64", Root: root},
		Specs:    []string{"mtool@1.0.0-r1"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "libc_mismatch")

	got, err := repo.Install(context.Background(), domain.OCIInstallRequest{
		Registry: domain.Registry{URL: srv.URL + "/pkg", ABI: "glibc228", Arch: "amd64", Root: root},
		Specs:    []string{"ztool@1.0.0-r1"},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"ztool"}, got)

	_, err = repo.Install(context.Background(), domain.OCIInstallRequest{
		Registry: domain.Registry{URL: srv.URL + "/pkg", ABI: "glibc228", Arch: "amd64", Root: root},
		Specs:    []string{"ztool@1.0.0-r1", "ztool@2.0.0-r1"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "version conflict")
}
