// Package packaging provides OS package-manager detection and execution for
// apt, dnf, yum, and apk.
package packaging

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/supanadit/forge/pkg/process"
)

// CleanupRequest configures the end-of-build package cleanup lifecycle.
type CleanupRequest struct {
	Build   []string
	Runtime []string
	Remove  []string
	Groups  []string
	Verbose bool
}

// Manager installs, verifies, and removes OS packages via a package manager.
type Manager interface {
	ID() string
	Install(ctx context.Context, pkgs []string, verbose bool) error
	InstallBuild(ctx context.Context, group string, pkgs []string, verbose bool) error
	Installed(pkg string) bool
	Cleanup(ctx context.Context, req CleanupRequest) error
}

// Detect resolves the package manager for the current OS: explicit override,
// then FORGE_PKG_MANAGER, then /etc/os-release (ID, then ID_LIKE tokens),
// and finally binary lookup on PATH.
func Detect(override string) (Manager, error) {
	if override != "" {
		return fromName(override)
	}
	if env := os.Getenv("FORGE_PKG_MANAGER"); env != "" {
		return fromName(env)
	}
	id, idLike := osReleaseInfo()
	if m, ok := fromOSRelease(id, idLike); ok {
		return m, nil
	}
	for _, candidate := range []struct {
		bin  string
		name string
	}{
		{"apt-get", "apt"},
		{"dnf", "dnf"},
		{"yum", "yum"},
		{"apk", "apk"},
	} {
		if _, err := exec.LookPath(candidate.bin); err == nil {
			return fromName(candidate.name)
		}
	}
	return nil, fmt.Errorf("no supported package manager found on this OS (apt/dnf/yum/apk)")
}

func fromName(name string) (Manager, error) {
	switch name {
	case "apt":
		return &Apt{}, nil
	case "dnf":
		return newDNF(), nil
	case "yum":
		return newYum(), nil
	case "apk":
		return &Apk{}, nil
	default:
		return nil, fmt.Errorf("unsupported package manager %q (apt/dnf/yum/apk)", name)
	}
}

func fromOSRelease(id, idLike string) (Manager, bool) {
	if m, ok := managerForDistroID(id); ok {
		return m, true
	}
	for _, tok := range strings.Fields(idLike) {
		if m, ok := managerForDistroID(tok); ok {
			return m, true
		}
	}
	return nil, false
}

func managerForDistroID(id string) (Manager, bool) {
	switch id {
	case "debian", "ubuntu":
		return &Apt{}, true
	case "alpine":
		return &Apk{}, true
	case "fedora", "rhel", "centos", "rocky", "almalinux", "ol":
		return newDNF(), true
	case "amzn":
		return newYum(), true
	default:
		return nil, false
	}
}

type runner struct {
	mu sync.Mutex
}

func (r *runner) run(ctx context.Context, verbose bool, cmd string, args ...string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if verbose {
		fmt.Printf("  $ %s %s\n", cmd, strings.Join(args, " "))
	}
	c := exec.Command(cmd, args...)
	out, err := process.Run(ctx, c, process.Spec{Verbose: verbose})
	if err != nil {
		return fmt.Errorf("%s %s: %w\n%s", cmd, strings.Join(args, " "), err, out)
	}
	return nil
}

func filterInstalled(pkgs []string, installed func(string) bool, verbose bool) []string {
	if len(pkgs) == 0 {
		return nil
	}
	result := make([]string, 0, len(pkgs))
	for _, pkg := range pkgs {
		if installed(pkg) {
			result = append(result, pkg)
		} else if verbose {
			fmt.Fprintf(os.Stderr, "warning: package %q not installed, skipping removal\n", pkg)
		}
	}
	return result
}
