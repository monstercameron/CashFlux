// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package documents_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/documents"
)

// A line of which the file does not say whether money came or went has a button for each, and neither stands out: the other
// lines of this file went out, and this one is the only deposit.
func TestALineWithoutADirectionIsAnsweredWithAButton(t *testing.T) {
	f := household(t)
	s := f.Open(t, "/documents", "/documents?open=new&account=checking", page.Page(documents.New(f.Kernel)), page.Copy)
	s.Fill("Lines from your bank, a receipt or an order",
		"Date,Description,Amount,Balance\n2026-07-06,ACME,2000.00,2100.00\n2026-07-07,Corner Market,45.00,2055.00\n2026-07-08,City Power,900.00,1155.00\n")
	s.Press("button", "Read this text")
	s.Press("button", "Next question")
	shows(s, "The file does not say whether $2,000 came in or went out. Which was it?", "It went out")
	in, _ := s.Find("button", "It came in").Attr("class")
	if out, _ := s.Find("button", "It went out").Attr("class"); in == "" || in != out {
		t.Errorf("the buttons are drawn as %q and %q, want them alike", in, out)
	}
	s.Press("button", "It came in")
	s.Press("button", "Add 3 transactions")
	s.WaitFor("three more payments", func() bool { return booked(t, f) == 4 })
	for _, x := range kerneltest.All(t, f.Fixture, kernel.Transactions) {
		if x.Desc == "ACME" && x.Amount.Amount != 2000_00 {
			t.Errorf("booked as %v", x.Amount)
		}
	}
}

func TestZeroAmountShowsSpecificMessage(t *testing.T) {
	zero := money.New(0, "USD")
	f := &fake{
		review: func(r documents.Review) documents.Review {
			r.Lines.Need = []documents.Line{{
				ID: "z1", State: documents.StateNeed, Doubt: documents.DoubtUnreadable,
				Problem: documents.UnreadableAmount, Amount: &zero, Raw: "2026-03-01,Zero,0.00",
			}}
			return r
		},
	}
	s := open(t, f, "/documents?open=june")
	s.WaitFor("zero amount wording", func() bool { return containsText(s, "The amount is zero.") })
}
