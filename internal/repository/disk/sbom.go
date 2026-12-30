package disk

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/internal/repository"
)

// SBOMRepository writes CycloneDX 1.5 JSON SBOM documents to disk or stdout.
type SBOMRepository struct{}

// NewSBOMRepository creates a disk-backed CycloneDX SBOM writer.
func NewSBOMRepository() *SBOMRepository {
	return &SBOMRepository{}
}

// Write encodes doc as CycloneDX 1.5 JSON and writes it to path (or stdout
// when path is "-").
func (r *SBOMRepository) Write(path string, doc domain.SBOMDocument) error {
	bom := repository.ToCycloneDX(doc)
	data, err := json.MarshalIndent(bom, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if path == "-" {
		_, err := os.Stdout.Write(data)
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".sbom-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}
