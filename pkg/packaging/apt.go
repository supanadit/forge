package packaging

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Apt manages packages on Debian/Ubuntu via apt-get.
type Apt struct{ runner }

// ID returns the manager name.
func (*Apt) ID() string { return "apt" }

// Install installs runtime packages.
func (m *Apt) Install(ctx context.Context, pkgs []string, verbose bool) error {
	if len(pkgs) == 0 {
		return nil
	}
	return m.run(ctx, verbose, "apt-get", append([]string{"install", "-y"}, pkgs...)...)
}

// InstallBuild installs build packages.
func (m *Apt) InstallBuild(ctx context.Context, _ string, pkgs []string, verbose bool) error {
	return m.Install(ctx, pkgs, verbose)
}

// Installed reports whether pkg is installed via dpkg's package database.
func (m *Apt) Installed(pkg string) bool {
	out, err := exec.Command("dpkg", "-s", pkg).CombinedOutput()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "Status: install ok installed")
}

// Cleanup reinstalls runtime packages, removes build packages, autoremoves
// orphaned dependencies, cleans apt caches, and removes non-essential
// user-specified packages.
func (m *Apt) Cleanup(ctx context.Context, req CleanupRequest) error {
	if len(req.Runtime) > 0 {
		if err := m.Install(ctx, req.Runtime, req.Verbose); err != nil {
			return err
		}
	}
	if len(req.Build) > 0 {
		if err := m.run(ctx, req.Verbose, "apt-get", append([]string{"remove", "-y"}, req.Build...)...); err != nil {
			return err
		}
	}
	if err := m.run(ctx, req.Verbose, "apt-get", "autoremove", "--purge", "-y"); err != nil {
		return err
	}
	if err := m.run(ctx, req.Verbose, "apt-get", "clean"); err != nil {
		return err
	}
	for _, p := range []string{"/var/lib/apt/lists", "/var/cache/apt/archives"} {
		if err := os.RemoveAll(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	removable := filterRemovable(req.Remove, m.Installed, isEssentialPkg, req.Verbose)
	if len(removable) > 0 {
		if err := m.run(ctx, req.Verbose, "apt-get", append([]string{"remove", "-y"}, removable...)...); err != nil {
			return err
		}
	}
	return nil
}

func filterRemovable(pkgs []string, installed, essential func(string) bool, verbose bool) []string {
	installedPkgs := filterInstalled(pkgs, installed, verbose)
	var removable []string
	for _, pkg := range installedPkgs {
		if essential(pkg) {
			if verbose {
				fmt.Fprintf(os.Stderr, "warning: package %q is essential, skipping removal\n", pkg)
			}
			continue
		}
		removable = append(removable, pkg)
	}
	return removable
}

func isEssentialPkg(pkg string) bool {
	out, err := exec.Command("dpkg", "-s", pkg).CombinedOutput()
	if err != nil {
		return false
	}
	return isEssentialControl(string(out))
}

func isEssentialControl(status string) bool {
	for _, line := range strings.Split(status, "\n") {
		if strings.HasPrefix(line, "Priority:") && strings.TrimSpace(strings.TrimPrefix(line, "Priority:")) == "required" {
			return true
		}
		if strings.HasPrefix(line, "Essential:") && strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(line, "Essential:")), "yes") {
			return true
		}
		if strings.HasPrefix(line, "Protected:") && strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(line, "Protected:")), "yes") {
			return true
		}
	}
	return false
}
