// SPDX-License-Identifier: MIT

package currency

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The numbers are those of formal/lean/CashFlux/Reread.lean.
func TestRereadAgreesWithTheProof(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "reread.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	code := map[string]string{"0": "JPY", "2": "USD", "3": "KWD"}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 400 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, line := range lines {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		n, _ := strconv.ParseInt(f[2], 10, 64)
		want, _ := strconv.ParseInt(f[3], 10, 64)
		for _, sign := range []int64{1, -1} {
			if got, err := Units(nil).Reread(sign*n, code[f[0]], code[f[1]]); err != nil || got != sign*want {
				t.Fatalf("%s: %d, %v", line, got, err)
			}
		}
	}
}
