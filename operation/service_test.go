package operation

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/operation/mocks"
)

type stubFetcher struct{ dir string }

func (s stubFetcher) FetchArchive(context.Context, domain.ArchiveFetch) (string, error) {
	return s.dir, nil
}
func (s stubFetcher) FetchGit(context.Context, domain.GitFetch, bool) (string, error) {
	return s.dir, nil
}

type stubCompiler struct {
	gotCompile domain.CompileRequest
	gotInstall domain.InstallRequest
}

func (s *stubCompiler) Build(_ context.Context, req domain.CompileRequest) (domain.CompileResult, error) {
	s.gotCompile = req
	return domain.CompileResult{BuildDir: req.SourceDir + "/build", Strategy: domain.BuildStrategyMeson}, nil
}
func (s *stubCompiler) Install(_ context.Context, req domain.InstallRequest) error {
	s.gotInstall = req
	return nil
}

func TestRun_InterpolatesSourcePrefixAndPassesDetectedStrategyAndEnv(t *testing.T) {
	rt := new(mocks.Runtime)
	pk := new(mocks.PackageInstaller)
	comp := &stubCompiler{}

	svc := NewService(rt, pk, stubFetcher{dir: "/src"}, comp)
	sctx := domain.StepContext{
		Vars: map[string]string{"VER": "1.2"},
		Previous: map[string]domain.StepResult{
			"apr": {Prefix: "/opt/apr"},
		},
	}

	res, err := svc.Run(context.Background(), RunRequest{
		Ops: []domain.Operation{{SourceInstall: &domain.SourceInstall{
			Type:     "archive",
			URL:      "https://example.com/app-${VER}.tar.gz",
			Strategy: "detect",
			Prefix:   "/opt/app-${VER}",
			Flags:    []string{"--with-apr=${step:apr.prefix}"},
		}}},
		Context: sctx,
	})
	require.NoError(t, err)
	assert.Equal(t, "/src", res.SourceDir)
	assert.Equal(t, "/opt/app-1.2", res.Prefix)
	assert.Equal(t, "/opt/app-1.2", comp.gotCompile.Spec.Prefix)
	assert.Equal(t, []string{"--with-apr=/opt/apr"}, comp.gotCompile.Spec.Flags)
	assert.Equal(t, domain.BuildStrategyMeson, comp.gotInstall.Spec.Strategy)
	assert.NotEmpty(t, comp.gotInstall.Env)
}

func TestRun_InterpolatesUserAndFS(t *testing.T) {
	rt := new(mocks.Runtime)
	pk := new(mocks.PackageInstaller)
	rt.On("RunUser", mock.Anything, &domain.UserOp{Name: "appuser", Shell: "/bin/sh"}, false).Return(nil).Once()
	rt.On("RunFS", mock.Anything, mock.MatchedBy(func(r domain.ExecRequest) bool {
		return len(r.Op.Mkdir) == 1 && r.Op.Mkdir[0].Path == "/opt/appuser"
	})).Return(nil).Once()

	svc := NewService(rt, pk, stubFetcher{}, &stubCompiler{})
	_, err := svc.Run(context.Background(), RunRequest{
		Ops: []domain.Operation{
			{User: &domain.UserOp{Name: "${USER_NAME}", Shell: "/bin/sh"}},
			{Mkdir: []domain.MkdirOp{{Path: "/opt/${USER_NAME}"}}},
		},
		Context: domain.StepContext{Vars: map[string]string{"USER_NAME": "appuser"}},
	})
	require.NoError(t, err)
	rt.AssertExpectations(t)
}

func TestRun_IdempotentSourceAndBinarySkipWhenVerified(t *testing.T) {
	rt := new(mocks.Runtime)
	pk := new(mocks.PackageInstaller)
	comp := &stubCompiler{}

	rt.On("Verify", []domain.VerifyCheck{{File: "/opt/app/bin/app"}}).Return(nil).Once()
	rt.On("Verify", []domain.VerifyCheck{{File: "/usr/local/bin/tool"}}).Return(nil).Once()

	svc := NewService(rt, pk, stubFetcher{dir: "/should-not-fetch"}, comp)
	res, err := svc.Run(context.Background(), RunRequest{
		Ops: []domain.Operation{
			{SourceInstall: &domain.SourceInstall{
				Type:   "archive",
				URL:    "https://example.com/app.tar.gz",
				Prefix: "/opt/app",
				Verify: []domain.VerifyCheck{{File: "/opt/app/bin/app"}},
			}},
			{BinaryInstall: &domain.BinaryInstall{
				URL:  "https://example.com/tool.tar.gz",
				Copy: []domain.CopySpec{{From: "tool", To: "/usr/local/bin/tool"}},
			}},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "/opt/app", res.Prefix)
	assert.Empty(t, comp.gotCompile.SourceDir, "compiler must not run when verify already passes")
	rt.AssertExpectations(t)
}

func TestRun_InterpolatesExecWriteAndSourceBuildTarget(t *testing.T) {
	rt := new(mocks.Runtime)
	pk := new(mocks.PackageInstaller)
	comp := &stubCompiler{}

	rt.On("RunExec", mock.Anything, mock.MatchedBy(func(r domain.ExecRequest) bool {
		return r.Op.Exec != nil && r.Op.Exec.Cmd == "/sbin/ldconfig" && len(r.Op.Exec.Args) == 2 && r.Op.Exec.Args[1] == "/rootfs"
	})).Return(nil).Once()
	rt.On("RunFS", mock.Anything, mock.MatchedBy(func(r domain.ExecRequest) bool {
		return len(r.Op.Write) == 1 && r.Op.Write[0].Path == "/rootfs/etc/timezone" && r.Op.Write[0].Content == "UTC\n"
	})).Return(nil).Once()

	svc := NewService(rt, pk, stubFetcher{dir: "/src"}, comp)
	_, err := svc.Run(context.Background(), RunRequest{
		Ops: []domain.Operation{
			{Write: []domain.WriteOp{{Path: "${R}/etc/timezone", Content: "UTC\n"}}},
			{Exec: &domain.ExecOp{Cmd: "/sbin/ldconfig", Args: []string{"-r", "${R}"}}},
			{SourceInstall: &domain.SourceInstall{
				Type:            "archive",
				URL:             "https://example.com/openssl.tar.gz",
				Strategy:        "configure",
				ConfigureScript: "./Configure",
				BuildTarget:     "build_libs",
				Prefix:          "/opt/forge",
			}},
		},
		Context: domain.StepContext{Vars: map[string]string{"R": "/rootfs"}},
	})
	require.NoError(t, err)
	assert.Equal(t, "./Configure", comp.gotCompile.Spec.ConfigureScript)
	assert.Equal(t, "build_libs", comp.gotCompile.Spec.BuildTarget)
	rt.AssertExpectations(t)
}
