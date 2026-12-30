package build

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/build/mocks"
	"github.com/supanadit/forge/domain"
)

func TestBuild_SuccessExecutesInOrder(t *testing.T) {
	ctx := context.Background()
	src := new(mocks.ManifestSource)
	exec := new(mocks.StepExecutor)

	src.On("Load", mock.Anything, "simple").Return(domain.Manifest{
		Project: domain.Project{Name: "test"},
		Steps: []domain.Step{
			{Name: "one", Ops: []domain.Operation{{Raw: "echo 1"}}},
			{Name: "two", Ops: []domain.Operation{{Raw: "echo 2"}}},
			{Name: "three", DependsOn: []string{"one", "two"}, Ops: []domain.Operation{{Raw: "echo 3"}}},
		},
	}, nil)
	exec.On("Prune", "test", "", mock.Anything).Return(nil).Once()
	exec.On("Execute", mock.Anything, mock.AnythingOfType("domain.Step"), mock.AnythingOfType("domain.StepContext")).
		Return(domain.StepResult{Status: domain.StepStatusSuccess}, nil).Times(3)
	exec.On("Cleanup", mock.Anything, mock.AnythingOfType("domain.CleanupOptions")).Return(nil).Once()

	res, err := NewService(src, exec, nil).Build(ctx, "simple", domain.BuildOptions{})
	require.NoError(t, err)
	assert.Len(t, res.Steps, 3)
	for _, sr := range res.Steps {
		assert.Equal(t, domain.StepStatusSuccess, sr.Status)
	}
	src.AssertExpectations(t)
	exec.AssertExpectations(t)
}

func TestBuild_DryRunSkipsExecution(t *testing.T) {
	src := new(mocks.ManifestSource)
	exec := new(mocks.StepExecutor)
	src.On("Load", mock.Anything, "simple").Return(domain.Manifest{
		Steps: []domain.Step{
			{Name: "one", Ops: []domain.Operation{{Raw: "echo 1"}}},
			{Name: "two", Ops: []domain.Operation{{Raw: "echo 2"}}},
		},
	}, nil)

	res, err := NewService(src, exec, nil).Build(context.Background(), "simple", domain.BuildOptions{DryRun: true})
	require.NoError(t, err)
	assert.Len(t, res.Steps, 2)
	for _, sr := range res.Steps {
		assert.Equal(t, domain.StepStatusPending, sr.Status)
	}
	exec.AssertNotCalled(t, "Execute", mock.Anything, mock.Anything, mock.Anything)
}

func TestBuild_FailFast(t *testing.T) {
	src := new(mocks.ManifestSource)
	exec := new(mocks.StepExecutor)
	src.On("Load", mock.Anything, "chain").Return(domain.Manifest{
		Project: domain.Project{Name: "chain"},
		Steps: []domain.Step{
			{Name: "one", Ops: []domain.Operation{{Raw: "echo 1"}}},
			{Name: "two", DependsOn: []string{"one"}, Ops: []domain.Operation{{Raw: "echo 2"}}},
			{Name: "three", DependsOn: []string{"two"}, Ops: []domain.Operation{{Raw: "echo 3"}}},
		},
	}, nil)
	exec.On("Prune", "chain", "", mock.Anything).Return(nil).Once()
	exec.On("Execute", mock.Anything, mock.AnythingOfType("domain.Step"), mock.AnythingOfType("domain.StepContext")).
		Return(domain.StepResult{}, domain.ErrStepFailed).Once()

	_, err := NewService(src, exec, nil).Build(context.Background(), "chain", domain.BuildOptions{FailFast: true})
	require.ErrorIs(t, err, domain.ErrStepFailed)
	exec.AssertExpectations(t)
}

func TestBuild_NoFailFastRunsIndependentAndSkipsDependents(t *testing.T) {
	src := new(mocks.ManifestSource)
	exec := new(mocks.StepExecutor)
	src.On("Load", mock.Anything, "dag").Return(domain.Manifest{
		Project: domain.Project{Name: "dag"},
		Steps: []domain.Step{
			{Name: "bad", Ops: []domain.Operation{{Raw: "false"}}},
			{Name: "ok", Ops: []domain.Operation{{Raw: "true"}}},
			{Name: "child-of-bad", DependsOn: []string{"bad"}, Ops: []domain.Operation{{Raw: "true"}}},
		},
	}, nil)
	exec.On("Prune", "dag", "", mock.Anything).Return(nil).Once()
	exec.On("Execute", mock.Anything, mock.MatchedBy(func(s domain.Step) bool { return s.Name == "bad" }), mock.Anything).
		Return(domain.StepResult{}, domain.ErrStepFailed).Once()
	exec.On("Execute", mock.Anything, mock.MatchedBy(func(s domain.Step) bool { return s.Name == "ok" }), mock.Anything).
		Return(domain.StepResult{Name: "ok", Status: domain.StepStatusSuccess}, nil).Once()
	exec.On("Cleanup", mock.Anything, mock.Anything).Return(nil).Once()

	res, err := NewService(src, exec, nil).Build(context.Background(), "dag", domain.BuildOptions{FailFast: false})
	require.ErrorIs(t, err, domain.ErrStepFailed, "build must still report failure when FailFast is false")

	status := map[string]domain.StepStatus{}
	for _, sr := range res.Steps {
		status[sr.Name] = sr.Status
	}
	assert.Equal(t, domain.StepStatusFailed, status["bad"])
	assert.Equal(t, domain.StepStatusSuccess, status["ok"])
	assert.Equal(t, domain.StepStatusSkipped, status["child-of-bad"])
	exec.AssertExpectations(t)
}

type parallelExecutor struct {
	active atomic.Int32
	peak   atomic.Int32
}

func (p *parallelExecutor) Execute(_ context.Context, step domain.Step, _ domain.StepContext) (domain.StepResult, error) {
	cur := p.active.Add(1)
	for {
		old := p.peak.Load()
		if cur <= old || p.peak.CompareAndSwap(old, cur) {
			break
		}
	}
	time.Sleep(25 * time.Millisecond)
	p.active.Add(-1)
	return domain.StepResult{Name: step.Name, Status: domain.StepStatusSuccess}, nil
}

func (p *parallelExecutor) Prune(string, string, map[string]bool) error          { return nil }
func (p *parallelExecutor) Cleanup(context.Context, domain.CleanupOptions) error { return nil }

func TestBuild_RespectsParallelLimit(t *testing.T) {
	src := new(mocks.ManifestSource)
	src.On("Load", mock.Anything, "par").Return(domain.Manifest{
		Project: domain.Project{Name: "par"},
		Steps: []domain.Step{
			{Name: "a", Ops: []domain.Operation{{Raw: "1"}}},
			{Name: "b", Ops: []domain.Operation{{Raw: "2"}}},
			{Name: "c", Ops: []domain.Operation{{Raw: "3"}}},
			{Name: "d", Ops: []domain.Operation{{Raw: "4"}}},
		},
	}, nil)
	exec := &parallelExecutor{}
	_, err := NewService(src, exec, nil).Build(context.Background(), "par", domain.BuildOptions{Parallel: 2})
	require.NoError(t, err)
	assert.LessOrEqual(t, exec.peak.Load(), int32(2))
}
