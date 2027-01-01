// Package repository holds driver-agnostic TOML schema types and translation
// helpers shared by repository implementations.
package repository

import (
	"bytes"

	"github.com/pelletier/go-toml/v2"
)

// ManifestDTO is the raw TOML representation of a forge manifest.
type ManifestDTO struct {
	Project    ProjectDTO        `toml:"project"`
	Registry   RegistryDTO       `toml:"registry"`
	Vars       map[string]string `toml:"vars"`
	Includes   []IncludeDTO      `toml:"includes"`
	Components []ComponentDTO    `toml:"components"`
}

// RegistryDTO configures an OCI package registry.
type RegistryDTO struct {
	URL     string `toml:"url"`
	ABI     string `toml:"abi"`
	Arch    string `toml:"arch"`
	Root    string `toml:"root"`
	Compat  string `toml:"compat"`
	ABIFile string `toml:"abi_file"`
}

// ProjectDTO holds project metadata.
type ProjectDTO struct {
	Name        string `toml:"name"`
	Description string `toml:"description"`
	NoCache     bool   `toml:"no_cache"`
	SBOM        string `toml:"sbom"`
	Slim        bool   `toml:"slim"`
}

// IncludeDTO references another manifest file to splice inline.
type IncludeDTO struct {
	Path string `toml:"path"`
}

// ComponentDTO is a named component with an ordered ops lifecycle.
type ComponentDTO struct {
	Name  string         `toml:"name"`
	Needs []string       `toml:"needs"`
	Ops   []OperationDTO `toml:"ops"`
}

// PackagesOpDTO accepts either a plain string array or a structured table.
type PackagesOpDTO struct {
	Build       []string            `toml:"build"`
	Runtime     []string            `toml:"runtime"`
	Remove      []string            `toml:"remove"`
	Conditional []ConditionalPkgDTO `toml:"conditional"`
}

// UnmarshalTOML decodes either array or strict table form for packages.
func (p *PackagesOpDTO) UnmarshalTOML(data []byte) error {
	var arr struct {
		Packages []string `toml:"packages"`
	}
	if err := toml.Unmarshal([]byte("packages = "+string(data)), &arr); err == nil && arr.Packages != nil {
		p.Runtime = arr.Packages
		return nil
	}
	var tab struct {
		Packages PackagesOpDTO `toml:"packages"`
	}
	dec := toml.NewDecoder(bytes.NewReader([]byte("packages = " + string(data)))).DisallowUnknownFields()
	if err := dec.Decode(&tab); err != nil {
		return err
	}
	*p = tab.Packages
	return nil
}

// ConditionalPkgDTO gates a package list behind a version condition.
type ConditionalPkgDTO struct {
	Category string         `toml:"category"`
	When     VersionCondDTO `toml:"when"`
	Packages []string       `toml:"packages"`
}

// VersionCondDTO describes a version comparison against a manifest variable.
type VersionCondDTO struct {
	Var string `toml:"var"`
	Gte string `toml:"gte"`
	Lte string `toml:"lte"`
	Gt  string `toml:"gt"`
	Lt  string `toml:"lt"`
	Eq  string `toml:"eq"`
}
