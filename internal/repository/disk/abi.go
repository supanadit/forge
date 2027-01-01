package disk

import (
	"fmt"
	"os"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/internal/repository"
)

// ABIRepository reads /var/lib/forge/abi.json profiles from disk.
type ABIRepository struct{}

// NewABIRepository creates a disk-backed ABI profile reader.
func NewABIRepository() *ABIRepository {
	return &ABIRepository{}
}

// ReadProfile loads and decodes an ABI profile JSON file from path.
func (r *ABIRepository) ReadProfile(path string) (domain.ABIProfile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return domain.ABIProfile{}, fmt.Errorf("read ABI profile %s: %w", path, err)
	}
	prof, err := repository.DecodeABIProfile(raw)
	if err != nil {
		return domain.ABIProfile{}, fmt.Errorf("parse ABI profile %s: %w", path, err)
	}
	return prof, nil
}
