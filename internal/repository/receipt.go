package repository

import (
	"encoding/json"

	"github.com/supanadit/forge/domain"
)

// ReceiptFileDTO is the JSON representation of one file entry in a receipt.
type ReceiptFileDTO struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// PackageReceiptDTO is the JSON schema for /var/lib/forge/installed/<name>.json.
type PackageReceiptDTO struct {
	Name           string           `json:"name"`
	Version        string           `json:"version,omitempty"`
	Revision       string           `json:"revision,omitempty"`
	Arch           string           `json:"arch,omitempty"`
	ABI            string           `json:"abi,omitempty"`
	Libc           string           `json:"libc,omitempty"`
	License        string           `json:"license,omitempty"`
	Origin         string           `json:"origin,omitempty"`
	Compiler       string           `json:"compiler,omitempty"`
	PURL           string           `json:"purl,omitempty"`
	SourceURL      string           `json:"source_url,omitempty"`
	SHA256         string           `json:"sha256,omitempty"`
	Deps           []string         `json:"deps,omitempty"`
	Needed         []string         `json:"needed,omitempty"`
	Provides       []string         `json:"provides,omitempty"`
	MinGLIBC       string           `json:"min_glibc,omitempty"`
	MinGLIBCBinary string           `json:"min_glibc_binary,omitempty"`
	MinGLIBCXX     string           `json:"min_glibcxx,omitempty"`
	MinCXXABI      string           `json:"min_cxxabi,omitempty"`
	Files          []ReceiptFileDTO `json:"files,omitempty"`
}

// EncodeReceipt serializes a domain PackageReceipt to pretty JSON.
func EncodeReceipt(r domain.PackageReceipt) ([]byte, error) {
	dto := PackageReceiptDTO{
		Name:           r.Name,
		Version:        r.Version,
		Revision:       r.Revision,
		Arch:           r.Arch,
		ABI:            r.ABI,
		Libc:           r.Libc,
		License:        r.License,
		Origin:         r.Origin,
		Compiler:       r.Compiler,
		PURL:           r.PURL,
		SourceURL:      r.SourceURL,
		SHA256:         r.SHA256,
		Deps:           r.Deps,
		Needed:         r.Needed,
		Provides:       r.Provides,
		MinGLIBC:       r.MinGLIBC,
		MinGLIBCBinary: r.MinGLIBCBinary,
		MinGLIBCXX:     r.MinGLIBCXX,
		MinCXXABI:      r.MinCXXABI,
	}
	for _, f := range r.Files {
		dto.Files = append(dto.Files, ReceiptFileDTO{Path: f.Path, SHA256: f.SHA256})
	}
	data, err := json.MarshalIndent(dto, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// DecodeReceipt parses JSON bytes into a domain PackageReceipt.
func DecodeReceipt(data []byte) (domain.PackageReceipt, error) {
	var dto PackageReceiptDTO
	if err := json.Unmarshal(data, &dto); err != nil {
		return domain.PackageReceipt{}, err
	}
	r := domain.PackageReceipt{
		Name:           dto.Name,
		Version:        dto.Version,
		Revision:       dto.Revision,
		Arch:           dto.Arch,
		ABI:            dto.ABI,
		Libc:           dto.Libc,
		License:        dto.License,
		Origin:         dto.Origin,
		Compiler:       dto.Compiler,
		PURL:           dto.PURL,
		SourceURL:      dto.SourceURL,
		SHA256:         dto.SHA256,
		Deps:           dto.Deps,
		Needed:         dto.Needed,
		Provides:       dto.Provides,
		MinGLIBC:       dto.MinGLIBC,
		MinGLIBCBinary: dto.MinGLIBCBinary,
		MinGLIBCXX:     dto.MinGLIBCXX,
		MinCXXABI:      dto.MinCXXABI,
	}
	for _, f := range dto.Files {
		r.Files = append(r.Files, domain.ReceiptFile{Path: f.Path, SHA256: f.SHA256})
	}
	return r, nil
}
