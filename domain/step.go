package domain

// Step is a single component: an ordered list of operations.
type Step struct {
	Name      string
	DependsOn []string
	Ops       []Operation
}
