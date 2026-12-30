package domain

// BuildOptions configure a build run.
type BuildOptions struct {
	Parallel     int
	DryRun       bool
	FailFast     bool
	Verbose      bool
	VarOverrides []string
	CacheDir     string
	NoCache      bool
	PkgManager   string
}

// CleanupOptions configure post-build cleanup.
type CleanupOptions struct {
	Verbose bool
	NoCache bool
}

// StepContext carries runtime state into a step executor.
type StepContext struct {
	Vars       map[string]string
	Previous   map[string]StepResult
	Verbose    bool
	Project    string
	CacheDir   string
	NoCache    bool
	PkgManager string
}
