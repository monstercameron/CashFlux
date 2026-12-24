// SPDX-License-Identifier: MIT

package backup

import (
	"bytes"
	"slices"
	"testing"
)

func envelopeCutOffsets(n int) []int {
	seen := map[int]bool{}
	var out []int
	add := func(i int) {
		if i >= 0 && i < n && !seen[i] {
			seen[i] = true
			out = append(out, i)
		}
	}
	for _, fixed := range []int{0, 1, 2, n - 2, n - 1} {
		add(fixed)
	}
	const steps = 24
	for i := 1; i < steps; i++ {
		add((n * i) / steps)
	}
	slices.Sort(out)
	return out
}

// TestUnmarshalEnvelopeRejectsDamagedFiles cuts and flips bytes across a valid
// multi-workspace envelope and confirms no panic occurs and cuts are rejected.
func TestUnmarshalEnvelopeRejectsDamagedFiles(t *testing.T) {
	raw, err := MarshalEnvelope(sampleEnvelope())
	if err != nil {
		t.Fatal(err)
	}
	trimmed := len(bytes.TrimRight(raw, " \t\r\n"))
	for _, cut := range envelopeCutOffsets(trimmed) {
		if _, err := UnmarshalEnvelope(raw[:cut]); err == nil {
			t.Errorf("UnmarshalEnvelope accepted cut at %d/%d", cut, trimmed)
		}
	}
	inStr, escaped := false, false
	for i, b := range raw {
		if escaped {
			escaped = false
			continue
		}
		if b == '\\' && inStr {
			escaped = true
			continue
		}
		if b == '"' {
			inStr = !inStr
			continue
		}
		if inStr {
			continue
		}
		switch b {
		case '{', '}', '[', ']', ':', ',':
			damaged := bytes.Clone(raw)
			damaged[i] ^= 0xFF
			if _, err := UnmarshalEnvelope(damaged); err == nil {
				t.Errorf("UnmarshalEnvelope accepted structural flip at %d (%q)", i, b)
			}
		}
	}
}
