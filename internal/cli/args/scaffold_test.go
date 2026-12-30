package args

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRegisterInitCmd(t *testing.T) {
	dir := t.TempDir()
	root := NewRootCmd()
	RegisterInitCmd(root)
	root.SetArgs([]string{"init", dir})
	require.NoError(t, root.Execute())

	data, err := os.ReadFile(filepath.Join(dir, "forge.toml"))
	require.NoError(t, err)
	assert.Contains(t, string(data), "[[components]]")

	// Second invocation refuses to overwrite.
	root.SetArgs([]string{"init", dir})
	assert.Error(t, root.Execute())
}
