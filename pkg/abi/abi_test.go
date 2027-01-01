package abi

import "testing"

func TestCheck_StaticAllowedEverywhere(t *testing.T) {
	staticPkg := Package{Name: "zig-tool", Version: "1.0.0", Arch: "amd64", Libc: LibcStatic}
	for _, target := range []Profile{
		{ABI: "v1", Arch: "amd64", Libc: LibcGLIBC, LibcVersion: "2.36"},
		{ABI: "musl12", Arch: "amd64", Libc: LibcMusl, LibcVersion: "1.2.5"},
		{ABI: "scratch", Arch: "amd64", Libc: LibcStatic},
	} {
		rep := Check(target, []Package{staticPkg}, ModeStrict)
		if !rep.OK() {
			t.Fatalf("target %s rejected static pkg: %v", target.ABI, rep.Issues)
		}
	}
}

func TestCheck_StaticArchMismatchRejected(t *testing.T) {
	target := Profile{ABI: "musl12", Arch: "arm64", Libc: LibcMusl}
	rep := Check(target, []Package{{Name: "zig-tool", Arch: "amd64", Libc: LibcStatic}}, ModeStrict)
	if rep.OK() || rep.Issues[0].Kind != "arch_mismatch" {
		t.Fatalf("expected arch_mismatch, got %+v", rep.Issues)
	}
}

func TestCheck_RejectsMuslOnGLIBCAndMixed(t *testing.T) {
	target := Profile{ABI: "glibc236", Arch: "amd64", Libc: LibcGLIBC, LibcVersion: "2.36"}
	rep := Check(target, []Package{
		{Name: "musl-lib", Arch: "amd64", ABI: "musl12", Libc: LibcMusl},
		{Name: "bad-pkg", Arch: "amd64", ABI: "glibc236", Libc: LibcMixed},
	}, ModeCompatible)
	if len(rep.Issues) != 2 {
		t.Fatalf("expected 2 issues, got %+v", rep.Issues)
	}
	for _, iss := range rep.Issues {
		if iss.Kind != "libc_mismatch" {
			t.Fatalf("expected libc_mismatch, got %+v", iss)
		}
	}
}

func TestCheck_GLIBCVersionAndCXXGuardrails(t *testing.T) {
	target := Profile{
		ABI:         "glibc228",
		Arch:        "amd64",
		Libc:        LibcGLIBC,
		LibcVersion: "2.28",
		MaxGLIBCXX:  "GLIBCXX_3.4.25",
		MaxCXXABI:   "CXXABI_1.3.11",
		CompatABIs:  []string{"glibc217"},
	}

	// Older compatible ABI passes in compatible mode, fails in strict mode.
	oldPkg := Package{Name: "zlib", Version: "1.3.1", Arch: "amd64", ABI: "glibc217", Libc: LibcGLIBC, MinGLIBC: "2.17"}
	if rep := Check(target, []Package{oldPkg}, ModeCompatible); !rep.OK() {
		t.Fatalf("expected compatible mode to allow glibc217 on glibc228, got %+v", rep.Issues)
	}
	if rep := Check(target, []Package{oldPkg}, ModeStrict); rep.OK() || rep.Issues[0].Kind != "abi_mismatch" {
		t.Fatalf("expected strict mode abi_mismatch, got %+v", rep.Issues)
	}

	// Newer glibc and libstdc++ symbols always fail even in compatible mode.
	newPkg := Package{
		Name:           "icu",
		Version:        "79.1",
		Arch:           "amd64",
		ABI:            "glibc228",
		Libc:           LibcGLIBC,
		MinGLIBC:       "2.34",
		MinGLIBCBinary: "/opt/forge/lib/libicuuc.so.79",
		MinGLIBCXX:     "3.4.30",
		MinCXXABI:      "1.3.13",
	}
	rep := Check(target, []Package{newPkg}, ModeCompatible)
	if len(rep.Issues) != 3 {
		t.Fatalf("expected 3 symbol version issues, got %+v", rep.Issues)
	}
}

func TestCheck_SONAMEClosureAndVersionConflict(t *testing.T) {
	target := Profile{
		ABI:           "v1",
		Arch:          "amd64",
		Libc:          LibcGLIBC,
		LibcVersion:   "2.36",
		SystemSONAMEs: []string{"libc.so.6"},
	}
	pkgs := []Package{
		{Name: "openssl", Version: "3.0.22", Revision: "r1", Arch: "amd64", ABI: "v1", Libc: LibcGLIBC, Provides: []string{"libssl.so.3"}},
		{Name: "openssl", Version: "1.1.1w", Revision: "r1", Arch: "amd64", ABI: "v1", Libc: LibcGLIBC, Provides: []string{"libssl.so.1.1"}},
		{Name: "php", Version: "7.4.33", Arch: "amd64", ABI: "v1", Libc: LibcGLIBC, Needed: []string{"libc.so.6", "libssl.so.1.1", "libmissing.so.9"}},
	}
	rep := Check(target, pkgs, ModeStrict)
	if len(rep.Issues) != 2 {
		t.Fatalf("expected version_conflict + missing_soname, got %+v", rep.Issues)
	}
}

func TestMergeLibc(t *testing.T) {
	if got := MergeLibc("", LibcStatic); got != LibcStatic {
		t.Fatalf("got %q", got)
	}
	if got := MergeLibc(LibcStatic, LibcMusl); got != LibcMusl {
		t.Fatalf("got %q", got)
	}
	if got := MergeLibc(LibcGLIBC, LibcStatic); got != LibcGLIBC {
		t.Fatalf("got %q", got)
	}
	if got := MergeLibc(LibcGLIBC, LibcMusl); got != LibcMixed {
		t.Fatalf("got %q", got)
	}
}
