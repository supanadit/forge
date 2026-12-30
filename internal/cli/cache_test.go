package cli_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/internal/cli"
	"github.com/supanadit/forge/internal/cli/args"
	"github.com/supanadit/forge/internal/cli/mocks"
)

func TestCacheHandler_CleanAndList(t *testing.T) {
	mockSvc := new(mocks.CacheCleaner)
	mockSvc.On("Prune", "demo", map[string]bool(nil)).Return(nil).Once()
	mockSvc.On("List", "demo").Return([]string{"/cache/demo/step.k.json"}, nil).Once()

	var stdout bytes.Buffer
	root := args.NewRootCmd()
	root.SetOut(&stdout)
	cli.NewCacheHandler(root, mockSvc)

	root.SetArgs([]string{"cache", "clean", "--project", "demo"})
	require.NoError(t, root.Execute())
	assert.Contains(t, stdout.String(), "Removed cache entries")

	stdout.Reset()
	root.SetArgs([]string{"cache", "list", "--project", "demo"})
	require.NoError(t, root.Execute())
	assert.Contains(t, stdout.String(), "/cache/demo/step.k.json")
	mockSvc.AssertExpectations(t)
}
