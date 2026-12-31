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

func TestOperationRunner_PureGoWriteSymlinkMoveCopyPruneAndExec(t *testing.T) {
	r := NewOperationRunner()
	dir := t.TempDir()
	ctx := context.Background()

	// Write (atomic + append)
	cfg := filepath.Join(dir, "etc", "app.conf")
	require.NoError(t, r.RunFS(ctx, domain.ExecRequest{
		Op: domain.Operation{
			Write: []domain.WriteOp{
				{Path: cfg, Content: "a=1\n", Mode: "0640"},
				{Path: cfg, Content: "b=2\n", Append: true},
			},
			Symlink: []domain.SymlinkOp{
				{Target: cfg, Link: filepath.Join(dir, "app.conf.link"), Force: true},
			},
		},
	}))
	data, err := os.ReadFile(cfg)
	require.NoError(t, err)
	assert.Equal(t, "a=1\nb=2\n", string(data))
	fi, err := os.Stat(cfg)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o640), fi.Mode().Perm())
	tgt, err := os.Readlink(filepath.Join(dir, "app.conf.link"))
	require.NoError(t, err)
	assert.Equal(t, cfg, tgt)

	// Recursive copy preserving symlinks + move + remove
	dstTree := filepath.Join(dir, "copy")
	require.NoError(t, r.RunFS(ctx, domain.ExecRequest{
		Op: domain.Operation{
			Copy: []domain.CopyOp{{From: filepath.Join(dir, "etc"), To: dstTree, Recursive: true, PreserveLinks: true}},
			Move: []domain.MoveOp{{From: filepath.Join(dstTree, "app.conf"), To: filepath.Join(dstTree, "moved.conf")}},
		},
	}))
	_, err = os.Stat(filepath.Join(dstTree, "moved.conf"))
	assert.NoError(t, err)

	// Prune docs/man/info and keep en* locales in one pass
	share := filepath.Join(dir, "share")
	for _, p := range []string{
		filepath.Join(share, "doc", "pkg", "README"),
		filepath.Join(share, "man", "man1", "app.1"),
		filepath.Join(share, "locale", "fr", "LC_MESSAGES"),
		filepath.Join(share, "locale", "en_US", "LC_MESSAGES"),
	} {
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte("x"), 0o644))
	}
	require.NoError(t, r.RunFS(ctx, domain.ExecRequest{
		Op: domain.Operation{
			Prune: &domain.PruneOp{Root: share, Dirs: []string{"doc", "man", "info"}},
		},
	}))
	_, err = os.Stat(filepath.Join(share, "doc"))
	assert.True(t, os.IsNotExist(err))
	_, err = os.Stat(filepath.Join(share, "man"))
	assert.True(t, os.IsNotExist(err))
	_, err = os.Stat(filepath.Join(share, "locale", "en_US", "LC_MESSAGES"))
	assert.NoError(t, err)

	require.NoError(t, r.RunFS(ctx, domain.ExecRequest{
		Op: domain.Operation{
			Prune: &domain.PruneOp{Root: filepath.Join(share, "locale"), Names: []string{"*"}, Keep: []string{"en*"}},
		},
	}))
	_, err = os.Stat(filepath.Join(share, "locale", "fr"))
	assert.True(t, os.IsNotExist(err))
	_, err = os.Stat(filepath.Join(share, "locale", "en_US"))
	assert.NoError(t, err)

	// Remove
	require.NoError(t, r.RunFS(ctx, domain.ExecRequest{
		Op: domain.Operation{Remove: []string{dstTree}},
	}))
	_, err = os.Stat(dstTree)
	assert.True(t, os.IsNotExist(err))

	// Exec (argv, no shell)
	require.NoError(t, r.RunExec(ctx, domain.ExecRequest{
		Op: domain.Operation{Exec: &domain.ExecOp{Cmd: "true"}},
	}))
}
