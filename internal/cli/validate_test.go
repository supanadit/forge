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

func TestValidateHandler_ValidAndInvalid(t *testing.T) {
	mockSvc := new(mocks.ValidateService)
	mockSvc.On("Validate", mock.Anything, "ok.toml").Return(domain.ValidationResult{StepCount: 3, IncludeCount: 1}, nil).Once()
	mockSvc.On("Validate", mock.Anything, "bad.toml").Return(domain.ValidationResult{StepCount: 1, Errors: []string{"boom"}}, nil).Once()

	var stdout, stderr bytes.Buffer
	root := args.NewRootCmd()
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	cli.NewValidateHandler(root, mockSvc)

	root.SetArgs([]string{"validate", "ok.toml"})
	require.NoError(t, root.Execute())
	assert.Contains(t, stdout.String(), "Manifest valid")

	root.SetArgs([]string{"validate", "bad.toml"})
	err := root.Execute()
	assert.ErrorIs(t, err, domain.ErrInvalidManifest)
	mockSvc.AssertExpectations(t)
}
