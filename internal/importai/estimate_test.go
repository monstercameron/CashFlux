// SPDX-License-Identifier: MIT

package importai

import "testing"

func TestEstimateCents(t *testing.T) {
	for _, tt := range []struct {
		model, mime string
		bytes       int
		cents       int64
		known       bool
	}{
		{"gpt-5.4-mini", "image/png", 3000, 3, true}, // 4,001 tokens at 0.75 and 4,000 at 4.50 a million
		{"gpt-5.4-mini", "", 0, 2, true},
		{"gpt-5.4-mini", "application/pdf", 0, 0, false},
		{"another", "", 0, 0, false},
	} {
		if cents, known := EstimateCents(tt.model, tt.mime, tt.bytes); cents != tt.cents || known != tt.known {
			t.Errorf("%s %s: got %d, %v, want %d, %v", tt.model, tt.mime, cents, known, tt.cents, tt.known)
		}
	}
}
