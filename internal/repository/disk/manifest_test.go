package disk

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/domain"
)

func writeManifest(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
	require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	return p
}

func TestLoad_NotFound(t *testing.T) {
	_, err := NewManifestRepository().Load(context.Background(), "/nonexistent/forge.toml")
	assert.ErrorIs(t, err, domain.ErrManifestNotFound)
}

func TestLoad_BasicAndPackagesForms(t *testing.T) {
	dir := t.TempDir()
	path := writeManifest(t, dir, "forge.toml", `
[project]
name = "demo"
[vars]
VERSION = "1.0"
[[components]]
name = "deps"
ops = [
  { packages = ["curl", "git"] },
  { packages = { build = ["bison"], runtime = ["zlib"], remove = ["vim-tiny"] } },
]
`)
	m, err := NewManifestRepository().Load(context.Background(), path)
	require.NoError(t, err)
	assert.Equal(t, "demo", m.Project.Name)
	assert.Empty(t, m.Includes, "root manifest is not counted as an include")
	require.Len(t, m.Steps, 1)
	assert.Equal(t, []string{"curl", "git"}, m.Steps[0].Ops[0].Packages.Runtime)
	assert.Equal(t, []string{"bison"}, m.Steps[0].Ops[1].Packages.Build)
}

func TestLoad_RejectsUnknownKeysInPackagesTable(t *testing.T) {
	dir := t.TempDir()
	path := writeManifest(t, dir, "forge.toml", `
[[components]]
name = "bad"
ops = [{ packages = { biuld = ["gcc"] } }]
`)
	_, err := NewManifestRepository().Load(context.Background(), path)
	assert.ErrorIs(t, err, domain.ErrInvalidManifest)
}

func TestLoad_RejectsLegacyForms(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"install.toml": `[[components]]` + "\n" + `name = "old"` + "\n" + `ops = [{ install = { source = { type = "archive", source = "x" } } }]`,
		"apt.toml":     `[[components]]` + "\n" + `name = "old"` + "\n" + `ops = [{ apt = { action = "install", packages = ["curl"] } }]`,
		"steps.toml":   `[[steps]]` + "\n" + `name = "old"` + "\n" + `run = "shell"`,
	} {
		path := writeManifest(t, dir, name, body)
		_, err := NewManifestRepository().Load(context.Background(), path)
		assert.ErrorIs(t, err, domain.ErrInvalidManifest, name)
	}
}

func TestLoad_IncludesAndCycleDetection(t *testing.T) {
	dir := t.TempDir()
	writeManifest(t, dir, "shared/base.toml", `[[components]]`+"\n"+`name = "base"`+"\n"+`ops = [{ raw = "echo base" }]`)
	path := writeManifest(t, dir, "forge.toml", `[[includes]]`+"\n"+`path = "shared/base.toml"`+"\n"+`[[components]]`+"\n"+`name = "own"`+"\n"+`ops = [{ raw = "echo own" }]`)
	m, err := NewManifestRepository().Load(context.Background(), path)
	require.NoError(t, err)
	assert.Len(t, m.Includes, 1)
	assert.Len(t, m.Steps, 2)

	writeManifest(t, dir, "a.toml", `[[includes]]`+"\n"+`path = "b.toml"`)
	bPath := writeManifest(t, dir, "b.toml", `[[includes]]`+"\n"+`path = "a.toml"`)
	_, err = NewManifestRepository().Load(context.Background(), bPath)
	require.ErrorIs(t, err, domain.ErrInvalidManifest)
	assert.Contains(t, err.Error(), "circular include")
}
