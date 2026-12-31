package validate

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/validate/mocks"
)

func newTestService(t *testing.T, m domain.Manifest, err error) *Service {
	t.Helper()
	reader := new(mocks.ManifestReader)
	reader.On("Load", mock.Anything, mock.Anything).Return(m, err)
	return NewService(reader)
}

func TestValidate_ValidManifest(t *testing.T) {
	svc := newTestService(t, domain.Manifest{
		Steps: []domain.Step{
			{Name: "deps", Ops: []domain.Operation{{Packages: &domain.PackagesOp{Runtime: []string{"curl"}}}}},
			{Name: "src", DependsOn: []string{"deps"}, Ops: []domain.Operation{{SourceInstall: &domain.SourceInstall{Type: "git", URL: "x"}}}},
		},
	}, nil)
	res, err := svc.Validate(context.Background(), "x")
	require.NoError(t, err)
	assert.Empty(t, res.Errors)
	assert.Equal(t, 2, res.StepCount)
}

func TestValidate_PackagesErrors(t *testing.T) {
	svc := newTestService(t, domain.Manifest{
		Steps: []domain.Step{
			{Name: "empty", Ops: []domain.Operation{{Packages: &domain.PackagesOp{}}}},
			{Name: "overlap", Ops: []domain.Operation{{Packages: &domain.PackagesOp{Build: []string{"curl"}, Runtime: []string{"curl"}}}}},
			{Name: "nested", Ops: []domain.Operation{{SourceInstall: &domain.SourceInstall{
				Type: "git", URL: "x",
				Before: []domain.Operation{{Packages: &domain.PackagesOp{}}},
			}}}},
		},
	}, nil)
	res, err := svc.Validate(context.Background(), "x")
	require.NoError(t, err)
	assert.Len(t, res.Errors, 3)
	assert.Contains(t, res.Errors[1], "both build and runtime")
}

func TestValidate_NoOpsAndGraphErrors(t *testing.T) {
	svc := newTestService(t, domain.Manifest{Steps: []domain.Step{{Name: "weird"}}}, nil)
	res, err := svc.Validate(context.Background(), "x")
	require.NoError(t, err)
	assert.Len(t, res.Errors, 1)

	cyc := newTestService(t, domain.Manifest{Steps: []domain.Step{
		{Name: "a", DependsOn: []string{"b"}, Ops: []domain.Operation{{Raw: "echo"}}},
		{Name: "b", DependsOn: []string{"a"}, Ops: []domain.Operation{{Raw: "echo"}}},
	}}, nil)
	res, err = cyc.Validate(context.Background(), "x")
	require.NoError(t, err)
	assert.Contains(t, res.Errors[0], "circular")

	unk := newTestService(t, domain.Manifest{Steps: []domain.Step{
		{Name: "a", DependsOn: []string{"ghost"}, Ops: []domain.Operation{{Raw: "echo"}}},
	}}, nil)
	res, err = unk.Validate(context.Background(), "x")
	require.NoError(t, err)
	assert.Contains(t, res.Errors[0], "unknown")
}

func TestValidate_ManifestLoadError(t *testing.T) {
	svc := newTestService(t, domain.Manifest{}, domain.ErrManifestNotFound)
	_, err := svc.Validate(context.Background(), "missing")
	assert.ErrorIs(t, err, domain.ErrManifestNotFound)
}

func TestValidate_SourceInstallChecksum(t *testing.T) {
	const hex64 = "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2"
	for _, tc := range []struct {
		cs, ct string
		ok     bool
	}{
		{hex64, "sha256", true},
		{hex64, "", true},
		{hex64 + "  file.tar.gz", "", true},
		{"sha256:" + hex64, "", true},
		{"${APR_SHA256}", "sha256", true},
		{"deadbeef", "", false},
		{"zzzz", "sha256", false},
		{hex64, "sha512", false},
		{hex64[:60], "sha256", false},
	} {
		svc := newTestService(t, domain.Manifest{Steps: []domain.Step{
			{Name: "src", Ops: []domain.Operation{{SourceInstall: &domain.SourceInstall{
				Type: "archive", URL: "x", Checksum: tc.cs, ChecksumType: tc.ct,
			}}}},
		}}, nil)
		res, err := svc.Validate(context.Background(), "x")
		require.NoError(t, err)
		if tc.ok {
			assert.Empty(t, res.Errors, "checksum %q type %q should be valid", tc.cs, tc.ct)
		} else {
			assert.NotEmpty(t, res.Errors, "checksum %q type %q should be invalid", tc.cs, tc.ct)
		}
	}
}

func TestValidateNoRaw(t *testing.T) {
	svc := newTestService(t, domain.Manifest{
		Steps: []domain.Step{
			{Name: "top", Ops: []domain.Operation{{Raw: "echo hi"}}},
			{Name: "nested", Ops: []domain.Operation{{SourceInstall: &domain.SourceInstall{
				Type:   "archive",
				URL:    "https://example.com/a.tar.gz",
				After:  []domain.Operation{{Raw: "make"}},
			}}}},
			{Name: "clean", Ops: []domain.Operation{{Write: []domain.WriteOp{{Path: "/tmp/a", Content: "ok"}}}}},
		},
	}, nil)
	res, err := svc.ValidateNoRaw(context.Background(), "x")
	require.NoError(t, err)
	assert.Len(t, res.Errors, 2)
	assert.Contains(t, res.Errors[0], "--no-raw")
	assert.Contains(t, res.Errors[1], "--no-raw")
}
