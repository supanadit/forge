package disk

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/pkg/abi"
)

func TestPackRepository_SplitRuntimeDevAndReadReceipts(t *testing.T) {
	stage := t.TempDir()
	outDir := t.TempDir()

	// Runtime files
	libDir := filepath.Join(stage, "opt", "forge", "lib")
	incDir := filepath.Join(stage, "opt", "forge", "include")
	pcDir := filepath.Join(libDir, "pkgconfig")
	docDir := filepath.Join(stage, "opt", "forge", "share", "doc", "demo")
	for _, d := range []string{libDir, incDir, pcDir, docDir} {
		require.NoError(t, os.MkdirAll(d, 0o755))
	}
	require.NoError(t, os.WriteFile(filepath.Join(libDir, "libdemo.so.1.0"), []byte("shared-lib"), 0o755))
	require.NoError(t, os.Symlink("libdemo.so.1.0", filepath.Join(libDir, "libdemo.so.1")))
	require.NoError(t, os.Symlink("libdemo.so.1", filepath.Join(libDir, "libdemo.so")))

	// Dev files
	require.NoError(t, os.WriteFile(filepath.Join(incDir, "demo.h"), []byte("#define DEMO 1\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(libDir, "libdemo.a"), []byte("archive"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(pcDir, "demo.pc"), []byte("Name: demo\n"), 0o644))

	// Pruned doc file
	require.NoError(t, os.WriteFile(filepath.Join(docDir, "README"), []byte("doc"), 0o644))

	res, err := NewPackRepository().WritePackage(context.Background(), domain.PackWriteRequest{
		StageDir: stage,
		OutDir:   outDir,
		SplitDev: true,
		Receipt: domain.PackageReceipt{
			Name:    "demo",
			Version: "1.0.0",
			Arch:    "amd64",
			ABI:     "v1",
			License: "MIT",
			Origin:  "forge-source",
			PURL:    "pkg:generic/demo@1.0.0",
		},
	})
	require.NoError(t, err)

	// Runtime has versioned libs only; no headers, static libs, unversioned .so symlink, or docs.
	_, err = os.Stat(filepath.Join(res.RuntimeDir, "opt", "forge", "lib", "libdemo.so.1.0"))
	assert.NoError(t, err)
	_, err = os.Lstat(filepath.Join(res.RuntimeDir, "opt", "forge", "lib", "libdemo.so.1"))
	assert.NoError(t, err)
	_, err = os.Lstat(filepath.Join(res.RuntimeDir, "opt", "forge", "lib", "libdemo.so"))
	assert.True(t, os.IsNotExist(err))
	_, err = os.Stat(filepath.Join(res.RuntimeDir, "opt", "forge", "include", "demo.h"))
	assert.True(t, os.IsNotExist(err))
	_, err = os.Stat(filepath.Join(res.RuntimeDir, "opt", "forge", "share", "doc"))
	assert.True(t, os.IsNotExist(err))

	// Dev has headers, .a, .pc, and unversioned .so symlink.
	require.NotNil(t, res.DevReceipt)
	_, err = os.Stat(filepath.Join(res.DevDir, "opt", "forge", "include", "demo.h"))
	assert.NoError(t, err)
	_, err = os.Stat(filepath.Join(res.DevDir, "opt", "forge", "lib", "libdemo.a"))
	assert.NoError(t, err)
	_, err = os.Stat(filepath.Join(res.DevDir, "opt", "forge", "lib", "pkgconfig", "demo.pc"))
	assert.NoError(t, err)
	_, err = os.Lstat(filepath.Join(res.DevDir, "opt", "forge", "lib", "libdemo.so"))
	assert.NoError(t, err)

	// Receipt round-trips through SBOMRepository.ReadReceipts.
	recs, err := NewSBOMRepository().ReadReceipts(filepath.Join(res.RuntimeDir, "var", "lib", "forge", "installed"))
	require.NoError(t, err)
	require.Len(t, recs, 1)
	assert.Equal(t, "demo", recs[0].Name)
	assert.Equal(t, "1.0.0", recs[0].Version)
	assert.Equal(t, "MIT", recs[0].License)
	assert.Len(t, recs[0].Files, 2)
}

func TestInspectELF_RealBinary(t *testing.T) {
	// Inspect the current Go test executable itself (guaranteed ELF on Linux).
	exe, err := os.Executable()
	require.NoError(t, err)
	assert.True(t, isELFFile(exe))
	info, err := abi.DetectELF(exe)
	require.NoError(t, err)
	assert.NotEmpty(t, info.Arch)
	assert.NotEmpty(t, info.Libc)
}
