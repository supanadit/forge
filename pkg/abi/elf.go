package abi

import (
	"debug/elf"
	"strings"
)

// ELFInfo holds single-pass ELF metadata extracted from a binary or library.
type ELFInfo struct {
	Arch       string
	Libc       string
	Needed     []string
	Provides   []string
	MinGLIBC   string
	MinGLIBCXX string
	MinCXXABI  string
}

// DetectELF inspects path in a single debug/elf pass, filtering symbol
// versions strictly to undefined (imported) dynamic symbols.
func DetectELF(path string) (ELFInfo, error) {
	f, err := elf.Open(path)
	if err != nil {
		return ELFInfo{}, err
	}
	defer f.Close()

	info := ELFInfo{Arch: mapMachine(f.Machine)}
	if libs, err := f.ImportedLibraries(); err == nil {
		info.Needed = libs
	}
	if sonames, err := f.DynString(elf.DT_SONAME); err == nil {
		info.Provides = sonames
	}

	interp := readInterp(f)
	if syms, err := f.DynamicSymbols(); err == nil {
		for _, sym := range syms {
			if sym.Section != elf.SHN_UNDEF || sym.Version == "" {
				continue
			}
			switch {
			case strings.HasPrefix(sym.Version, "GLIBC_"):
				v := strings.TrimPrefix(sym.Version, "GLIBC_")
				info.MinGLIBC = maxVersion(info.MinGLIBC, v)
			case strings.HasPrefix(sym.Version, "GLIBCXX_"):
				v := strings.TrimPrefix(sym.Version, "GLIBCXX_")
				info.MinGLIBCXX = maxVersion(info.MinGLIBCXX, v)
			case strings.HasPrefix(sym.Version, "CXXABI_"):
				v := strings.TrimPrefix(sym.Version, "CXXABI_")
				info.MinCXXABI = maxVersion(info.MinCXXABI, v)
			}
		}
	}

	info.Libc = detectLibc(interp, info.Needed, info.MinGLIBC)
	return info, nil
}

// MergeLibc combines the libc classification of two ELF files in one package.
func MergeLibc(current, next string) string {
	if next == "" || next == LibcStatic {
		if current == "" {
			return next
		}
		return current
	}
	if current == "" || current == LibcStatic {
		return next
	}
	if current == next {
		return current
	}
	return LibcMixed
}

func mapMachine(m elf.Machine) string {
	switch m {
	case elf.EM_X86_64:
		return "amd64"
	case elf.EM_AARCH64:
		return "arm64"
	case elf.EM_386:
		return "386"
	case elf.EM_ARM:
		return "arm"
	case elf.EM_RISCV:
		return "riscv64"
	default:
		return ""
	}
}

func readInterp(f *elf.File) string {
	for _, prog := range f.Progs {
		if prog.Type != elf.PT_INTERP {
			continue
		}
		buf := make([]byte, prog.Filesz)
		if _, err := prog.ReadAt(buf, 0); err != nil {
			return ""
		}
		return strings.TrimRight(string(buf), "\x00")
	}
	return ""
}

func detectLibc(interp string, needed []string, minGLIBC string) string {
	if strings.Contains(interp, "ld-musl-") {
		return LibcMusl
	}
	if strings.Contains(interp, "ld-linux") {
		return LibcGLIBC
	}
	for _, lib := range needed {
		if strings.HasPrefix(lib, "libc.musl-") || strings.HasPrefix(lib, "ld-musl-") {
			return LibcMusl
		}
		if lib == "libc.so.6" || strings.HasPrefix(lib, "ld-linux") {
			return LibcGLIBC
		}
	}
	if minGLIBC != "" {
		return LibcGLIBC
	}
	return LibcStatic
}
