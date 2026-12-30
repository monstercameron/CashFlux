// SPDX-License-Identifier: MIT

package txnfilter

import "strings"

// splitCSV splits a comma-joined value into its non-empty, trimmed parts (nil for
// an empty string). Used for the multi-category filter's ID set.
func splitCSV(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// csvHas reports whether val is one of the comma-joined values in csv.
func csvHas(csv, val string) bool {
	for _, p := range splitCSV(csv) {
		if p == val {
			return true
		}
	}
	return false
}

// toggleCSV adds value to a comma-joined set if absent, or removes it if present.
func toggleCSV(csv, value string) string {
	if csvHas(csv, value) {
		return removeFromCSV(csv, value)
	}
	return strings.Join(append(splitCSV(csv), value), ",")
}

// removeFromCSV removes value from a comma-joined set (no-op if absent).
func removeFromCSV(csv, value string) string {
	parts := splitCSV(csv)
	out := parts[:0]
	for _, p := range parts {
		if p != value {
			out = append(out, p)
		}
	}
	return strings.Join(out, ",")
}

// mergeSingleIntoMulti folds a set single-value field into the multi set, so a filter
// arrived at via a single-value drill-through is preserved once the user starts
// multi-selecting the same dimension.
func mergeSingleIntoMulti(csv, single string) string {
	if single != "" && !csvHas(csv, single) {
		return strings.Join(append(splitCSV(csv), single), ",")
	}
	return csv
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func toLowerASCIIByte(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

// containsLower reports whether s contains already-lowercased needle q. When
// qASCII is true it scans in-place with zero heap allocations.
func containsLower(s, q string, qASCII bool) bool {
	if len(q) == 0 {
		return true
	}
	if len(s) < len(q) {
		return false
	}
	if !qASCII {
		return strings.Contains(strings.ToLower(s), q)
	}
	first := q[0]
	limit := len(s) - len(q)
	for i := 0; i <= limit; i++ {
		if toLowerASCIIByte(s[i]) != first {
			continue
		}
		match := true
		for j := 1; j < len(q); j++ {
			if toLowerASCIIByte(s[i+j]) != q[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// hasPrefixLower reports whether s starts with already-lowercased prefix q.
func hasPrefixLower(s, q string, qASCII bool) bool {
	if len(q) == 0 {
		return true
	}
	if len(s) < len(q) {
		return false
	}
	if !qASCII {
		return strings.HasPrefix(strings.ToLower(s), q)
	}
	for i := 0; i < len(q); i++ {
		if toLowerASCIIByte(s[i]) != q[i] {
			return false
		}
	}
	return true
}

// compareFoldASCII compares a and b case-insensitively without allocating for
// ASCII strings, falling back to strings.ToLower if any non-ASCII byte appears.
func compareFoldASCII(a, b string) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		ca, cb := a[i], b[i]
		if ca >= 0x80 || cb >= 0x80 {
			return strings.Compare(strings.ToLower(a), strings.ToLower(b))
		}
		la, lb := toLowerASCIIByte(ca), toLowerASCIIByte(cb)
		if la < lb {
			return -1
		}
		if la > lb {
			return 1
		}
	}
	if len(a) < len(b) {
		return -1
	}
	if len(a) > len(b) {
		return 1
	}
	return 0
}
