// Package abi inspects ELF binaries and evaluates libc, ABI, symbol-version,
// architecture, and SONAME compatibility across glibc, musl, and static builds.
package abi

import (
	"fmt"
	"slices"
	"strings"

	"github.com/supanadit/forge/pkg/version"
)

const (
	// ModeStrict requires exact ABI equality (except static packages).
	ModeStrict = "strict"
	// ModeCompatible permits older compatible ABIs within the same libc family.
	ModeCompatible = "compatible"

	// LibcGLIBC identifies dynamically linked GNU libc binaries.
	LibcGLIBC = "glibc"
	// LibcMusl identifies dynamically linked musl libc binaries.
	LibcMusl = "musl"
	// LibcStatic identifies static / libc-free binaries (Go, Rust-musl, Zig -static).
	LibcStatic = "static"
	// LibcMixed flags a package containing incompatible libc families.
	LibcMixed = "mixed"
)

// Profile describes the libc and symbol-version ceiling of a target runtime.
type Profile struct {
	ABI           string
	Arch          string
	Libc          string
	LibcVersion   string
	MaxGLIBCXX    string
	MaxCXXABI     string
	Compiler      string
	CompatABIs    []string
	SystemSONAMEs []string
}

// Package summarizes the ABI metadata extracted from one package receipt.
type Package struct {
	Name           string
	Version        string
	Revision       string
	Arch           string
	ABI            string
	Libc           string
	MinGLIBC       string
	MinGLIBCBinary string
	MinGLIBCXX     string
	MinCXXABI      string
	Needed         []string
	Provides       []string
}

// Issue records a single compatibility violation found during Check.
type Issue struct {
	Kind      string
	Package   string
	Binary    string
	Required  string
	Available string
}

// String formats an issue for CLI and error output.
func (i Issue) String() string {
	loc := i.Package
	if i.Binary != "" {
		loc += " (" + i.Binary + ")"
	}
	return fmt.Sprintf("%s: %s (required %s, available %s)", i.Kind, loc, i.Required, i.Available)
}

// Report is the result of checking packages against a target Profile.
type Report struct {
	Target  Profile
	Checked int
	Issues  []Issue
}

// OK reports whether zero compatibility issues were detected.
func (r Report) OK() bool {
	return len(r.Issues) == 0
}

