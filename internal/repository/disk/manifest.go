// Package disk implements forge's filesystem-backed repository drivers.
package disk

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/internal/repository"
)

// ManifestRepository loads TOML manifests from the local filesystem.
type ManifestRepository struct{}

// NewManifestRepository creates a filesystem-backed manifest repository.
func NewManifestRepository() *ManifestRepository {
	return &ManifestRepository{}
}

// Load reads and resolves the manifest at path, splicing inline includes
// while rejecting circular includes and unknown TOML keys.
func (r *ManifestRepository) Load(ctx context.Context, path string) (domain.Manifest, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return domain.Manifest{}, err
	}
	if _, err := os.Stat(abs); err != nil {
		if os.IsNotExist(err) {
			return domain.Manifest{}, fmt.Errorf("%w: %s", domain.ErrManifestNotFound, path)
		}
		return domain.Manifest{}, err
	}
	doc, err := resolveManifestFile(ctx, abs, map[string]bool{})
	if err != nil {
		return domain.Manifest{}, fmt.Errorf("%w: %v", domain.ErrInvalidManifest, err)
	}
	return doc, nil
}

func resolveManifestFile(ctx context.Context, path string, visited map[string]bool) (domain.Manifest, error) {
	clean := filepath.Clean(path)
	if visited[clean] {
		return domain.Manifest{}, fmt.Errorf("circular include detected: %s", clean)
	}
	visited[clean] = true
	defer delete(visited, clean)

	raw, err := os.ReadFile(clean)
	if err != nil {
		return domain.Manifest{}, err
	}
	var dto repository.ManifestDTO
	dec := toml.NewDecoder(bytes.NewReader(raw)).EnableUnmarshalerInterface().DisallowUnknownFields()
	if err := dec.Decode(&dto); err != nil {
		return domain.Manifest{}, fmt.Errorf("parse %s: %w", clean, strictErr(err))
	}

	doc := domain.Manifest{
		Project: domain.Project{
			Name:        dto.Project.Name,
			Description: dto.Project.Description,
			NoCache:     dto.Project.NoCache,
			SBOM:        dto.Project.SBOM,
			Slim:        dto.Project.Slim,
		},
		Registry: domain.Registry{
			URL:     dto.Registry.URL,
			ABI:     dto.Registry.ABI,
			Arch:    dto.Registry.Arch,
			Root:    dto.Registry.Root,
			Compat:  dto.Registry.Compat,
			ABIFile: dto.Registry.ABIFile,
		},
		Vars: dto.Vars,
	}

	for _, inc := range dto.Includes {
		incPath := inc.Path
		if !filepath.IsAbs(incPath) {
			incPath = filepath.Join(filepath.Dir(clean), incPath)
		}
		sub, err := resolveManifestFile(ctx, incPath, visited)
		if err != nil {
			return domain.Manifest{}, err
		}
		doc.Steps = append(doc.Steps, sub.Steps...)
		if doc.Registry.URL == "" && sub.Registry.URL != "" {
			doc.Registry = sub.Registry
		}
		doc.Includes = append(doc.Includes, filepath.Clean(incPath))
		doc.Includes = append(doc.Includes, sub.Includes...)
	}

	for _, c := range dto.Components {
		doc.Steps = append(doc.Steps, repository.TranslateComponent(c))
	}
	return doc, nil
}

func strictErr(err error) error {
	var se *toml.StrictMissingError
	if !errors.As(err, &se) {
		return err
	}
	var parts []string
	for i := range se.Errors {
		parts = append(parts, fmt.Sprintf("%q", strings.Join(se.Errors[i].Key(), ".")))
	}
	if len(parts) == 0 {
		return err
	}
	return fmt.Errorf("unknown field(s): %s", strings.Join(parts, ", "))
}
