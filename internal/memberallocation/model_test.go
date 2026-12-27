// SPDX-License-Identifier: MIT

package memberallocation

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestMemberSplitMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "member-split.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	allOwners := []string{"m0", "m1", "m2", "m3", "m4", "m5", "m6"}
	lines := 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); lines++ {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 9 {
			t.Fatalf("member-split.tsv line %d has %d fields, want 9", lines+1, len(fields))
		}
		var v [9]int64
		for i, f := range fields {
			v[i], err = strconv.ParseInt(f, 10, 64)
			if err != nil {
				t.Fatalf("line %d field %d: %v", lines+1, i+1, err)
			}
		}
		amount := v[0]
		n := int(v[1])
		owners := allOwners[:n]
		got := SplitAmount(amount, owners)

		if n == 0 {
			if got != nil {
				t.Fatalf("line %d: SplitAmount(%d, nil) = %v, want nil", lines+1, amount, got)
			}
			continue
		}
		if len(got) != n {
			t.Fatalf("line %d: len = %d, want %d", lines+1, len(got), n)
		}
		for i := 0; i < n; i++ {
			if got[i].MemberID != owners[i] || got[i].Amount != v[2+i] {
				t.Fatalf("line %d: SplitAmount(%d, %d)[%d] = %+v, want (%s, %d)",
					lines+1, amount, n, i, got[i], owners[i], v[2+i])
			}
		}
	}
	if lines < 1000 {
		t.Fatalf("member-split.tsv has only %d lines, want >= 1000", lines)
	}
}
