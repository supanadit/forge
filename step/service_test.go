package step

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/step/mocks"
)

type fakeFetchCleaner struct{ called bool }

func (f *fakeFetchCleaner) ClearCache() error {
	f.called = true
	return nil
}

func TestService_ExecuteAndCleanup(t *testing.T) {
	ops := new(mocks.Operations)
	cleaner := new(mocks.Cleaner)
	fc := &fakeFetchCleaner{}

	st := domain.Step{Name: "build", Ops: []domain.Operation{{Raw: "echo hi"}}}
	ops.On("RunStep", mock.Anything, st.Ops, mock.Anything).Return("/src", "/opt/app", nil).Once()
	cleaner.On("Cleanup", mock.Anything, true).Return(nil).Once()

	svc := NewService(ops, cleaner, fc)
	res, err := svc.Execute(context.Background(), st, domain.StepContext{})
	require.NoError(t, err)
	assert.Equal(t, domain.StepStatusSuccess, res.Status)
	assert.Equal(t, "/src", res.SourceDir)
	assert.Equal(t, "/opt/app", res.Prefix)

	require.NoError(t, svc.Cleanup(context.Background(), domain.CleanupOptions{Verbose: true, NoCache: true}))
	assert.True(t, fc.called)
	ops.AssertExpectations(t)
	cleaner.AssertExpectations(t)
}

func TestService_CleanupSlimPrunesDocsAndStaticLibs(t *testing.T) {
	prefix := t.TempDir()
	docDir := filepath.Join(prefix, "share", "man", "man1")
	libDir := filepath.Join(prefix, "lib")
	require.NoError(t, os.MkdirAll(docDir, 0o755))
	require.NoError(t, os.MkdirAll(libDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(docDir, "app.1"), []byte("man"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(libDir, "libfoo.a"), []byte("ar"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(libDir, "libfoo.la"), []byte("la"), 0o644))
	keep := filepath.Join(libDir, "libfoo.so")
	require.NoError(t, os.WriteFile(keep, []byte("so"), 0o644))

	fc := &fakeFetchCleaner{}
	svc := NewService(nil, nil, fc)
	require.NoError(t, svc.Cleanup(context.Background(), domain.CleanupOptions{
		Slim:     true,
		Prefixes: []string{prefix},
	}))
	assert.True(t, fc.called)
	_, err := os.Stat(filepath.Join(prefix, "share", "man"))
	assert.True(t, os.IsNotExist(err))
	_, err = os.Stat(filepath.Join(libDir, "libfoo.a"))
	assert.True(t, os.IsNotExist(err))
	_, err = os.Stat(filepath.Join(libDir, "libfoo.la"))
	assert.True(t, os.IsNotExist(err))
	_, err = os.Stat(keep)
	assert.NoError(t, err)
}

func TestService_CleanupSlimRunsBeforePackageCleanup(t *testing.T) {
	prefix := t.TempDir()
	binDir := filepath.Join(prefix, "bin")
	require.NoError(t, os.MkdirAll(binDir, 0o755))
	elfFile := filepath.Join(binDir, "app")
	require.NoError(t, os.WriteFile(elfFile, []byte{0x7f, 'E', 'L', 'F', 0, 0, 0, 0}, 0o755))

	toolDir := t.TempDir()
	marker := filepath.Join(toolDir, "stripped")
	stripScript := "#!/bin/sh\ntouch " + marker + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(toolDir, "strip"), []byte(stripScript), 0o755))
	t.Setenv("PATH", toolDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	cleaner := new(mocks.Cleaner)
	stripRanBeforePkgCleanup := false
	cleaner.On("Cleanup", mock.Anything, false).Run(func(mock.Arguments) {
		_, err := os.Stat(marker)
		stripRanBeforePkgCleanup = (err == nil)
	}).Return(nil).Once()

	svc := NewService(nil, cleaner, &fakeFetchCleaner{})
	require.NoError(t, svc.Cleanup(context.Background(), domain.CleanupOptions{
		Slim:     true,
		Prefixes: []string{prefix},
	}))
	assert.True(t, stripRanBeforePkgCleanup, "slimPrefixes must strip binaries before package cleanup removes strip")
	cleaner.AssertExpectations(t)
}
