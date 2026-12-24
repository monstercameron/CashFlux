// SPDX-License-Identifier: MIT

package formula

import "testing"

// TestParse_Spans checks that every part of a formula says where it stands, so that an editor can
// mark it.
func TestParse_Spans(t *testing.T) {
	const src = `max((a + 1.50) * -b, "é") >= c`
	root, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	var walk func(Node)
	walk = func(n Node) {
		span := whereIs(n)
		got = append(got, src[span.Start:span.End])
		switch v := n.(type) {
		case Unary:
			walk(v.X)
		case Binary:
			walk(v.L)
			walk(v.R)
		case Call:
			for _, a := range v.Args {
				walk(a)
			}
		case NumberLit:
			if v.Text != "1.50" {
				t.Errorf("text of the number is %q", v.Text)
			}
		}
	}
	walk(root)
	want := []string{src, `max((a + 1.50) * -b, "é")`, `(a + 1.50) * -b`, `(a + 1.50)`, "a", "1.50", "-b", "b", `"é"`, "c"}
	if len(got) != len(want) {
		t.Fatalf("got %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("part %d is %q, want %q", i, got[i], want[i])
		}
	}
	for _, src := range []string{"(1)", `("a")`, "(-a)", "(sum(1))"} {
		if n, err := Parse(src); err != nil || whereIs(n) != (Span{0, len(src)}) {
			t.Errorf("%s: %+v, %v", src, n, err)
		}
	}
	if whereIs(nil) != (Span{}) || at(nil, Span{1, 2}) != nil {
		t.Error("what is no node has no place")
	}
}