// Check verifies pkgs against target under mode ("strict" or "compatible").
// Complexity is O(P + L + N) over packages, provided SONAMEs, and NEEDED edges.
func Check(target Profile, pkgs []Package, mode string) Report {
	if mode == "" {
		mode = ModeStrict
	}
	report := Report{Target: target, Checked: len(pkgs)}
	if len(pkgs) == 0 {
		return report
	}

	compatSet := make(map[string]struct{}, len(target.CompatABIs)+1)
	if target.ABI != "" {
		compatSet[target.ABI] = struct{}{}
	}
	for _, a := range target.CompatABIs {
		if a != "" {
			compatSet[a] = struct{}{}
		}
	}

	sonames := make(map[string]struct{}, len(target.SystemSONAMEs))
	for _, s := range target.SystemSONAMEs {
		sonames[s] = struct{}{}
	}
	hasProvides := len(target.SystemSONAMEs) > 0
	seen := make(map[string]Package, len(pkgs))

	for _, p := range pkgs {
		if len(p.Provides) > 0 {
			hasProvides = true
			for _, s := range p.Provides {
				sonames[s] = struct{}{}
			}
		}
		if prev, dup := seen[p.Name]; dup && (prev.Version != p.Version || prev.Revision != p.Revision) {
			report.Issues = append(report.Issues, Issue{
				Kind:      "version_conflict",
				Package:   p.Name,
				Required:  formatVer(p.Version, p.Revision),
				Available: formatVer(prev.Version, prev.Revision),
			})
			continue
		}
		seen[p.Name] = p
	}

	targetLibc := strings.ToLower(strings.TrimSpace(target.Libc))
	for _, p := range pkgs {
		if p.Arch != "" && target.Arch != "" && p.Arch != target.Arch {
			report.Issues = append(report.Issues, Issue{
				Kind:      "arch_mismatch",
				Package:   p.Name,
				Required:  p.Arch,
				Available: target.Arch,
			})
		}

		pkgLibc := strings.ToLower(strings.TrimSpace(p.Libc))
		if pkgLibc == LibcStatic {
			continue
		}

		if pkgLibc == LibcMixed {
			report.Issues = append(report.Issues, Issue{
				Kind:      "libc_mismatch",
				Package:   p.Name,
				Required:  LibcMixed,
				Available: targetLibc,
			})
			continue
		}

		if pkgLibc != "" && targetLibc != "" && pkgLibc != targetLibc {
			report.Issues = append(report.Issues, Issue{
				Kind:      "libc_mismatch",
				Package:   p.Name,
				Required:  pkgLibc,
				Available: targetLibc,
			})
			continue
		}

		if target.ABI != "" && p.ABI != "" {
			if mode == ModeStrict && p.ABI != target.ABI {
				report.Issues = append(report.Issues, Issue{
					Kind:      "abi_mismatch",
					Package:   p.Name,
					Required:  p.ABI,
					Available: target.ABI,
				})
			} else if mode == ModeCompatible {
				if _, ok := compatSet[p.ABI]; !ok {
					report.Issues = append(report.Issues, Issue{
						Kind:      "abi_mismatch",
						Package:   p.Name,
						Required:  p.ABI,
						Available: strings.Join(append([]string{target.ABI}, target.CompatABIs...), ","),
					})
				}
			}
		}

		if (pkgLibc == LibcGLIBC || (pkgLibc == "" && targetLibc == LibcGLIBC)) &&
			p.MinGLIBC != "" && target.LibcVersion != "" &&
			version.Compare(p.MinGLIBC, target.LibcVersion) > 0 {
			report.Issues = append(report.Issues, Issue{
				Kind:      "glibc_too_new",
				Package:   p.Name,
				Binary:    p.MinGLIBCBinary,
				Required:  "GLIBC_" + p.MinGLIBC,
				Available: "GLIBC_" + target.LibcVersion,
			})
		}

		if p.MinGLIBCXX != "" && target.MaxGLIBCXX != "" {
			maxCXX := strings.TrimPrefix(target.MaxGLIBCXX, "GLIBCXX_")
			if version.Compare(p.MinGLIBCXX, maxCXX) > 0 {
				report.Issues = append(report.Issues, Issue{
					Kind:      "glibcxx_too_new",
					Package:   p.Name,
					Required:  "GLIBCXX_" + p.MinGLIBCXX,
					Available: "GLIBCXX_" + maxCXX,
				})
			}
		}

		if p.MinCXXABI != "" && target.MaxCXXABI != "" {
			maxABI := strings.TrimPrefix(target.MaxCXXABI, "CXXABI_")
			if version.Compare(p.MinCXXABI, maxABI) > 0 {
				report.Issues = append(report.Issues, Issue{
					Kind:      "cxxabi_too_new",
					Package:   p.Name,
					Required:  "CXXABI_" + p.MinCXXABI,
					Available: "CXXABI_" + maxABI,
				})
			}
		}

		if hasProvides {
			for _, need := range p.Needed {
				if isVirtualOrLoader(need) {
					continue
				}
				if _, ok := sonames[need]; !ok {
					report.Issues = append(report.Issues, Issue{
						Kind:      "missing_soname",
						Package:   p.Name,
						Required:  need,
						Available: "not provided",
					})
				}
			}
		}
	}

	slices.SortFunc(report.Issues, func(a, b Issue) int {
		if c := strings.Compare(a.Package, b.Package); c != 0 {
			return c
		}
		return strings.Compare(a.Kind, b.Kind)
	})
	return report
}

func maxVersion(cur, next string) string {
	if next == "" {
		return cur
	}
	if cur == "" || version.Compare(next, cur) > 0 {
		return next
	}
	return cur
}

func isVirtualOrLoader(soname string) bool {
	return soname == "linux-vdso.so.1" ||
		strings.HasPrefix(soname, "ld-linux") ||
		strings.HasPrefix(soname, "ld-musl-") ||
		strings.HasPrefix(soname, "libc.musl-")
}

func formatVer(ver, rev string) string {
	if rev == "" {
		return ver
	}
	return ver + "-" + rev
}
