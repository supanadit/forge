package domain

import "time"

// SBOMOptions configures SBOM generation.
type SBOMOptions struct {
	OutputPath   string
	VarOverrides []string
	PkgManager   string
	ReceiptDir   string
}

// SBOMInput carries an already-loaded manifest and build context for SBOM generation.
type SBOMInput struct {
	Manifest   Manifest
	Vars       map[string]string
	SourceDirs map[string]string
	Options    SBOMOptions
}

// SBOMDocument is forge's format-agnostic software bill of materials.
type SBOMDocument struct {
	Project      Project
	GeneratedAt  time.Time
	ToolVersion  string
	Components   []SBOMComponent
	Dependencies []SBOMDependency
}

// SBOMComponent describes one installed OS package, source build, or binary.
type SBOMComponent struct {
	Ref         string
	Type        string // "application", "library", "operating-system"
	Name        string
	Version     string
	PURL        string
	Scope       string // "required", "optional", "excluded"
	Licenses    []string
	Hashes      []SBOMHash
	DownloadURL string
	VCSURL      string
	Properties  map[string]string
}

// SBOMHash records a cryptographic digest for a component.
type SBOMHash struct {
	Alg     string // "SHA-256", "MD5"
	Content string
}

// SBOMDependency links a component ref to its dependency refs.
type SBOMDependency struct {
	Ref       string
	DependsOn []string
}
