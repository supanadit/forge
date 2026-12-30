package domain

// ExecutionPlan is the topologically sorted execution order of steps.
type ExecutionPlan struct {
	// Levels are groups of step names that may run in parallel.
	Levels [][]string
	// Order is the flattened topological order of step names.
	Order []string
}
