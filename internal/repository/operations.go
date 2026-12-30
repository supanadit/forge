package repository

// OperationDTO is the TOML representation of a single build operation.
type OperationDTO struct {
	Raw      string            `toml:"raw"`
	User     *UserOpDTO        `toml:"user"`
	Mkdir    []MkdirOpDTO      `toml:"mkdir"`
	Chown    []ChownOpDTO      `toml:"chown"`
	Chmod    []ChmodOpDTO      `toml:"chmod"`
	Copy     []CopyDTO         `toml:"copy"`
	Touch    []string          `toml:"touch"`
	Packages *PackagesOpDTO    `toml:"packages"`
	Source   *SourceInstallDTO `toml:"source_install"`
	Binary   *BinaryInstallDTO `toml:"binary_install"`
	Verify   []VerifyCheckDTO  `toml:"verify"`
	Generate *GenerateOpDTO    `toml:"generate"`
}

// CopyDTO copies a file from one path to another with optional mode.
type CopyDTO struct {
	From string `toml:"from"`
	To   string `toml:"to"`
	Mode string `toml:"mode"`
}

// GenerateOpDTO invokes a code generator.
type GenerateOpDTO struct {
	Tool  string   `toml:"tool"`
	Input string   `toml:"input"`
	Out   string   `toml:"out"`
	Flags []string `toml:"flags"`
}

// UserOpDTO creates a system user.
type UserOpDTO struct {
	Name       string `toml:"name"`
	CreateHome bool   `toml:"create_home"`
	System     bool   `toml:"system"`
	Shell      string `toml:"shell"`
}

// MkdirOpDTO creates a directory.
type MkdirOpDTO struct {
	Path  string `toml:"path"`
	Mode  string `toml:"mode"`
	Owner string `toml:"owner"`
}

// ChownOpDTO changes file ownership.
type ChownOpDTO struct {
	Path      string `toml:"path"`
	Owner     string `toml:"owner"`
	Group     string `toml:"group"`
	Recursive bool   `toml:"recursive"`
}

// ChmodOpDTO changes file permissions.
type ChmodOpDTO struct {
	Path string `toml:"path"`
	Mode string `toml:"mode"`
}
