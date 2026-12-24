// SPDX-License-Identifier: MIT

package statement

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The file is written by formal/lean/generate/Documents.lean, whose definitions are the ones the
// properties are proved about.
func TestChecksMatchTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "import-checks.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	number := func(text string) int64 {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	lines, broken := 0, 0
	for line := range strings.Lines(string(raw)) {
		parts := strings.Split(strings.TrimSpace(line), "\t")
		if len(parts) != 7 {
			t.Fatalf("%q has %d fields", line, len(parts))
		}
		var steps []Step
		var amounts []int64
		for _, step := range strings.Split(parts[0], ",") {
			amount, balance, _ := strings.Cut(step, ":")
			steps = append(steps, Step{number(amount), number(balance)})
			amounts = append(amounts, number(amount))
		}
		first, _ := Breaks(steps)
		off, errOff := Off(number(parts[2]), number(parts[3]), amounts)
		in, out, errFlows := Flows(amounts)
		if errOff != nil || errFlows != nil || int64(first) != number(parts[1]) || off != number(parts[4]) || in != number(parts[5]) || out != number(parts[6]) {
			t.Errorf("%q: got break %d, off %d, in %d, out %d", line, first, off, in, out)
		}
		if lines++; first > 0 {
			broken++
		}
	}
	if lines < 900 || broken < 100 {
		t.Errorf("only %d lines, %d with a gap", lines, broken)
	}
}

func TestSumsThatDoNotFit(t *testing.T) {
	if _, err := Off(math.MaxInt64, 0, []int64{1}); err == nil {
		t.Error("a sum wrapped around")
	}
	for _, amounts := range [][]int64{{math.MaxInt64, 1}, {math.MinInt64}} {
		if _, _, err := Flows(amounts); err == nil {
			t.Errorf("%v wrapped around", amounts)
		}
	}
	if first, count := Breaks([]Step{{0, math.MaxInt64}, {1, math.MinInt64}}); first != 2 || count != 1 {
		t.Errorf("got %d, %d", first, count)
	}
}
