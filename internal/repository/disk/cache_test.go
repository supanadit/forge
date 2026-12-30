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

func TestCacheStore_SaveLookupPruneAndArtifacts(t *testing.T) {
	store, err := NewCacheStore(t.TempDir())
	require.NoError(t, err)

	srcFile := filepath.Join(t.TempDir(), "sample.txt")
	require.NoError(t, os.WriteFile(srcFile, []byte("hello"), 0o644))

	keep := domain.CacheRef{Project: "proj", Name: "keep", Key: "k1"}
	gone := domain.CacheRef{Project: "proj", Name: "gone", Key: "k2"}

	require.NoError(t, store.Save(keep, domain.CacheEntry{Prefix: "/opt/keep"}))
	require.NoError(t, store.SaveArtifact(context.Background(), keep, []string{srcFile}))
	require.NoError(t, store.Save(gone, domain.CacheEntry{}))
	require.NoError(t, store.SaveArtifact(context.Background(), gone, []string{srcFile}))

	got, ok := store.Lookup(keep)
	require.True(t, ok)
	assert.Equal(t, "/opt/keep", got.Prefix)

	entries, err := store.List("", "proj")
	require.NoError(t, err)
	assert.Len(t, entries, 2)

	require.NoError(t, store.Prune("", "proj", map[string]bool{"keep": true}))
	_, ok = store.Lookup(keep)
	assert.True(t, ok)
	_, ok = store.Lookup(gone)
	assert.False(t, ok)
	_, err = os.Stat(store.ArtifactPath(keep))
	assert.NoError(t, err)
	_, err = os.Stat(store.ArtifactPath(gone))
	assert.True(t, os.IsNotExist(err))

	require.NoError(t, store.Prune("", "proj", nil))
	_, err = os.Stat(store.ArtifactPath(keep))
	assert.True(t, os.IsNotExist(err))
}
