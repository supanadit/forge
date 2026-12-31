package pack

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/domain"
)

type stubManifestReader struct{ m domain.Manifest }

func (s stubManifestReader) Load(context.Context, string) (domain.Manifest, error) {
	return s.m, nil
}

type stubBuilder struct {
	gotOpts domain.BuildOptions
}

func (s *stubBuilder) Build(_ context.Context, _ string, opts domain.BuildOptions) (domain.BuildResult, error) {
	s.gotOpts = opts
	return domain.BuildResult{}, nil
}

type stubWriter struct {
	gotReq domain.PackWriteRequest
}

func (s *stubWriter) WritePackage(_ context.Context, req domain.PackWriteRequest) (domain.PackResult, error) {
	s.gotReq = req
	return domain.PackResult{
		Name:           req.Receipt.Name,
		Version:        req.Receipt.Version,
		RuntimeDir:     req.OutDir + "/runtime",
		DevDir:         req.OutDir + "/dev",
		RuntimeReceipt: req.Receipt,
	}, nil
}

func TestService_PackStagesAndResolvesMetadata(t *testing.T) {
	m := domain.Manifest{
		Project: domain.Project{Name: "libevent"},
		Vars:    map[string]string{"VERSION": "2.1.12"},
		Steps: []domain.Step{
			{
				Name: "libevent",
				Ops: []domain.Operation{{SourceInstall: &domain.SourceInstall{
					Type:    "archive",
					URL:     "https://github.com/libevent/libevent/releases/download/release-${VERSION}-stable/libevent-${VERSION}-stable.tar.gz",
					License: "BSD-3-Clause",
				}}},
			},
		},
	}

	b := &stubBuilder{}
	w := &stubWriter{}
	svc := NewService(stubManifestReader{m: m}, b, w)

	outDir := t.TempDir()
	res, err := svc.Pack(context.Background(), "forge.toml", domain.PackOptions{
		OutDir: outDir,
		Arch:   "amd64",
		ABI:    "v1",
		Deps:   []string{"openssl@3.0.22"},
	})
	require.NoError(t, err)
	assert.NotEmpty(t, b.gotOpts.DestDir)
	assert.False(t, b.gotOpts.Slim)
	assert.True(t, w.gotReq.SplitDev)
	assert.Equal(t, "libevent", res.Name)
	assert.Equal(t, "2.1.12-stable", res.Version)
	assert.Equal(t, "BSD-3-Clause", w.gotReq.Receipt.License)
	assert.Equal(t, "v1", w.gotReq.Receipt.ABI)
	assert.Equal(t, "pkg:github/libevent/libevent@2.1.12-stable", w.gotReq.Receipt.PURL)
	assert.Equal(t, []string{"openssl@3.0.22"}, w.gotReq.Receipt.Deps)
}
