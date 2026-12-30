package domain

// ValidationResult is the outcome of validating a manifest without running it.
type ValidationResult struct {
	StepCount    int
	IncludeCount int
	Errors       []string
	Warnings     []string
}
