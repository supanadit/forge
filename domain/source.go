package domain

// SourceInstall fetches source and builds/installs it.
type SourceInstall struct {
	Type            string
	URL             string
	Ref             string
	Strategy        string
	ConfigureScript string
	BuildTarget     string
	Flags           []string
	Prefix          string
	Jobs            int
	InstallTarget   string
	Version         string
	License         string
	Checksum        string
	ChecksumType    string
	Env             map[string]string
	Verify          []VerifyCheck
	Before          []Operation
	After           []Operation
}

// BinaryInstall downloads a prebuilt binary and copies files into place.
type BinaryInstall struct {
	URL     string
	Version string
	License string
	Copy    []CopySpec
}

// CopySpec copies a file from an extracted archive to a destination.
type CopySpec struct {
	From string
	To   string
	Mode string
}
