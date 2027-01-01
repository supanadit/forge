package repository

import (
	"encoding/json"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/pkg/abi"
)

// ABIProfileDTO is the JSON schema for /var/lib/forge/abi.json.
type ABIProfileDTO struct {
	ABI           string   `json:"abi"`
	Arch          string   `json:"arch,omitempty"`
	Libc          string   `json:"libc"`
	LibcVersion   string   `json:"libc_version,omitempty"`
	MaxGLIBCXX    string   `json:"max_glibcxx,omitempty"`
	MaxCXXABI     string   `json:"max_cxxabi,omitempty"`
	Compiler      string   `json:"compiler,omitempty"`
	CompatABIs    []string `json:"compat_abis,omitempty"`
	SystemSONAMEs []string `json:"system_sonames,omitempty"`
}

// DecodeABIProfile parses JSON bytes into a domain ABIProfile.
func DecodeABIProfile(data []byte) (domain.ABIProfile, error) {
	var dto ABIProfileDTO
	if err := json.Unmarshal(data, &dto); err != nil {
		return domain.ABIProfile{}, err
	}
	return domain.ABIProfile{
		ABI:           dto.ABI,
		Arch:          dto.Arch,
		Libc:          dto.Libc,
		LibcVersion:   dto.LibcVersion,
		MaxGLIBCXX:    dto.MaxGLIBCXX,
		MaxCXXABI:     dto.MaxCXXABI,
		Compiler:      dto.Compiler,
		CompatABIs:    dto.CompatABIs,
		SystemSONAMEs: dto.SystemSONAMEs,
	}, nil
}

// ToABIProfile converts a domain ABIProfile to pkg/abi.Profile.
func ToABIProfile(p domain.ABIProfile) abi.Profile {
	return abi.Profile{
		ABI:           p.ABI,
		Arch:          p.Arch,
		Libc:          p.Libc,
		LibcVersion:   p.LibcVersion,
		MaxGLIBCXX:    p.MaxGLIBCXX,
		MaxCXXABI:     p.MaxCXXABI,
		Compiler:      p.Compiler,
		CompatABIs:    p.CompatABIs,
		SystemSONAMEs: p.SystemSONAMEs,
	}
}

// ToABIPackage converts a domain PackageReceipt to pkg/abi.Package.
func ToABIPackage(r domain.PackageReceipt) abi.Package {
	return abi.Package{
		Name:           r.Name,
		Version:        r.Version,
		Revision:       r.Revision,
		Arch:           r.Arch,
		ABI:            r.ABI,
		Libc:           r.Libc,
		MinGLIBC:       r.MinGLIBC,
		MinGLIBCBinary: r.MinGLIBCBinary,
		MinGLIBCXX:     r.MinGLIBCXX,
		MinCXXABI:      r.MinCXXABI,
		Needed:         r.Needed,
		Provides:       r.Provides,
	}
}
