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
	Name      string           `json:"name"`
	Version   string           `json:"version,omitempty"`
	Arch      string           `json:"arch,omitempty"`
	ABI       string           `json:"abi,omitempty"`
	License   string           `json:"license,omitempty"`
	Origin    string           `json:"origin,omitempty"`
	PURL      string           `json:"purl,omitempty"`
	SourceURL string           `json:"source_url,omitempty"`
	SHA256    string           `json:"sha256,omitempty"`
	Deps      []string         `json:"deps,omitempty"`
	Needed    []string         `json:"needed,omitempty"`
	MinGLIBC  string           `json:"min_glibc,omitempty"`
	Files     []ReceiptFileDTO `json:"files,omitempty"`
}

// EncodeReceipt serializes a domain PackageReceipt to pretty JSON.
func EncodeReceipt(r domain.PackageReceipt) ([]byte, error) {
	dto := PackageReceiptDTO{
		Name:      r.Name,
		Version:   r.Version,
		Arch:      r.Arch,
		ABI:       r.ABI,
		License:   r.License,
		Origin:    r.Origin,
		PURL:      r.PURL,
		SourceURL: r.SourceURL,
		SHA256:    r.SHA256,
		Deps:      r.Deps,
		Needed:    r.Needed,
		MinGLIBC:  r.MinGLIBC,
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
		Name:      dto.Name,
		Version:   dto.Version,
		Arch:      dto.Arch,
		ABI:       dto.ABI,
		License:   dto.License,
		Origin:    dto.Origin,
		PURL:      dto.PURL,
		SourceURL: dto.SourceURL,
		SHA256:    dto.SHA256,
		Deps:      dto.Deps,
		Needed:    dto.Needed,
		MinGLIBC:  dto.MinGLIBC,
	}
	for _, f := range dto.Files {
		r.Files = append(r.Files, domain.ReceiptFile{Path: f.Path, SHA256: f.SHA256})
	}
	return r, nil
}
