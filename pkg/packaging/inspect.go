package packaging

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// PackageInfo holds installed metadata for an OS package, used to enrich SBOMs.
type PackageInfo struct {
	Name     string
	Version  string
	License  string
	PURLType string // "deb", "apk", "rpm"
	Distro   string // e.g. "debian", "ubuntu", "alpine", "fedora"
}

// Inspect queries the detected OS package manager for installed version and
// license metadata for pkg. Best-effort: returns false if unavailable.
func Inspect(mgrID, pkg string) (PackageInfo, bool) {
	distro, _ := osReleaseInfo()
	switch mgrID {
	case "apt":
		if distro == "" {
			distro = "debian"
		}
		return inspectApt(distro, pkg)
	case "apk":
		if distro == "" {
			distro = "alpine"
		}
		return inspectApk(distro, pkg)
	case "dnf", "yum":
		if distro == "" {
			distro = "redhat"
		}
		return inspectRPM(distro, pkg)
	default:
		return PackageInfo{}, false
	}
}

func inspectApt(distro, pkg string) (PackageInfo, bool) {
	out, err := exec.Command("dpkg-query", "-W", "-f=${Status}\t${Version}\n", pkg).Output()
	if err != nil {
		return PackageInfo{}, false
	}
	status, ver, ok := strings.Cut(strings.TrimSpace(string(out)), "\t")
	if !ok || !strings.Contains(status, "install ok installed") {
		return PackageInfo{}, false
	}
	return PackageInfo{
		Name:     pkg,
		Version:  strings.TrimSpace(ver),
		License:  detectDebianLicense(pkg),
		PURLType: "deb",
		Distro:   distro,
	}, true
}

func detectDebianLicense(pkg string) string {
	data, err := os.ReadFile(filepath.Join("/usr/share/doc", pkg, "copyright"))
	if err != nil {
		return ""
	}
	return parseDebianCopyrightLicense(string(data))
}

func parseDebianCopyrightLicense(content string) string {
	for _, line := range strings.Split(content, "\n") {
		if after, ok := strings.CutPrefix(line, "License:"); ok {
			val := strings.TrimSpace(after)
			if val != "" && !strings.Contains(val, " ") {
				return val
			}
			if val != "" {
				return val
			}
		}
	}
	return ""
}

func inspectApk(distro, pkg string) (PackageInfo, bool) {
	out, err := exec.Command("apk", "info", "-v", pkg).Output()
	if err != nil {
		return PackageInfo{}, false
	}
	line := strings.TrimSpace(string(out))
	ver := strings.TrimPrefix(line, pkg+"-")
	if ver == line {
		ver = ""
	}
	var lic string
	if lout, err := exec.Command("apk", "info", "--license", pkg).Output(); err == nil {
		lines := strings.Split(strings.TrimSpace(string(lout)), "\n")
		if len(lines) >= 2 {
			lic = strings.TrimSpace(lines[1])
		}
	}
	return PackageInfo{
		Name:     pkg,
		Version:  ver,
		License:  lic,
		PURLType: "apk",
		Distro:   distro,
	}, true
}

func inspectRPM(distro, pkg string) (PackageInfo, bool) {
	out, err := exec.Command("rpm", "-q", "--qf", "%{VERSION}-%{RELEASE}\t%{LICENSE}\n", pkg).Output()
	if err != nil {
		return PackageInfo{}, false
	}
	ver, lic, _ := strings.Cut(strings.TrimSpace(string(out)), "\t")
	return PackageInfo{
		Name:     pkg,
		Version:  strings.TrimSpace(ver),
		License:  strings.TrimSpace(lic),
		PURLType: "rpm",
		Distro:   distro,
	}, true
}
