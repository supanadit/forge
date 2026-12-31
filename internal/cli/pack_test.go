package cli

import (
	"bytes"
	"context"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/domain"
)

type stubPackService struct {
	gotManifest string
	gotOpts     domain.PackOptions
}

func (s *stubPackService) Pack(_ context.Context, manifestPath string, opts domain.PackOptions) (domain.PackResult, error) {
	s.gotManifest = manifestPath
	s.gotOpts = opts
	return domain.PackResult{
		Name:    "openssl",
		Version: "3.0.22",
		RuntimeReceipt: domain.PackageReceipt{
			Name:     "openssl",
			Version:  "3.0.22",
			MinGLIBC: "2.34",
			Files:    []domain.ReceiptFile{{Path: "/opt/forge/lib/libssl.so.3"}},
		},
	}, nil
}

func TestPackHandler_Run(t *testing.T) {
	root := &cobra.Command{Use: "forge"}
	svc := &stubPackService{}
	NewPackHandler(root, svc)

	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"pack", "forge.toml", "--out", "/tmp/pkg", "--abi", "v1", "--dep", "zlib@1.3.1"})

	require.NoError(t, root.Execute())
	assert.Equal(t, "forge.toml", svc.gotManifest)
	assert.Equal(t, "/tmp/pkg", svc.gotOpts.OutDir)
	assert.Equal(t, "v1", svc.gotOpts.ABI)
	assert.Equal(t, []string{"zlib@1.3.1"}, svc.gotOpts.Deps)
	assert.Contains(t, out.String(), "Packed openssl@3.0.22")
	assert.Contains(t, out.String(), "min glibc 2.34")
}
