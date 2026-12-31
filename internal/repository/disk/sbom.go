package disk

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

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

// ReadReceipts loads all *.json package receipts from dir. Missing directories
// return nil without error so manifests without installed receipts keep working.
func (r *SBOMRepository) ReadReceipts(dir string) ([]domain.PackageReceipt, error) {
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)

	receipts := make([]domain.PackageReceipt, 0, len(names))
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		rec, err := repository.DecodeReceipt(raw)
		if err != nil {
			return nil, err
		}
		if rec.Name != "" {
			receipts = append(receipts, rec)
		}
	}
	return receipts, nil
}
