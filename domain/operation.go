package domain

// ExecRequest describes one OS operation invocation.
type ExecRequest struct {
	Op      Operation
	Dir     string
	Env     []string
	Verbose bool
}

// Operation is one atomic action: a raw shell command OR a declarative op.
type Operation struct {
	Raw           string
	User          *UserOp
	Mkdir         []MkdirOp
	Chown         []ChownOp
	Chmod         []ChmodOp
	Copy          []CopyOp
	Move          []MoveOp
	Symlink       []SymlinkOp
	Write         []WriteOp
	Remove        []string
	Prune         *PruneOp
	Touch         []string
	Exec          *ExecOp
	SeedPkg       *SeedPkgOp
	Pkg           *PkgOp
	Packages      *PackagesOp
	SourceInstall *SourceInstall
	BinaryInstall *BinaryInstall
	Verify        []VerifyCheck
	Generate      *GenerateOp
}

// VerifyCheck asserts a file exists after a step completes.
type VerifyCheck struct {
	File string
}

// UserOp creates a system user via useradd.
type UserOp struct {
	Name       string
	CreateHome bool
	System     bool
	Shell      string
}

// MkdirOp creates a directory.
type MkdirOp struct {
	Path  string
	Mode  string
	Owner string
}

// ChownOp changes ownership.
type ChownOp struct {
	Path      string
	Owner     string
	Group     string
	Recursive bool
}

// ChmodOp changes permissions.
type ChmodOp struct {
	Path string
	Mode string
}

// CopyOp copies a file or directory tree.
type CopyOp struct {
	From          string
	To            string
	Mode          string
	Recursive     bool
	PreserveLinks bool
}

// MoveOp renames/moves a file or directory (with cross-device fallback).
type MoveOp struct {
	From string
	To   string
}

// SymlinkOp creates a symbolic link.
type SymlinkOp struct {
	Target string
	Link   string
	Force  bool
}

// WriteOp writes file contents atomically (or appends when Append is true).
type WriteOp struct {
	Path    string
	Content string
	Mode    string
	Owner   string
	Append  bool
}

// PruneOp deletes matching subdirectories/files in a single tree walk.
type PruneOp struct {
	Root  string
	Dirs  []string
	Names []string
	Keep  []string
}

// ExecOp executes a program directly via argv without invoking a shell.
type ExecOp struct {
	Cmd  string
	Args []string
	Dir  string
	Env  map[string]string
}

// SeedPkgOp copies runtime libraries and writes receipts from an existing
// seed distro package database (used for building minimal FROM scratch bases).
type SeedPkgOp struct {
	Dest      string
	ABI       string
	Origin    string
	Runtime   []string
	Receipts  []string
	KeepGconv []string
}

// GenerateOp runs a code generator (e.g. protoc-c).
type GenerateOp struct {
	Tool  string
	Input string
	Out   string
	Flags []string
}
