package domain

// PackagesOp installs packages through the detected OS package manager.
type PackagesOp struct {
	Build       []string
	Runtime     []string
	Remove      []string
	Conditional []ConditionalApt
}

// ConditionalApt gates a package list behind a structured version condition.
type ConditionalApt struct {
	Category string
	When     VersionCondition
	Packages []string
}

// VersionCondition is a structured, deterministic version comparison.
type VersionCondition struct {
	Var string
	Gte string
	Lte string
	Gt  string
	Lt  string
	Eq  string
}
