package cache

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/domain"
)

type memStore struct {
	entries  map[string]domain.CacheEntry
	restored int
	savedArt int
}

func newMemStore() *memStore { return &memStore{entries: map[string]domain.CacheEntry{}} }

func (m *memStore) k(ref domain.CacheRef) string {
	return ref.Dir + "|" + ref.Project + "|" + ref.Name + "|" + ref.Key
}

func (m *memStore) Lookup(ref domain.CacheRef) (domain.CacheEntry, bool) {
	e, ok := m.entries[m.k(ref)]
	return e, ok
}

func (m *memStore) Save(ref domain.CacheRef, e domain.CacheEntry) error {
	m.entries[m.k(ref)] = e
	return nil
}

func (m *memStore) Prune(string, string, map[string]bool) error { return nil }
func (m *memStore) List(string, string) ([]string, error)       { return nil, nil }
func (m *memStore) SaveArtifact(context.Context, domain.CacheRef, []string) error {
	m.savedArt++
	return nil
}
func (m *memStore) RestoreArtifact(context.Context, domain.CacheRef) error {
	m.restored++
	return nil
}

type fakeRunner struct {
	calls   int
	outputs []string
}

func (f *fakeRunner) Execute(_ context.Context, step domain.Step, _ domain.StepContext) (domain.StepResult, error) {
	f.calls++
	return domain.StepResult{Name: step.Name, Status: domain.StepStatusSuccess, Outputs: f.outputs}, nil
}

func (f *fakeRunner) Cleanup(context.Context, domain.CleanupOptions) error { return nil }

func TestCachedExecutor_HitSkipsInner(t *testing.T) {
	target := filepath.Join(t.TempDir(), "out.bin")
	require.NoError(t, os.WriteFile(target, []byte("ok"), 0o644))

	store := newMemStore()
	inner := &fakeRunner{outputs: []string{target}}
	ce := NewCachedExecutor(inner, NewService(store, nil))

	step := domain.Step{Name: "mk", Ops: []domain.Operation{{Raw: "touch " + target}}}
	sctx := domain.StepContext{Project: "proj"}

	res1, err := ce.Execute(context.Background(), step, sctx)
	require.NoError(t, err)
	assert.Equal(t, domain.StepStatusSuccess, res1.Status)
	assert.Equal(t, 1, inner.calls)

	res2, err := ce.Execute(context.Background(), step, sctx)
	require.NoError(t, err)
	assert.Equal(t, domain.StepStatusCached, res2.Status)
	assert.Equal(t, 1, inner.calls, "cache hit must skip re-execution")
}

func TestComputeKey_IncludesConditionVarsAndUserFlags(t *testing.T) {
	step := domain.Step{
		Name: "deps",
		Ops: []domain.Operation{{Packages: &domain.PackagesOp{
			Build: []string{"bison"},
			Conditional: []domain.ConditionalApt{{
				Category: "build",
				When:     domain.VersionCondition{Var: "PG_VER", Gte: "17"},
				Packages: []string{"bison"},
			}},
		}}},
	}
	k1 := ComputeKey(step, map[string]string{"PG_VER": "16"}, nil)
	k2 := ComputeKey(step, map[string]string{"PG_VER": "17"}, nil)
	require.NotEqual(t, k1, k2, "changing bare conditional var must invalidate cache key")

	u1 := domain.Step{Name: "u", Ops: []domain.Operation{{User: &domain.UserOp{Name: "app", Shell: "/bin/sh"}}}}
	u2 := domain.Step{Name: "u", Ops: []domain.Operation{{User: &domain.UserOp{Name: "app", Shell: "/bin/bash"}}}}
	require.NotEqual(t, ComputeKey(u1, nil, nil), ComputeKey(u2, nil, nil), "changing user shell must invalidate cache key")
}

type fakeChecker struct{ installed map[string]bool }

func (f *fakeChecker) Installed(pkg string) bool { return f.installed[pkg] }

func TestVerify_PackagesChecksRuntimeOnlyAndAllOps(t *testing.T) {
	checker := &fakeChecker{installed: map[string]bool{"curl": true}}
	step := domain.Step{
		Ops: []domain.Operation{{Packages: &domain.PackagesOp{
			Build:   []string{"build-essential"}, // removed after build
			Runtime: []string{"curl"},
		}}},
	}
	assert.False(t, Verify(step, domain.CacheEntry{}, domain.StepContext{}, nil))
	assert.True(t, Verify(step, domain.CacheEntry{}, domain.StepContext{}, checker), "removed build packages must not cause perpetual miss")

	dir := t.TempDir()
	existing := filepath.Join(dir, "a")
	require.NoError(t, os.WriteFile(existing, []byte("x"), 0o644))
	multi := domain.Step{
		Ops: []domain.Operation{
			{BinaryInstall: &domain.BinaryInstall{Copy: []domain.CopySpec{{To: existing}}}},
			{BinaryInstall: &domain.BinaryInstall{Copy: []domain.CopySpec{{To: filepath.Join(dir, "missing")}}}},
		},
	}
	assert.False(t, Verify(multi, domain.CacheEntry{}, domain.StepContext{}, nil), "all install ops must verify")
}
