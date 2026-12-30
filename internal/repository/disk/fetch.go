package disk

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/pkg/archive"
	"github.com/supanadit/forge/pkg/checksum"
	"github.com/supanadit/forge/pkg/process"
)

// FetchRepository acquires source trees via git clone or archive download.
type FetchRepository struct {
	cacheDir string
	client   *http.Client
}

// NewFetchRepository creates a filesystem/networking-backed fetch repository.
func NewFetchRepository() *FetchRepository {
	return &FetchRepository{
		cacheDir: filepath.Join(os.TempDir(), "forge-cache"),
		client:   &http.Client{},
	}
}

// SetCacheDir overrides the download/extract cache location.
func (r *FetchRepository) SetCacheDir(dir string) { r.cacheDir = dir }

// ClearCache removes downloaded archives and extracted source trees.
func (r *FetchRepository) ClearCache() error {
	if err := os.RemoveAll(r.cacheDir); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove fetch cache %s: %w", r.cacheDir, err)
	}
	return nil
}

// FetchArchive downloads (atomically, keyed by URL hash) and extracts an
// archive, verifying checksums when provided.
func (r *FetchRepository) FetchArchive(ctx context.Context, spec domain.ArchiveFetch) (string, error) {
	if spec.URL == "" {
		return "", fmt.Errorf("fetch archive: empty url")
	}
	if err := os.MkdirAll(r.cacheDir, 0o755); err != nil {
		return "", err
	}

	archivePath := r.archiveCachePath(spec.URL)
	if _, err := os.Stat(archivePath); os.IsNotExist(err) {
		if err := r.download(ctx, spec.URL, archivePath); err != nil {
			return "", err
		}
	}

	if spec.Checksum != "" {
		if err := checksum.VerifyFile(archivePath, spec.ChecksumType, spec.Checksum); err != nil {
			return "", fmt.Errorf("verify %s: %w", filepath.Base(archivePath), err)
		}
	}

	dest := spec.Dest
	if dest == "" {
		base := strings.TrimSuffix(filepath.Base(archivePath), filepath.Ext(filepath.Base(archivePath)))
		dest = filepath.Join(r.cacheDir, base)
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", err
	}
	if err := archive.Extract(archivePath, dest); err != nil {
		return "", err
	}
	return archive.ResolveSourceDir(dest), nil
}

// FetchGit clones a git repository (or updates ref on an existing clone).
func (r *FetchRepository) FetchGit(ctx context.Context, spec domain.GitFetch, verbose bool) (string, error) {
	if spec.URL == "" {
		return "", fmt.Errorf("fetch git: empty url")
	}
	if err := os.MkdirAll(r.cacheDir, 0o755); err != nil {
		return "", err
	}

	dest := spec.Dest
	if dest == "" {
		name := strings.TrimSuffix(filepath.Base(spec.URL), ".git")
		dest = filepath.Join(r.cacheDir, shortHash(spec.URL)+"-"+name)
	}

	if _, err := os.Stat(filepath.Join(dest, ".git")); os.IsNotExist(err) {
		args := []string{"clone"}
		if spec.Depth > 0 {
			args = append(args, "--depth", fmt.Sprintf("%d", spec.Depth))
		}
		if spec.Ref != "" {
			args = append(args, "-b", spec.Ref)
		}
		args = append(args, spec.URL, dest)
		out, err := process.Run(ctx, exec.Command("git", args...), process.Spec{Verbose: verbose})
		if err != nil {
			return "", fmt.Errorf("git clone %s: %w\n%s", spec.URL, err, out)
		}
	} else if spec.Ref != "" {
		out, err := process.Run(ctx, exec.Command("git", "checkout", spec.Ref), process.Spec{Dir: dest, Verbose: verbose})
		if err != nil {
			return "", fmt.Errorf("git checkout %s: %w\n%s", spec.Ref, err, out)
		}
	}
	return archive.ResolveSourceDir(dest), nil
}

func (r *FetchRepository) archiveCachePath(rawURL string) string {
	return filepath.Join(r.cacheDir, shortHash(rawURL)+"-"+filepath.Base(rawURL))
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:6])
}

func (r *FetchRepository) download(ctx context.Context, url, dest string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: status %d", url, resp.StatusCode)
	}

	tmp, err := os.CreateTemp(filepath.Dir(dest), ".download-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := io.Copy(tmp, resp.Body); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, dest)
}
