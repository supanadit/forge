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

// PkgOp installs and removes forge OCI package images using receipts.
type PkgOp struct {
	Build   []string
	Runtime []string
	Remove  []string
}

// OCIInstallRequest carries inputs for pulling and unpacking OCI package images.
type OCIInstallRequest struct {
	Registry Registry
	Specs    []string
	Verbose  bool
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
