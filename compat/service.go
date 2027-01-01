// Package compat verifies installed forge package receipts against a target
// runtime ABI profile (glibc, musl, static, symbol versions, arch, SONAMEs).
package compat

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/pkg/abi"
)

const (
	defaultABIFile    = "var/lib/forge/abi.json"
	defaultReceiptDir = "var/lib/forge/installed"
)

// ABIProfileReader loads a target runtime ABI profile from disk.
//
//go:generate mockery --name ABIProfileReader
type ABIProfileReader interface {
	ReadProfile(path string) (domain.ABIProfile, error)
}

// InstalledReceiptReader loads installed forge package receipts from a directory.
//
//go:generate mockery --name InstalledReceiptReader
type InstalledReceiptReader interface {
	ReadReceipts(dir string) ([]domain.PackageReceipt, error)
}

// Service verifies rootfs compatibility against an ABI profile.
type Service struct {
	profiles ABIProfileReader
	receipts InstalledReceiptReader
}

// NewService creates a compatibility verification service.
func NewService(profiles ABIProfileReader, receipts InstalledReceiptReader) *Service {
	return &Service{profiles: profiles, receipts: receipts}
}

// Verify loads the target ABI profile and all installed package receipts under
// req.Root and evaluates libc, ABI, symbol-version, arch, and SONAME rules.
func (s *Service) Verify(_ context.Context, req domain.VerifyRequest) (domain.CompatReport, error) {
	root := req.Root
	if root == "" {
		root = "/"
	}
	abiPath := req.ABIFile
	if abiPath == "" {
		abiPath = filepath.Join(root, defaultABIFile)
	}
	profile, err := s.profiles.ReadProfile(abiPath)
	if err != nil {
		return domain.CompatReport{}, err
	}
	recs, err := s.receipts.ReadReceipts(filepath.Join(root, defaultReceiptDir))
	if err != nil {
		return domain.CompatReport{}, err
	}

	pkgs := make([]abi.Package, 0, len(recs))
	for _, r := range recs {
		pkgs = append(pkgs, abi.Package{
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
		})
	}

	target := abi.Profile{
		ABI:           profile.ABI,
		Arch:          profile.Arch,
		Libc:          profile.Libc,
		LibcVersion:   profile.LibcVersion,
		MaxGLIBCXX:    profile.MaxGLIBCXX,
		MaxCXXABI:     profile.MaxCXXABI,
		Compiler:      profile.Compiler,
		CompatABIs:    profile.CompatABIs,
		SystemSONAMEs: profile.SystemSONAMEs,
	}

	mode := req.Compat
	if mode == "" {
		mode = abi.ModeStrict
	}
	if mode != abi.ModeStrict && mode != abi.ModeCompatible {
		return domain.CompatReport{}, fmt.Errorf("invalid compat mode %q (expected %q or %q)", mode, abi.ModeStrict, abi.ModeCompatible)
	}

	rep := abi.Check(target, pkgs, mode)
	issues := make([]domain.CompatIssue, 0, len(rep.Issues))
	for _, iss := range rep.Issues {
		issues = append(issues, domain.CompatIssue{
			Kind:      iss.Kind,
			Package:   iss.Package,
			Binary:    iss.Binary,
			Required:  iss.Required,
			Available: iss.Available,
		})
	}
	return domain.CompatReport{Target: profile, Checked: rep.Checked, Issues: issues}, nil
}
