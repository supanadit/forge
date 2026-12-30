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

func TestBuildHandler_SuccessAndDryRun(t *testing.T) {
	mockSvc := new(mocks.BuildService)
	mockSvc.On("Build", mock.Anything, "forge.toml", mock.MatchedBy(func(o domain.BuildOptions) bool {
		return o.DryRun && o.FailFast
	})).Return(domain.BuildResult{
		Steps: []domain.StepResult{{Name: "install-deps", Status: domain.StepStatusPending}},
	}, nil).Once()

	var stdout bytes.Buffer
	root := args.NewRootCmd()
	root.SetOut(&stdout)
	cli.NewBuildHandler(root, mockSvc)
	root.SetArgs([]string{"build", "--dry-run", "forge.toml"})
	require.NoError(t, root.Execute())
	assert.Contains(t, stdout.String(), "Build complete")
	mockSvc.AssertExpectations(t)
}

func TestBuildHandler_FailureSuppressesSuccessBanner(t *testing.T) {
	mockSvc := new(mocks.BuildService)
	mockSvc.On("Build", mock.Anything, "bad.toml", mock.AnythingOfType("domain.BuildOptions")).
		Return(domain.BuildResult{
			Steps: []domain.StepResult{{Name: "step1", Status: domain.StepStatusFailed, Err: domain.ErrStepFailed}},
		}, domain.ErrStepFailed).Once()

	var stdout, stderr bytes.Buffer
	root := args.NewRootCmd()
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	cli.NewBuildHandler(root, mockSvc)
	root.SetArgs([]string{"build", "bad.toml"})
	err := root.Execute()
	assert.ErrorIs(t, err, domain.ErrStepFailed)
	assert.NotContains(t, stdout.String(), "Build complete")
	assert.Contains(t, stderr.String(), "Build failed")
	mockSvc.AssertExpectations(t)
}
