// Package checksum normalizes, validates, and verifies sha256/md5 digests.
package checksum

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"os"
	"strings"
)

// Normalize extracts the bare hex digest from a raw digest or common checksum
// file formats ("<hex>  <filename>", "<algo>:<hex>", "SHA256 (file) = <hex>").
func Normalize(value string) string {
	v := strings.TrimSpace(value)
	if v == "" {
		return ""
	}
	if i := strings.LastIndex(v, "="); i >= 0 {
		candidate := strings.TrimSpace(v[i+1:])
		if IsHex(candidate) && len(candidate) >= 32 {
			return candidate
		}
	}
	if i := strings.LastIndex(v, ":"); i >= 0 {
		candidate := v[i+1:]
		if IsHex(candidate) && len(candidate) >= 32 {
			return candidate
		}
	}
	if fields := strings.Fields(v); len(fields) > 0 {
		if IsHex(fields[0]) {
			return fields[0]
		}
	}
	return v
}

// IsHex reports whether s is non-empty and contains only hexadecimal digits.
func IsHex(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}

// InferAlgo infers the digest algorithm from a bare hex digest's length.
func InferAlgo(digest string) string {
	switch len(digest) {
	case 32:
		return "md5"
	case 64:
		return "sha256"
	default:
		return ""
	}
}

// ValidateFormat verifies that rawValue represents a valid digest matching
// algo (inferred from length when algo is empty).
func ValidateFormat(rawValue, algo string) error {
	digest := Normalize(rawValue)
	if !IsHex(digest) || len(digest)%2 != 0 {
		return fmt.Errorf("checksum %q is not a valid digest", rawValue)
	}
	if algo == "" {
		algo = InferAlgo(digest)
	}
	switch algo {
	case "sha256":
		if len(digest) != 64 {
			return fmt.Errorf("sha256 checksum has %d hex chars, want 64", len(digest))
		}
	case "md5":
		if len(digest) != 32 {
			return fmt.Errorf("md5 checksum has %d hex chars, want 32", len(digest))
		}
	default:
		return fmt.Errorf("unsupported checksum_type %q (want sha256 or md5)", algo)
	}
	return nil
}

// VerifyFile checks that the file at path matches the expected digest under
// algo (defaults to "sha256" when empty).
func VerifyFile(path, algo, expected string) error {
	if algo == "" {
		algo = "sha256"
	}
	expected = Normalize(expected)
	var h hash.Hash
	switch algo {
	case "sha256":
		h = sha256.New()
	case "md5":
		h = md5.New()
	default:
		return fmt.Errorf("unsupported checksum type %q", algo)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, expected) {
		return fmt.Errorf("checksum mismatch: got %s want %s", got, expected)
	}
	return nil
}
