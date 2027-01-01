package domain

// ABIProfile describes the libc, ABI, and symbol-version ceiling of a target
// runtime rootfs (loaded from /var/lib/forge/abi.json).
type ABIProfile struct {
	ABI           string
	Arch          string
	Libc          string
	LibcVersion   string
	MaxGLIBCXX    string
	MaxCXXABI     string
	Compiler      string
	CompatABIs    []string
	SystemSONAMEs []string
}

// CompatIssue describes one compatibility violation detected against an ABIProfile.
type CompatIssue struct {
	Kind      string
	Package   string
	Binary    string
	Required  string
	Available string
}

// CompatReport summarizes compatibility verification of installed packages.
type CompatReport struct {
	Target  ABIProfile
	Checked int
	Issues  []CompatIssue
}

// VerifyRequest configures `forge verify`.
type VerifyRequest struct {
	Root    string
	ABIFile string
	Compat  string
}
