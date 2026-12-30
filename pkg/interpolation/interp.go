// Package interpolation expands ${VAR} and ${VAR:-default} placeholders and
// provides variable map helpers with zero domain dependencies.
package interpolation

import (
	"sort"
	"strings"
)

// Lookup returns the value bound to a variable name, and whether it is set.
type Lookup func(name string) (value string, ok bool)

// EnvLookup wraps a map as a Lookup.
func EnvLookup(vars map[string]string) Lookup {
	return func(name string) (string, bool) {
		v, ok := vars[name]
		return v, ok
	}
}

// Replace expands ${VAR} and ${VAR:-default} placeholders in s using lookup.
// Unmatched placeholders without defaults are left verbatim.
func Replace(s string, lookup Lookup) string {
	return replace(s, lookup, 0)
}

// ReplaceAll expands placeholders in every element of a slice, preserving
// order and nil-ness.
func ReplaceAll(in []string, lookup Lookup) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = Replace(s, lookup)
	}
	return out
}

func replace(s string, lookup Lookup, depth int) string {
	if depth > 32 || !strings.Contains(s, "${") {
		return s
	}
	var b strings.Builder
	for {
		start := strings.Index(s, "${")
		if start < 0 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:start])
		rest := s[start+2:]

		end := -1
		nest := 0
		for i := 0; i < len(rest); i++ {
			if rest[i] == '{' && i > 0 && rest[i-1] == '$' {
				nest++
				continue
			}
			if rest[i] == '}' {
				if nest == 0 {
					end = i
					break
				}
				nest--
			}
		}
		if end < 0 {
			b.WriteString(s[start:])
			break
		}
		expr := rest[:end]
		b.WriteString(expandExpr(expr, lookup, depth))
		s = rest[end+1:]
	}
	return b.String()
}

func expandExpr(expr string, lookup Lookup, depth int) string {
	name := expr
	hasDefault := false
	var def string
	if idx := strings.Index(expr, ":-"); idx >= 0 {
		name = expr[:idx]
		hasDefault = true
		def = expr[idx+2:]
	}
	if v, ok := lookup(name); ok {
		return v
	}
	if hasDefault {
		return replace(def, lookup, depth+1)
	}
	return "${" + expr + "}"
}

// ReferencedVars returns the unique variable names referenced as ${NAME} (or
// ${NAME:-default}) in s, sorted deterministically.
func ReferencedVars(s string) []string {
	seen := map[string]bool{}
	var out []string
	rest := s
	for {
		idx := strings.Index(rest, "${")
		if idx < 0 {
			break
		}
		rest = rest[idx+2:]
		end := strings.Index(rest, "}")
		if end < 0 {
			break
		}
		expr := rest[:end]
		name := expr
		if i := strings.IndexAny(expr, ":-%:/+?"); i >= 0 {
			name = expr[:i]
		}
		name = strings.TrimSpace(name)
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
		rest = rest[end+1:]
	}
	sort.Strings(out)
	return out
}

// MergeVars merges override onto base and returns a new map without mutating
// either input. Values in override win.
func MergeVars(base, override map[string]string) map[string]string {
	merged := make(map[string]string, len(base)+len(override))
	for k, v := range base {
		merged[k] = v
	}
	for k, v := range override {
		merged[k] = v
	}
	return merged
}

// EnvToVars converts a slice of KEY=VALUE strings into a map.
func EnvToVars(env []string) map[string]string {
	out := make(map[string]string, len(env))
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			out[k] = v
		}
	}
	return out
}

// VarsToEnv converts a variable map into a slice of KEY=VALUE strings.
func VarsToEnv(vars map[string]string) []string {
	out := make([]string, 0, len(vars))
	for k, v := range vars {
		out = append(out, k+"="+v)
	}
	return out
}
