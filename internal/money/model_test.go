// SPDX-License-Identifier: MIT

package money

import (
	"bufio"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// vectors calls check with the fields of each line of a file written by formal/lean/generate.
// The Lean definitions behind those files are the ones whose properties are proved.
func vectors(t *testing.T, name string, fields int, check func(fields []string)) {
	t.Helper()
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", name))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	lines := 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); lines++ {
		got := strings.Split(scanner.Text(), "\t")
		if len(got) != fields {
			t.Fatalf("%s line %d has %d fields, want %d", name, lines+1, len(got), fields)
		}
		check(got)
	}
	if lines < 1000 {
		t.Fatalf("%s has only %d lines", name, lines)
	}
}

func integers(t *testing.T, fields ...string) []int64 {
	t.Helper()
	out := make([]int64, len(fields))
	for i, field := range fields {
		n, err := strconv.ParseInt(field, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = n
	}
	return out
}

func TestRateMatchesTheProvedModel(t *testing.T) {
	vectors(t, "convert.tsv", 4, func(fields []string) {
		v := integers(t, fields...)
		rate, err := NewRate(v[1], v[2])
		if err != nil {
			t.Fatal(err)
		}
		if got, err := rate.Of(v[0], RoundHalfAwayFromZero); err != nil || got != v[3] {
			t.Errorf("%d × %d/%d = %d, %v; the model says %d", v[0], v[1], v[2], got, err, v[3])
		}
		if got, err := MulDiv(v[0], v[1], v[2], RoundHalfAwayFromZero); err != nil || got != v[3] {
			t.Errorf("MulDiv(%d, %d, %d) = %d, %v; the model says %d", v[0], v[1], v[2], got, err, v[3])
		}
	})
}

func TestAllocateMatchesTheProvedModel(t *testing.T) {
	vectors(t, "allocate.tsv", 3, func(fields []string) {
		total := integers(t, fields[0])[0]
		weights := integers(t, strings.Split(fields[1], ",")...)
		want := integers(t, strings.Split(fields[2], ",")...)
		for _, sign := range []int64{1, -1} {
			got, err := Allocate(sign*total, weights)
			if err != nil {
				t.Fatalf("Allocate(%d, %v): %v", sign*total, weights, err)
			}
			for i := range want {
				if got[i] != sign*want[i] {
					t.Errorf("Allocate(%d, %v) = %v; the model says %v", sign*total, weights, got, want)
					break
				}
			}
		}
	})
}

func TestRootMatchesTheProvedModel(t *testing.T) {
	vectors(t, "root.tsv", 4, func(fields []string) {
		v := integers(t, fields[:3]...)
		rate, err := NewRate(v[0], v[1])
		if err != nil {
			t.Fatal(err)
		}
		root, err := rate.Root(int(v[2]))
		if err != nil {
			t.Fatal(err)
		}
		got := new(big.Int)
		if root.Sign() != 0 {
			got.Mul(root.num, powerOfTen(rootPlaces)).Quo(got, root.den)
		}
		if got.String() != fields[3] {
			t.Errorf("root %d of %d/%d = %s, the model says %s", v[2], v[0], v[1], got, fields[3])
		}
	})
}
