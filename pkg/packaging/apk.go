package packaging

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os/exec"
	"sort"
	"strings"
)

// Apk manages packages on Alpine Linux via apk.
type Apk struct{ runner }

// ID returns the manager name.
func (*Apk) ID() string { return "apk" }

// Install installs runtime packages.
func (m *Apk) Install(ctx context.Context, pkgs []string, verbose bool) error {
	if len(pkgs) == 0 {
		return nil
	}
	return m.run(ctx, verbose, "apk", append([]string{"add", "--no-cache"}, pkgs...)...)
}

// InstallBuild installs build packages under a virtual group so Cleanup can
// remove the exact group later.
func (m *Apk) InstallBuild(ctx context.Context, group string, pkgs []string, verbose bool) error {
	if len(pkgs) == 0 {
		return nil
	}
	return m.run(ctx, verbose, "apk", append([]string{"add", "--no-cache", "--virtual", group}, pkgs...)...)
}

// Installed reports whether pkg is installed.
func (m *Apk) Installed(pkg string) bool {
	return exec.Command("apk", "info", "-e", pkg).Run() == nil
}

// Cleanup removes each recorded virtual build group and any installed packages
// from req.Remove.
func (m *Apk) Cleanup(ctx context.Context, req CleanupRequest) error {
	groups := req.Groups
	if len(groups) == 0 && len(req.Build) > 0 {
		groups = []string{VirtualGroup(req.Build)}
	}
	for _, group := range groups {
		if err := m.run(ctx, req.Verbose, "apk", "del", "--purge", group); err != nil {
			return err
		}
	}
	installedRemove := filterInstalled(req.Remove, m.Installed, req.Verbose)
	if len(installedRemove) > 0 {
		if err := m.run(ctx, req.Verbose, "apk", append([]string{"del", "--purge"}, installedRemove...)...); err != nil {
			return err
		}
	}
	return nil
}

// VirtualGroup returns a deterministic virtual group name for a package set.
func VirtualGroup(pkgs []string) string {
	sorted := append([]string{}, pkgs...)
	sort.Strings(sorted)
	h := sha256.Sum256([]byte(strings.Join(sorted, "\x00")))
	return "forge-build-" + hex.EncodeToString(h[:8])
}
