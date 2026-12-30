package packaging

import "sync"

// Checker is a lazy package-status checker backed by the detected manager.
// It resolves aliases before checking installed status.
type Checker struct {
	override string
	once     sync.Once
	mgr      Manager
	err      error
}

// NewChecker creates a checker that resolves the manager on first use.
func NewChecker() *Checker {
	return &Checker{}
}

// NewCheckerFor creates a checker bound to an explicit package manager name.
func NewCheckerFor(override string) *Checker {
	return &Checker{override: override}
}

// Installed reports whether pkg (or its resolved distro alias) is installed.
func (c *Checker) Installed(pkg string) bool {
	c.once.Do(func() {
		c.mgr, c.err = Detect(c.override)
	})
	if c.err != nil || c.mgr == nil {
		return false
	}
	resolved := ResolveNames(c.mgr.ID(), []string{pkg})
	for _, name := range resolved {
		if !c.mgr.Installed(name) {
			return false
		}
	}
	return len(resolved) > 0
}
