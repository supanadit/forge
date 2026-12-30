package disk

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/domain"
)

func TestSBOMRepository_WriteCycloneDX15(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "sbom.cdx.json")
	doc := domain.SBOMDocument{
		Project:     domain.Project{Name: "demo", Description: "Demo image"},
		ToolVersion: "1.0",
		Components: []domain.SBOMComponent{
			{
				Ref:         "source:app:1.0",
				Type:        "application",
				Name:        "app",
				Version:     "1.0",
				PURL:        "pkg:generic/app@1.0",
				Scope:       "required",
				Licenses:    []string{"Apache-2.0"},
				Hashes:      []domain.SBOMHash{{Alg: "SHA-256", Content: "abcd"}},
				DownloadURL: "https://example.com/app-1.0.tar.gz",
				Properties:  map[string]string{"forge:step": "app"},
			},
		},
		Dependencies: []domain.SBOMDependency{{Ref: "forge:project:demo", DependsOn: []string{"source:app:1.0"}}},
	}

	require.NoError(t, NewSBOMRepository().Write(outPath, doc))
	raw, err := os.ReadFile(outPath)
	require.NoError(t, err)

	var parsed map[string]any
	require.NoError(t, json.Unmarshal(raw, &parsed))
	assert.Equal(t, "CycloneDX", parsed["bomFormat"])
	assert.Equal(t, "1.5", parsed["specVersion"])
	assert.Contains(t, parsed["serialNumber"], "urn:uuid:")
	comps, ok := parsed["components"].([]any)
	require.True(t, ok)
	require.Len(t, comps, 1)
}
