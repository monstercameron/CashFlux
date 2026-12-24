// SPDX-License-Identifier: MIT

package figures

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// patience is far more than a formula needs, also on a slow computer with the race detector.
const patience = 5 * time.Second

// finishes works out a formula and checks that it ends soon, with a value that is not too long or with
// a problem that points into the formula.
func finishes(t *testing.T, book Book, source string) {
	t.Helper()
	shown := source
	if len(shown) > 200 {
		shown = shown[:200]
	}
	started := time.Now()
	v, p := calc(t, book, source)
	if took := time.Since(started); took > patience {
		t.Errorf("%q took %v", shown, took)
	}
	switch {
	case p != nil:
		if length := len([]rune(source)); p.Start < 0 || p.End < p.Start || p.End > length {
			t.Errorf("%q: the problem %v is between %d and %d", shown, p, p.Start, p.End)
		}
	case v.exact != nil && (v.exact.Num().BitLen() > mostBits || v.exact.Denom().BitLen() > mostBits):
		t.Errorf("%q gives a number of %d bits", shown, v.exact.Num().BitLen())
	}
}

// FuzzAFormulaAlwaysFinishes works out whatever somebody types.
func FuzzAFormulaAlwaysFinishes(f *testing.F) {
	for _, source := range []string{
		"", "income - expense", "1e400 * 1e400", "1e-400 / 3", "round(income / goals, 2)", "max(1, 2", "((((1))))", "payee == \"Café\"", "due > start",
		"-----1", "1 / nothing", "safediv(1, 0, 2)", "gone + 1", "é", "\"", "if(late, 1, 2)", "1 +\n\t2",
		strings.Repeat("(", 3000) + "1", strings.Repeat("-", 3000) + "1", strings.Repeat("1/3+", 8000) + "1", strings.Repeat("9", 32*1024), strings.Repeat("9", 32*1024+1),
		"1" + strings.Repeat("*1e300", 5000), strings.Repeat("max(1,", 1500) + "1" + strings.Repeat(")", 1500),
	} {
		f.Add(source)
	}
	f.Fuzz(func(t *testing.T, source string) { finishes(t, NewSet(household()), source) })
}

// TestAnyFormulaFinishes puts formulas together from everything a formula can hold, so that plain go
// test meets thousands of them, sound and broken.
func TestAnyFormulaFinishes(t *testing.T) {
	words := []string{
		"income", "expense", "assets", "nothing", "goals", "payee", "due", "late", "gone", "1", "0", "0.01", "1e300", "3", `"x"`, "+", "-", "*", "/", "%",
		"(", ")", ",", "<", ">=", "==", "!=", "and", "or", "not", "round(", "max(", "min(", "abs(", "if(", "safediv(", "floor(", "ceil(",
	}
	random := rand.New(rand.NewPCG(1, 2))
	book := NewSet(household())
	for range 20_000 {
		var source []string
		for range 1 + random.IntN(12) {
			source = append(source, words[random.IntN(len(words))])
		}
		finishes(t, book, strings.Join(source, " "))
	}
}

// TestFiguresThatBuildOnEachOtherFinish works out long rows of figures. Each names the one before it
// twice: working them out again for every name would take longer than anybody lives, and multiplying
// would double the length of the number each time.
func TestFiguresThatBuildOnEachOtherFinish(t *testing.T) {
	for _, op := range []string{"+", "*", "/"} {
		definitions := []Definition{{Name: "f0", Formula: "goals + 0.1"}}
		for i := range 400 {
			definitions = append(definitions, Definition{Name: fmt.Sprintf("f%d", i+1), Formula: fmt.Sprintf("f%d %s f%d", i, op, i)})
		}
		finishes(t, NewSet(household(), definitions...), "f400")
	}
	circle := []Definition{{Name: "c0", Formula: "c99 + 1"}}
	for i := range 99 {
		circle = append(circle, Definition{Name: fmt.Sprintf("c%d", i+1), Formula: fmt.Sprintf("c%d + c%d", i, i)})
	}
	if _, p := calc(t, NewSet(household(), circle...), "c50"); p == nil || p.Reason != Circle {
		t.Errorf("a circle of 100 figures gives %v", p)
	}
}
