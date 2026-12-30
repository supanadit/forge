package checksum

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalize(t *testing.T) {
	const hex64 = "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2"
	const hex32 = "d41d8cd98f00b204e9800998ecf8427e"
	cases := map[string]string{
		hex64:                               hex64,
		"  " + hex64 + "  ":                 hex64,
		hex64 + "  postgresql-16.4.tar.gz":  hex64,
		hex64 + " *postgresql-16.4.tar.gz":  hex64,
		"sha256:" + hex64:                   hex64,
		"SHA256 (" + hex64 + ") = " + hex64: hex64,
		hex32 + "  file.tar.gz":             hex32,
		"":                                  "",
	}
	for in, want := range cases {
		assert.Equal(t, want, Normalize(in), "input %q", in)
	}
}

func TestValidateFormat(t *testing.T) {
	const hex64 = "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2"
	assert.NoError(t, ValidateFormat(hex64, "sha256"))
	assert.NoError(t, ValidateFormat(hex64, ""))
	assert.NoError(t, ValidateFormat(hex64+"  file.tar.gz", ""))
	assert.NoError(t, ValidateFormat("sha256:"+hex64, ""))
	assert.Error(t, ValidateFormat("deadbeef", ""))
	assert.Error(t, ValidateFormat("zzzz", "sha256"))
	assert.Error(t, ValidateFormat(hex64, "sha512"))
	assert.Error(t, ValidateFormat(hex64[:60], "sha256"))
}

func TestVerifyFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "data.txt")
	require.NoError(t, os.WriteFile(p, []byte("hello"), 0o644))
	assert.NoError(t, VerifyFile(p, "sha256", "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"))
	assert.NoError(t, VerifyFile(p, "md5", "5d41402abc4b2a76b9719d911017c592"))
	assert.Error(t, VerifyFile(p, "sha256", "deadbeef"))
}
