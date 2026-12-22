// SPDX-License-Identifier: MIT

package allocate

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestShareMatchesTheProvedModel reads the numbers that formal/lean/generate/AllocationShare.lean wrote.
func TestShareMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "allocate-share.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	numbers := func(field string) (out []int64) {
		for _, text := range strings.Split(field, ",") {
			n, err := strconv.ParseInt(text, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, n)
		}
		return out
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(raw), "\r", "")), "\n")
	if len(lines) != 1500 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		amount, weights, most := numbers(fields[0])[0], numbers(fields[1]), numbers(fields[2])
		parts := make([]Part, len(most))
		for i := range most {
			parts[i] = Part{Weight: weights[i], Most: most[i]}
		}
		given := slices.Clone(parts)
		each, rest, err := Each(amount, parts)
		if err != nil || !slices.Equal(each, numbers(fields[3])) || sum(each)+rest != amount || !slices.Equal(parts, given) {
			t.Fatalf("%s: got %v, rest %d, %v", line, each, rest, err)
		}
		order, rest := InOrder(amount, most)
		if !slices.Equal(order, numbers(fields[4])) || sum(order)+rest != amount {
			t.Fatalf("%s: one after the other got %v, rest %d", line, order, rest)
		}
	}
}

func sum(amounts []int64) (total int64) {
	for _, a := range amounts {
		total += a
	}
	return total
}

func TestShareAtTheEdges(t *testing.T) {
	for name, tt := range map[string]struct {
		amount int64
		parts  []Part
		want   []int64
		rest   int64
	}{
		"nobody":                  {500, nil, []int64{}, 500},
		"nothing":                 {0, []Part{{1, NoLimit}}, []int64{0}, 0},
		"less than nothing":       {-5, []Part{{1, NoLimit}}, []int64{0}, 0},
		"everything there is":     {NoLimit, []Part{{100, NoLimit}, {0, NoLimit}}, []int64{NoLimit, 0}, 0},
		"no weight at all":        {5, []Part{{0, NoLimit}, {0, NoLimit}}, []int64{3, 2}, 0},
		"the light one after all": {500, []Part{{9, 100}, {0, NoLimit}}, []int64{100, 400}, 0},
		"all full":                {500, []Part{{9, 100}, {1, 50}}, []int64{100, 50}, 350},
		"a cent at a time":        {100, []Part{{1, NoLimit}, {1, NoLimit}, {1, NoLimit}}, []int64{34, 33, 33}, 0},
	} {
		got, rest, err := Each(tt.amount, tt.parts)
		if err != nil || !slices.Equal(got, tt.want) || rest != tt.rest {
			t.Errorf("%s: got %v, rest %d, %v", name, got, rest, err)
		}
	}
	if _, _, err := Each(5, []Part{{-1, NoLimit}, {2, NoLimit}}); err == nil {
		t.Error("a weight below zero was accepted")
	}
}
