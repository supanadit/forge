package posix

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/domain"
)

func TestOperationRunner_RawFSAndVerify(t *testing.T) {
	r := NewOperationRunner()
	dir := t.TempDir()
	target := filepath.Join(dir, "sub", "hello.txt")

	err := r.RunFS(context.Background(), domain.ExecRequest{
		Op: domain.Operation{
			Mkdir: []domain.MkdirOp{{Path: filepath.Dir(target), Mode: "0755"}},
			Touch: []string{target},
		},
	})
	require.NoError(t, err)
	require.NoError(t, r.RunFS(context.Background(), domain.ExecRequest{
		Op: domain.Operation{
			Chmod: []domain.ChmodOp{{Path: target, Mode: "0644"}},
		},
	}))
	require.NoError(t, r.Verify([]domain.VerifyCheck{{File: target}}))
	require.Error(t, r.Verify([]domain.VerifyCheck{{File: filepath.Join(dir, "missing")}}))

	dst := filepath.Join(dir, "copied.txt")
	require.NoError(t, r.CopyFile(target, dst, 0o600))
	fi, err := os.Stat(dst)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), fi.Mode().Perm())

	require.NoError(t, r.RunRaw(context.Background(), domain.ExecRequest{
		Op: domain.Operation{Raw: "echo ok"},
	}))
}
