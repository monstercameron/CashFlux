// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package documents_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/documents"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

const (
	bankSays = "Date,Description,Amount,Status\n"
	pending  = "2026-07-06,HOTEL,-90.00,Pending\n"
	reverted = "2026-07-06,HOTEL,-90.00,Reverted\n2026-07-07,TAXI,-9.00,Completed\n"
)

// tookBack opens the review of a file in which the bank takes back what an earlier file had as pending.
func tookBack(t *testing.T, earlier, later string) (*webuitest.App, *webuitest.Screen) {
	t.Helper()
	f := household(t)
	area := documents.New(f.Kernel)
	if _, err := area.Read(t.Context(), "earlier", documents.File{Name: "June.csv", Data: []byte(bankSays + earlier), AccountID: "checking"}); err != nil {
		t.Fatal(err)
	}
	read, err := area.Review(t.Context(), "earlier")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := area.Add(t.Context(), "earlier", read.Stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := area.Read(t.Context(), "later", documents.File{Name: "July.csv", Data: []byte(bankSays + later), AccountID: "checking"}); err != nil {
		t.Fatal(err)
	}
	return f, f.Open(t, "/documents", "/documents?review=later", page.Page(area), page.Copy)
}

// The review names the payment that the bank took back, a person says that it goes, and Undo brings it back.
func TestAPaymentThatTheBankTookBackIsTakenOutByAPerson(t *testing.T) {
	f, s := tookBack(t, pending, reverted)
	const there = "The bank took this back. It is still in your books: HOTEL, −$90, Jul 6."
	shows(s, "The bank took back 1 payment that is still in your books.", there)
	s.Press("button", "Look")
	shows(s, "Keep it")
	s.Press("button", "Take it out")
	hides(s, "The bank took back 1 payment that is still in your books.")
	shows(s, "HOTEL, −$90, Jul 6, leaves your books with this import.", "Ask again")
	if got := booked(t, f); got != 2 {
		t.Fatalf("%d transactions before adding, not 2", got)
	}
	s.Press("button", "Add 1 transaction")
	shows(s, "Payments taken out because the bank took them back: 1.")
	if got := booked(t, f); got != 2 {
		t.Fatalf("%d transactions after adding, not 2", got)
	}
	s.Press("button", "Undo")
	s.WaitFor("the payment to be back", func() bool { return booked(t, f) == 2 && containsText(s, "Add 1 transaction") })
}

func TestAPaymentThatTheBankTookBackIsKept(t *testing.T) {
	_, s := tookBack(t, pending, reverted)
	s.Press("button", "Keep the payment: HOTEL")
	shows(s, "HOTEL, −$90, Jul 6, stays in your books.")
	s.Press("button", "Ask again: HOTEL")
	shows(s, "It is still in your books: HOTEL, −$90, Jul 6.")
}

func TestOfTwoAlikePaymentsNoneIsNamed(t *testing.T) {
	_, s := tookBack(t, pending+pending, reverted)
	shows(s, "More than one payment in your books can be the one.")
	hides(s, "Take it out")
}

// What goes along is said before anybody chooses, and no longer when the payment stays.
func TestTheReviewSaysWhatGoesAlongWithAPayment(t *testing.T) {
	back := documents.TookBack{Payment: &documents.Other{Name: "To savings", Amount: money.New(-90_00, "USD")}, Side: &documents.Other{Account: "Savings"}, Matched: true}
	stays, kept := back, back
	stays.SideStays, kept.Answer = true, documents.Leave
	const goes, remains, opens = "Its other side in Savings goes with it.", "Its other side in Savings stays", "that match opens again"
	for name, c := range map[string]struct {
		back       documents.TookBack
		says, hush []string
	}{
		"both sides go":        {back, []string{goes, opens}, []string{remains}},
		"the other side stays": {stays, []string{remains, opens}, []string{goes}},
		"the payment is kept":  {kept, []string{"stays in your books"}, []string{goes, remains, opens}},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fake{review: func(r documents.Review) documents.Review {
				r.Lines.Left = []documents.Line{{ID: "back", State: documents.StateLeft, Text: "To savings", Raw: "raw", CalledOff: "Reverted", TookBack: &c.back}}
				return r
			}}
			s := open(t, f, "/documents?review=june&line=back")
			shows(s, c.says...)
			for _, text := range c.hush {
				hides(s, text)
			}
		})
	}
}

// The file that calls the payment off came first. The older one asks before it books it.
func TestAnOlderFileAsksAboutAPaymentThatWasCalledOff(t *testing.T) {
	const row, add = "“Reverted” in June.csv", "Add 1 transaction"
	for answer, adds := range map[string]bool{"Leave it out": false, "Add it anyway": true} {
		t.Run(answer, func(t *testing.T) {
			f, s := tookBack(t, "2026-07-06,HOTEL,-90.00,Reverted\n", pending)
			shows(s, row)
			s.Press("button", "Next question")
			shows(s, "June.csv says “Reverted” for this payment, so your bank seems to have taken it back. Add it all the same?")
			s.Press("button", answer)
			hides(s, row)
			if adds {
				shows(s, add)
			} else {
				hides(s, add)
			}
			if got := booked(t, f); got != 1 {
				t.Errorf("%d transactions before adding, not 1", got)
			}
		})
	}
}
