package packaging

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseOsRelease(t *testing.T) {
	id, idLike := parseOsRelease(`
PRETTY_NAME="Debian GNU/Linux 12 (bookworm)"
ID=debian
`)
	assert.Equal(t, "debian", id)
	assert.Equal(t, "", idLike)

	id, idLike = parseOsRelease(`
ID="rocky"
ID_LIKE="rhel fedora"
`)
	assert.Equal(t, "rocky", id)
	assert.Equal(t, "rhel fedora", idLike)
}

func TestFromOSRelease(t *testing.T) {
	cases := []struct {
		id, idLike string
		want       string
	}{
		{"debian", "", "apt"},
		{"ubuntu", "debian", "apt"},
		{"alpine", "", "apk"},
		{"fedora", "", "dnf"},
		{"rhel", "", "dnf"},
		{"rocky", "rhel fedora", "dnf"},
		{"custom", "rhel fedora", "dnf"},
		{"linuxmint", "ubuntu debian", "apt"},
		{"ol", "", "dnf"},
		{"amzn", "", "yum"},
		{"suse", "", ""},
	}
	for _, c := range cases {
		m, ok := fromOSRelease(c.id, c.idLike)
		if c.want == "" {
			assert.False(t, ok, "id=%s idLike=%s", c.id, c.idLike)
			continue
		}
		require.True(t, ok, "id=%s idLike=%s", c.id, c.idLike)
		assert.Equal(t, c.want, m.ID())
	}
}

func TestFromName(t *testing.T) {
	for _, name := range []string{"apt", "dnf", "yum", "apk"} {
		m, err := fromName(name)
		require.NoError(t, err)
		assert.Equal(t, name, m.ID())
	}
	_, err := fromName("brew")
	require.Error(t, err)
}

func TestResolveNames(t *testing.T) {
	assert.Equal(t, []string{"build-essential"}, ResolveNames("apt", []string{"build-essential"}))
	assert.Equal(t, []string{"gcc", "gcc-c++", "make"}, ResolveNames("dnf", []string{"build-essential"}))
	assert.Equal(t, []string{"build-base"}, ResolveNames("apk", []string{"build-essential"}))
	assert.Equal(t, []string{"libssl-devel"}, ResolveNames("dnf", []string{"libssl-dev"}))
	assert.Equal(t, []string{"libssl-dev"}, ResolveNames("apt", []string{"libssl-devel"}))
	assert.Equal(t, []string{"curl", "git"}, ResolveNames("apt", []string{"curl", "git"}))
}

func TestHasRPMListEntry(t *testing.T) {
	out := "Installed Packages\nlibcurl.x86_64   7.88.1-1  @baseos\ncurl.x86_64      7.88.1-1  @baseos\n"
	assert.True(t, hasRPMListEntry(out, "curl"))
	assert.False(t, hasRPMListEntry("Installed Packages\nlibcurl.x86_64   7.88.1-1  @baseos\n", "curl"))
}

func TestVirtualGroupDeterministic(t *testing.T) {
	a := VirtualGroup([]string{"bison", "flex"})
	assert.Equal(t, a, VirtualGroup([]string{"flex", "bison"}))
	assert.NotEqual(t, a, VirtualGroup([]string{"flex", "bison", "make"}))
}

func TestFilterRemovable(t *testing.T) {
	installed := func(pkg string) bool {
		return map[string]bool{"apt": true, "diffutils": true, "nano": true}[pkg]
	}
	essential := func(pkg string) bool {
		return map[string]bool{"apt": true, "diffutils": true}[pkg]
	}
	got := filterRemovable([]string{"nano", "missing", "apt", "diffutils"}, installed, essential, false)
	assert.Equal(t, []string{"nano"}, got)
}

func TestCheckerNilSafeOnFailure(t *testing.T) {
	c := NewChecker()
	_ = c.Installed("definitely-not-a-real-pkg-forge-test")
}

func TestParseDebianCopyrightLicense(t *testing.T) {
	content := "Format: https://www.debian.org/doc/packaging-manuals/copyright-format/1.0/\nFiles: *\nLicense: MIT\n"
	assert.Equal(t, "MIT", parseDebianCopyrightLicense(content))
	assert.Equal(t, "", parseDebianCopyrightLicense("plain copyright notice"))
}

func TestIsEssentialControl(t *testing.T) {
	assert.True(t, isEssentialControl("Package: bash\nPriority: required\nEssential: yes\n"))
	assert.True(t, isEssentialControl("Package: apt\nPriority: important\nProtected: yes\n"))
	assert.True(t, isEssentialControl("Package: base-files\nEssential: yes\n"))
	assert.False(t, isEssentialControl("Package: nano\nPriority: optional\n"))
}
