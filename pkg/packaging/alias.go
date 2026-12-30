package packaging

import (
	"fmt"
	"os"
	"slices"
	"strings"
)

var aliases = map[string]map[string][]string{
	"build-essential": {
		"apt": {"build-essential"},
		"dnf": {"gcc", "gcc-c++", "make"},
		"yum": {"gcc", "gcc-c++", "make"},
		"apk": {"build-base"},
	},
	"pkg-config": {
		"apt": {"pkg-config"},
		"dnf": {"pkgconf-pkg-config"},
		"yum": {"pkgconfig"},
		"apk": {"pkgconf"},
	},
	"ca-certificates": {
		"apt": {"ca-certificates"},
		"dnf": {"ca-certificates"},
		"yum": {"ca-certificates"},
		"apk": {"ca-certificates"},
	},
}

// ResolveNames maps logical package names onto mgr's package names.
// Warnings are printed only when a mapping changes the package name.
func ResolveNames(mgr string, pkgs []string) []string {
	out := make([]string, 0, len(pkgs))
	for _, p := range pkgs {
		if mapped, ok := aliases[p]; ok {
			if names, ok := mapped[mgr]; ok {
				for _, n := range names {
					if !slices.Contains(out, n) {
						out = append(out, n)
					}
				}
				if len(names) != 1 || names[0] != p {
					fmt.Fprintf(os.Stderr, "warning: package %q mapped to %q for %s\n", p, strings.Join(names, ", "), mgr)
				}
				continue
			}
		}
		resolved := resolveSuffix(mgr, p)
		if !slices.Contains(out, resolved) {
			out = append(out, resolved)
		}
		if resolved != p {
			fmt.Fprintf(os.Stderr, "warning: package %q resolved to %q for %s\n", p, resolved, mgr)
		}
	}
	return out
}

func resolveSuffix(mgr, pkg string) string {
	switch mgr {
	case "dnf", "yum":
		if strings.HasSuffix(pkg, "-dev") {
			return strings.TrimSuffix(pkg, "-dev") + "-devel"
		}
	default:
		if strings.HasSuffix(pkg, "-devel") {
			return strings.TrimSuffix(pkg, "-devel") + "-dev"
		}
	}
	return pkg
}
