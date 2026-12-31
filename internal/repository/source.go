package repository

// SourceInstallDTO is the TOML representation of a source_install op.
type SourceInstallDTO struct {
	Type            string            `toml:"type"`
	URL             string            `toml:"url"`
	Ref             string            `toml:"ref"`
	Strategy        string            `toml:"strategy"`
	ConfigureScript string            `toml:"configure_script"`
	BuildTarget     string            `toml:"build_target"`
	Flags           []string          `toml:"flags"`
	Prefix          string            `toml:"prefix"`
	Jobs            int               `toml:"jobs"`
	InstallTarget   string            `toml:"install_target"`
	Version         string            `toml:"version"`
	License         string            `toml:"license"`
	Checksum        string            `toml:"checksum"`
	ChecksumType    string            `toml:"checksum_type"`
	Env             map[string]string `toml:"env"`
	Verify          []VerifyCheckDTO  `toml:"verify"`
	Before          []OperationDTO    `toml:"before"`
	After           []OperationDTO    `toml:"after"`
}

// BinaryInstallDTO is the TOML representation of a binary_install op.
type BinaryInstallDTO struct {
	URL     string    `toml:"url"`
	Version string    `toml:"version"`
	License string    `toml:"license"`
	Copy    []CopyDTO `toml:"copy"`
}

// VerifyCheckDTO asserts a file exists.
type VerifyCheckDTO struct {
	File string `toml:"file"`
}
