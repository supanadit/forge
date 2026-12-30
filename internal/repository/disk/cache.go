package disk

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/pkg/archive"
)

const artifactSuffix = ".tar.gz"

// CacheStore persists cache metadata JSON and artifact tarballs on disk.
type CacheStore struct {
	defaultDir string
}

// NewCacheStore creates a disk-backed cache store rooted at defaultDir.
func NewCacheStore(defaultDir string) (*CacheStore, error) {
	if defaultDir == "" {
		return nil, fmt.Errorf("cache dir is empty")
	}
	return &CacheStore{defaultDir: defaultDir}, nil
}

func (s *CacheStore) root(dir string) string {
	if dir != "" {
		return dir
	}
	return s.defaultDir
}

func (s *CacheStore) projectDir(dir, project string) string {
	return filepath.Join(s.root(dir), project)
}

func (s *CacheStore) artifactDir(dir, project string) string {
	return filepath.Join(s.root(dir), "artifacts", project)
}

func (s *CacheStore) stepPath(ref domain.CacheRef) string {
	return filepath.Join(s.projectDir(ref.Dir, ref.Project), ref.Name+"."+ref.Key+".json")
}

// ArtifactPath returns the artifact tarball path for ref.
func (s *CacheStore) ArtifactPath(ref domain.CacheRef) string {
	return filepath.Join(s.artifactDir(ref.Dir, ref.Project), ref.Name+"."+ref.Key+artifactSuffix)
}

// Lookup returns a cached entry if present and matching key.
func (s *CacheStore) Lookup(ref domain.CacheRef) (domain.CacheEntry, bool) {
	data, err := os.ReadFile(s.stepPath(ref))
	if err != nil {
		return domain.CacheEntry{}, false
	}
	var entry domain.CacheEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		return domain.CacheEntry{}, false
	}
	if entry.Key != ref.Key || entry.Status != string(domain.StepStatusSuccess) {
		return domain.CacheEntry{}, false
	}
	return entry, true
}

// Save writes a cache entry JSON file for ref.
func (s *CacheStore) Save(ref domain.CacheRef, entry domain.CacheEntry) error {
	if err := os.MkdirAll(s.projectDir(ref.Dir, ref.Project), 0o755); err != nil {
		return err
	}
	entry.Name = ref.Name
	entry.Key = ref.Key
	entry.Status = string(domain.StepStatusSuccess)
	data, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.stepPath(ref), data, 0o644)
}

// Prune removes metadata and artifacts for steps not in validSteps (all when nil).
func (s *CacheStore) Prune(dir, project string, validSteps map[string]bool) error {
	if err := pruneDir(s.projectDir(dir, project), ".json", validSteps); err != nil {
		return err
	}
	return pruneDir(s.artifactDir(dir, project), artifactSuffix, validSteps)
}

func pruneDir(dir, suffix string, validSteps map[string]bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), suffix) {
			continue
		}
		base := strings.TrimSuffix(e.Name(), suffix)
		name := base
		if j := strings.LastIndex(base, "."); j >= 0 {
			name = base[:j]
		}
		if validSteps == nil || !validSteps[name] {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	return nil
}

// List returns the cache entry JSON file paths for a project.
func (s *CacheStore) List(dir, project string) ([]string, error) {
	entries, err := os.ReadDir(s.projectDir(dir, project))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			out = append(out, filepath.Join(s.projectDir(dir, project), e.Name()))
		}
	}
	return out, nil
}

// SaveArtifact packs paths into the step's artifact tarball.
func (s *CacheStore) SaveArtifact(ctx context.Context, ref domain.CacheRef, paths []string) error {
	return archive.PackPaths(ctx, s.ArtifactPath(ref), paths)
}

// RestoreArtifact extracts the step's artifact tarball into "/".
func (s *CacheStore) RestoreArtifact(ctx context.Context, ref domain.CacheRef) error {
	return archive.RestoreTarGz(ctx, s.ArtifactPath(ref), "/")
}
