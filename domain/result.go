package domain

import "time"

// StepStatus enumerates the execution status of a build step.
type StepStatus string

const (
	StepStatusPending StepStatus = "pending"
	StepStatusRunning StepStatus = "running"
	StepStatusSuccess StepStatus = "success"
	StepStatusFailed  StepStatus = "failed"
	StepStatusSkipped StepStatus = "skipped"
	StepStatusCached  StepStatus = "cached"
)

// StepResult captures the outcome of executing one step.
type StepResult struct {
	Name      string
	Status    StepStatus
	Duration  time.Duration
	Err       error
	SourceDir string
	Prefix    string
	Outputs   []string
	CacheKey  string
}

// BuildResult is the aggregate outcome of building a manifest.
type BuildResult struct {
	Steps         []StepResult
	TotalDuration time.Duration
}
