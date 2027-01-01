package domain

// PackOptions configures `forge pack`.
type PackOptions struct {
	OutDir       string
	Version      string
	Arch         string
	ABI          string
	License      string
	Deps         []string
	NoDev        bool
	Parallel     int
	Verbose      bool
	VarOverrides []string
	CacheDir     string
	NoCache      bool
	PkgManager   string
}

// ReceiptFile records one file shipped in a packed forge package.
type ReceiptFile struct {
	Path   string
	SHA256 string
}

// PackageReceipt is the machine-readable receipt written to
// /var/lib/forge/installed/<name>.json and read back by `forge sbom`.
type PackageReceipt struct {
	Name           string
	Version        string
	Revision       string
	Arch           string
	ABI            string
	Libc           string
	License        string
	Origin         string
	Compiler       string
	PURL           string
	SourceURL      string
	SHA256         string
	Deps           []string
	Needed         []string
	Provides       []string
	MinGLIBC       string
	MinGLIBCBinary string
	MinGLIBCXX     string
	MinCXXABI      string
	Files          []ReceiptFile
}

// PackWriteRequest passes a staged DESTDIR tree and resolved metadata to the
// pack writer.
type PackWriteRequest struct {
	StageDir string
	OutDir   string
	SplitDev bool
	Receipt  PackageReceipt
}

// PackResult describes the split package directories and receipts produced by
// `forge pack`.
type PackResult struct {
	Name           string
	Version        string
	RuntimeDir     string
	DevDir         string
	RuntimeReceipt PackageReceipt
	DevReceipt     *PackageReceipt
	BuildResult    BuildResult
}
