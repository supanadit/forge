// Package version compares dotted version strings with optional leading v/V.
package version

import (
	"strconv"
	"strings"
)

// Compare compares two version strings, returning -1, 0, or 1.
func Compare(a, b string) int {
	as := strings.Split(strings.TrimLeft(a, "vV"), ".")
	bs := strings.Split(strings.TrimLeft(b, "vV"), ".")
	for i := 0; i < max(len(as), len(bs)); i++ {
		av, bv := "0", "0"
		if i < len(as) && as[i] != "" {
			av = as[i]
		}
		if i < len(bs) && bs[i] != "" {
			bv = bs[i]
		}
		ai, ae := strconv.Atoi(av)
		bi, be := strconv.Atoi(bv)
		if ae == nil && be == nil && ai != bi {
			if ai < bi {
				return -1
			}
			return 1
		}
		if (ae != nil || be != nil) && av != bv {
			if av < bv {
				return -1
			}
			return 1
		}
	}
	return 0
}
