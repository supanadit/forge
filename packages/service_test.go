package packages

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/pkg/packaging"
)

func TestCompareVersion(t *testing.T) {
	assert.True(t, CompareVersion("13.5", "17") < 0)
	assert.True(t, CompareVersion("17", "13.5") > 0)
	assert.Equal(t, 0, CompareVersion("13.5", "13.5"))
	assert.True(t, CompareVersion("v3.4.1", "3.4.0") > 0)
	assert.Equal(t, 0, CompareVersion("13.5", "13.5.0"))
}

func TestEvalCondition(t *testing.T) {
	assert.True(t, EvalCondition(domain.VersionCondition{Gte: "17"}, "18"))
	assert.False(t, EvalCondition(domain.VersionCondition{Gte: "17"}, "13.5"))
	assert.True(t, EvalCondition(domain.VersionCondition{Lt: "17"}, "13.5"))
	assert.False(t, EvalCondition(domain.VersionCondition{Eq: "17"}, "13.5"))
	assert.False(t, EvalCondition(domain.VersionCondition{}, "13.5"))
}

func TestInstall_NoMatchingConditionIsNoOp(t *testing.T) {
	svc := NewService()
	err := svc.Install(context.Background(), &domain.PackagesOp{
		Conditional: []domain.ConditionalApt{
			{Category: "runtime", When: domain.VersionCondition{Var: "PG", Gte: "17"}, Packages: []string{"bison"}},
		},
	}, domain.StepContext{Vars: map[string]string{"PG": "13.5"}})
	require.NoError(t, err)
	assert.NoError(t, svc.Cleanup(context.Background(), false))
}

type fakeManager struct {
	id      string
	cleaned packaging.CleanupRequest
}

func (f *fakeManager) ID() string                                                 { return f.id }
func (f *fakeManager) Install(context.Context, []string, bool) error              { return nil }
func (f *fakeManager) InstallBuild(context.Context, string, []string, bool) error { return nil }
func (f *fakeManager) Installed(string) bool                                      { return true }
func (f *fakeManager) Cleanup(_ context.Context, req packaging.CleanupRequest) error {
	f.cleaned = req
	return nil
}

func TestCleanup_PreservesMultipleVirtualGroups(t *testing.T) {
	fm := &fakeManager{id: "apk"}
	svc := NewService()
	svc.mgr = fm
	svc.mgrDone = true

	svc.record(pkgRecord{build: []string{"gcc"}, group: packaging.VirtualGroup([]string{"gcc"})})
	svc.record(pkgRecord{build: []string{"bison", "flex"}, group: packaging.VirtualGroup([]string{"bison", "flex"})})

	require.NoError(t, svc.Cleanup(context.Background(), false))
	assert.Equal(t, []string{
		packaging.VirtualGroup([]string{"gcc"}),
		packaging.VirtualGroup([]string{"bison", "flex"}),
	}, fm.cleaned.Groups)
}

type fakeOCI struct {
	installed []string
	removed   []string
}

func (f *fakeOCI) Install(_ context.Context, req domain.OCIInstallRequest) ([]string, error) {
	var out []string
	for _, s := range req.Specs {
		f.installed = append(f.installed, s)
		out = append(out, s)
	}
	return out, nil
}

func (f *fakeOCI) Remove(_ context.Context, names []string, _ string, _ bool) error {
	f.removed = append(f.removed, names...)
	return nil
}

func TestInstallOCI_CleanupRemovesBuildOnly(t *testing.T) {
	fo := &fakeOCI{}
	svc := NewService()
	svc.SetOCIInstaller(fo)

	err := svc.InstallOCI(context.Background(), &domain.PkgOp{
		Build:   []string{"openssl-dev", "openssl"},
		Runtime: []string{"openssl"},
	}, domain.StepContext{Registry: domain.Registry{URL: "oci://example.com/pkg", ABI: "v1"}})
	require.NoError(t, err)
	require.NoError(t, svc.Cleanup(context.Background(), false))
	assert.Equal(t, []string{"openssl-dev"}, fo.removed)
}
