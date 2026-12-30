package cli_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/internal/cli"
	"github.com/supanadit/forge/internal/cli/args"
	"github.com/supanadit/forge/internal/cli/mocks"
)

func TestSBOMHandler_WritesToFile(t *testing.T) {
	mockSvc := new(mocks.SBOMService)
	mockSvc.On("Generate", mock.Anything, "forge.toml", mock.MatchedBy(func(o domain.SBOMOptions) bool {
		return o.OutputPath == "out.cdx.json" && o.PkgManager == "apt"
	})).Return(domain.SBOMDocument{Components: []domain.SBOMComponent{{Name: "curl"}}}, nil).Once()

	var stdout bytes.Buffer
	root := args.NewRootCmd()
	root.SetOut(&stdout)
	cli.NewSBOMHandler(root, mockSvc)

	root.SetArgs([]string{"sbom", "-o", "out.cdx.json", "--pkg-manager", "apt", "forge.toml"})
	require.NoError(t, root.Execute())
	assert.Contains(t, stdout.String(), "Wrote CycloneDX 1.5 SBOM (1 components) to out.cdx.json")
	mockSvc.AssertExpectations(t)
}
