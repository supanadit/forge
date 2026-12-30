package packaging

import (
	"context"
	"os/exec"
	"strings"
)

type rpm struct {
	runner
	bin string
}

// DNF manages packages via dnf.
type DNF struct{ rpm }

// Yum manages packages via yum.
type Yum struct{ rpm }

func newDNF() *DNF { return &DNF{rpm{bin: "dnf"}} }
func newYum() *Yum { return &Yum{rpm{bin: "yum"}} }

// ID returns the manager name.
func (m *DNF) ID() string { return "dnf" }

// ID returns the manager name.
func (m *Yum) ID() string { return "yum" }

// Install installs runtime packages.
func (m *rpm) Install(ctx context.Context, pkgs []string, verbose bool) error {
	if len(pkgs) == 0 {
		return nil
	}
	return m.run(ctx, verbose, m.bin, append([]string{"install", "-y"}, pkgs...)...)
}

// InstallBuild installs build packages.
func (m *rpm) InstallBuild(ctx context.Context, _ string, pkgs []string, verbose bool) error {
	return m.Install(ctx, pkgs, verbose)
}

// Installed reports whether pkg is installed via the RPM database or manager.
func (m *rpm) Installed(pkg string) bool {
	if err := exec.Command("rpm", "-q", pkg).Run(); err == nil {
		return true
	}
	out, err := exec.Command(m.bin, "list", "--installed", pkg).CombinedOutput()
	if err != nil {
		return false
	}
	return hasRPMListEntry(string(out), pkg)
}

func hasRPMListEntry(output, pkg string) bool {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		name := fields[0]
		if dot := strings.IndexByte(name, '.'); dot >= 0 {
			name = name[:dot]
		}
		if name == pkg {
			return true
		}
	}
	return false
}

// Cleanup removes build packages, autoremoves orphans, cleans caches, and
// removes installed user-specified packages.
func (m *rpm) Cleanup(ctx context.Context, req CleanupRequest) error {
	if len(req.Build) > 0 {
		if err := m.run(ctx, req.Verbose, m.bin, append([]string{"remove", "-y"}, req.Build...)...); err != nil {
			return err
		}
	}
	if err := m.run(ctx, req.Verbose, m.bin, "autoremove", "-y"); err != nil {
		return err
	}
	if err := m.run(ctx, req.Verbose, m.bin, "clean", "all"); err != nil {
		return err
	}
	installedRemove := filterInstalled(req.Remove, m.Installed, req.Verbose)
	if len(installedRemove) > 0 {
		if err := m.run(ctx, req.Verbose, m.bin, append([]string{"remove", "-y"}, installedRemove...)...); err != nil {
			return err
		}
	}
	return nil
}
