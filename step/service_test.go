package step

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/step/mocks"
)

type fakeFetchCleaner struct{ called bool }

func (f *fakeFetchCleaner) ClearCache() error {
	f.called = true
	return nil
}

func TestService_ExecuteAndCleanup(t *testing.T) {
	ops := new(mocks.Operations)
	cleaner := new(mocks.Cleaner)
	fc := &fakeFetchCleaner{}

	st := domain.Step{Name: "build", Ops: []domain.Operation{{Raw: "echo hi"}}}
	ops.On("RunStep", mock.Anything, st.Ops, mock.Anything).Return("/src", "/opt/app", nil).Once()
	cleaner.On("Cleanup", mock.Anything, true).Return(nil).Once()

	svc := NewService(ops, cleaner, fc)
	res, err := svc.Execute(context.Background(), st, domain.StepContext{})
	require.NoError(t, err)
	assert.Equal(t, domain.StepStatusSuccess, res.Status)
	assert.Equal(t, "/src", res.SourceDir)
	assert.Equal(t, "/opt/app", res.Prefix)

	require.NoError(t, svc.Cleanup(context.Background(), domain.CleanupOptions{Verbose: true, NoCache: true}))
	assert.True(t, fc.called)
	ops.AssertExpectations(t)
	cleaner.AssertExpectations(t)
}
