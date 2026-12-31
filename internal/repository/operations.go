package repository

// OperationDTO is the TOML representation of a single build operation.
type OperationDTO struct {
	Raw      string            `toml:"raw"`
	User     *UserOpDTO        `toml:"user"`
	Mkdir    []MkdirOpDTO      `toml:"mkdir"`
	Chown    []ChownOpDTO      `toml:"chown"`
	Chmod    []ChmodOpDTO      `toml:"chmod"`
	Copy     []CopyDTO         `toml:"copy"`
	Move     []MoveDTO         `toml:"move"`
	Symlink  []SymlinkDTO      `toml:"symlink"`
	Write    []WriteDTO        `toml:"write"`
	Remove   []string          `toml:"remove"`
	Prune    *PruneDTO         `toml:"prune"`
	Touch    []string          `toml:"touch"`
	Exec     *ExecOpDTO        `toml:"exec"`
	SeedPkg  *SeedPkgDTO       `toml:"seed_pkg"`
	Pkg      *PkgOpDTO         `toml:"pkg"`
	Packages *PackagesOpDTO    `toml:"packages"`
	Source   *SourceInstallDTO `toml:"source_install"`
	Binary   *BinaryInstallDTO `toml:"binary_install"`
	Verify   []VerifyCheckDTO  `toml:"verify"`
	Generate *GenerateOpDTO    `toml:"generate"`
}

// CopyDTO copies a file or directory from one path to another.
type CopyDTO struct {
	From          string `toml:"from"`
	To            string `toml:"to"`
	Mode          string `toml:"mode"`
	Recursive     bool   `toml:"recursive"`
	PreserveLinks bool   `toml:"preserve_links"`
}

// MoveDTO moves/renames a file or directory.
type MoveDTO struct {
	From string `toml:"from"`
	To   string `toml:"to"`
}

// SymlinkDTO creates a symbolic link.
type SymlinkDTO struct {
	Target string `toml:"target"`
	Link   string `toml:"link"`
	Force  bool   `toml:"force"`
}

// WriteDTO writes contents to a file.
type WriteDTO struct {
	Path    string `toml:"path"`
	Content string `toml:"content"`
	Mode    string `toml:"mode"`
	Owner   string `toml:"owner"`
	Append  bool   `toml:"append"`
}

// PruneDTO removes matching directories or files inside Root.
type PruneDTO struct {
	Root  string   `toml:"root"`
	Dirs  []string `toml:"dirs"`
	Names []string `toml:"names"`
	Keep  []string `toml:"keep"`
}

// ExecOpDTO executes a command directly with argv (no shell).
type ExecOpDTO struct {
	Cmd  string            `toml:"cmd"`
	Args []string          `toml:"args"`
	Dir  string            `toml:"dir"`
	Env  map[string]string `toml:"env"`
}

// PkgOpDTO installs/removes OCI forge package images.
type PkgOpDTO struct {
	Build   []string `toml:"build"`
	Runtime []string `toml:"runtime"`
	Remove  []string `toml:"remove"`
}

// SeedPkgDTO copies runtime libraries and writes receipts from a seed distro.
type SeedPkgDTO struct {
	Dest      string   `toml:"dest"`
	ABI       string   `toml:"abi"`
	Origin    string   `toml:"origin"`
	Runtime   []string `toml:"runtime"`
	Receipts  []string `toml:"receipts"`
	KeepGconv []string `toml:"keep_gconv"`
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
