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
	Touch         []string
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

// CopyOp copies a file.
type CopyOp struct {
	From string
	To   string
	Mode string
}

// GenerateOp runs a code generator (e.g. protoc-c).
type GenerateOp struct {
	Tool  string
	Input string
	Out   string
	Flags []string
}
