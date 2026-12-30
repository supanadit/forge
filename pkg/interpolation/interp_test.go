package interpolation

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestReplace(t *testing.T) {
	vars := map[string]string{"VERSION": "13.5", "A": "1", "B": "2", "PORT": "6432"}
	assert.Equal(t, "v13.5.tar.gz", Replace("v${VERSION}.tar.gz", EnvLookup(vars)))
	assert.Equal(t, "${NOPE}", Replace("${NOPE}", EnvLookup(map[string]string{})))
	assert.Equal(t, "5432", Replace("${PORT:-5432}", EnvLookup(map[string]string{})))
	assert.Equal(t, "6432", Replace("${PORT:-5432}", EnvLookup(vars)))
	assert.Equal(t, "1-2-1", Replace("${A}-${B}-${A}", EnvLookup(vars)))
	assert.Equal(t, "1", Replace("${NOPE:-${A}}", EnvLookup(vars)))
	assert.Equal(t, "plain string", Replace("plain string", EnvLookup(map[string]string{})))
	assert.Equal(t, "${POSTGRESQL_VERSION%%.*}", Replace("${POSTGRESQL_VERSION%%.*}", EnvLookup(map[string]string{"POSTGRESQL_VERSION": "13.5"})))
}

func TestReplaceAll(t *testing.T) {
	lookup := EnvLookup(map[string]string{"PREFIX": "/opt/x"})
	assert.Nil(t, ReplaceAll(nil, lookup))
	assert.Equal(t, []string{"--prefix=/opt/x", "--raw"}, ReplaceAll([]string{"--prefix=${PREFIX}", "--raw"}, lookup))
}

func TestReferencedVars(t *testing.T) {
	got := ReferencedVars("url=${BASE}/${VER:-1.0}&other=${BASE}&sub=${PG%%.*}")
	assert.Equal(t, []string{"BASE", "PG", "VER"}, got)
}

func TestMergeVarsAndEnv(t *testing.T) {
	base := map[string]string{"a": "1", "b": "2"}
	override := map[string]string{"b": "3", "c": "4"}
	merged := MergeVars(base, override)
	assert.Equal(t, map[string]string{"a": "1", "b": "3", "c": "4"}, merged)
	assert.Equal(t, "2", base["b"])

	got := EnvToVars([]string{"A=1", "B=two", "noequals"})
	assert.Equal(t, map[string]string{"A": "1", "B": "two"}, got)
}
