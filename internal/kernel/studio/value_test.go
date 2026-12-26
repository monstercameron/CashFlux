// SPDX-License-Identifier: MIT

package studio

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/figures"
)

func TestProblemOfNoValueOmitsExtraArg(t *testing.T) {
	p, _, _ := problemOf(&figures.Problem{Reason: figures.NoValue, Name: "networth_change_pct"})
	if p == nil {
		t.Fatal("expected problem for figures.NoValue")
	}
	if p.Code != ProblemNoValue {
		t.Errorf("Code = %q, want %q", p.Code, ProblemNoValue)
	}
	if len(p.Args) != 0 {
		t.Errorf("Args = %v, want empty (message has no format verb)", p.Args)
	}
	unk, _, _ := problemOf(&figures.Problem{Reason: figures.Unknown, Name: "foo"})
	if unk == nil || len(unk.Args) != 1 || unk.Args[0] != "foo" {
		t.Errorf("Unknown problem = %+v, want Args=[foo]", unk)
	}
}
