// SPDX-License-Identifier: MIT

package documents

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// bankLine is a line of an OFX file.
func bankLine(d int, amount, number, name string) string {
	return "<STMTTRN><TRNTYPE>OTHER<DTPOSTED>" + on(time.June, d).Format("20060102") + "<TRNAMT>" + amount + "<FITID>" + number + "<NAME>" + name + "</STMTTRN>"
}

func (h home) readBank(id, account string, lines ...string) Review {
	h.Helper()
	text := "OFXHEADER:100\n\n<OFX><SIGNONMSGSRSV1></SIGNONMSGSRSV1><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>USD<BANKACCTFROM><ACCTID>9</BANKACCTFROM><BANKTRANLIST>"
	for _, l := range lines {
		text += l
	}
	if _, err := h.s.Read(h.Context(), id, File{Name: id + ".ofx", AccountID: account, Data: []byte(text + "</BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>")}); err != nil {
		h.Fatal(err)
	}
	return h.review(id)
}

func (h home) counts(where string, got, want Counts) {
	h.Helper()
	if got != want {
		h.Errorf("%s: got %+v, want %+v", where, got, want)
	}
}

// A file in another format has the lines of the first one, whatever became of their payments.
func TestAFileOfAnotherFormatKnowsTheLines(t *testing.T) {
	h := newHome(t)
	h.typed("hand", on(time.June, 13), "Landlord", -900_00)
	r := h.read("csv", "checking", "06/15/2026,RENT MARKET ST,-900.00\n06/18/2026,TEA,-4.00\n06/18/2026,TEA,-4.00\n06/19/2026,GYM,-30.00\n06/20/2026,BUS,-1.00\n")
	h.decide("csv", Decision{Kind: Same}, r.Lines.Need[0].ID)
	h.decide("csv", Decision{Kind: Leave}, r.Lines.New[3].ID)
	h.add("csv")
	gym := h.details("csv").Lines.New[2].TransactionID
	h.change("hand", func(x *domain.Transaction) {
		x.Date, x.Desc, x.Amount = on(time.March, 1), "Rent", money.New(-905_00, "USD")
	})
	h.change(gym, nil)

	r = h.readBank("ofx", "checking", bankLine(15, "-900.00", "1", "RENT MARKET ST"), bankLine(18, "-4.00", "2", "TEA"), bankLine(18, "-4.00", "3", "TEA"),
		bankLine(18, "-4.00", "4", "TEA"), bankLine(19, "-30.00", "5", "GYM"), bankLine(20, "-1.00", "6", "BUS"))
	h.counts("the other format", r.Counts, Counts{Lines: 6, New: 1, Here: 3, Left: 1, Need: 1})
	if r.Lines.Here[0].TransactionID != "hand" || r.Lines.Need[0].Doubt != DoubtDeleted || r.Lines.New[0].Text != "TEA" || r.Lines.Left[0].Text != "BUS" {
		t.Errorf("got %+v", r.Lines)
	}
	// What an earlier file had is no payment of its own.
	_, err := h.s.Decide(t.Context(), "ofx", Decision{Kind: Separate}, r.Lines.Here[0].ID)
	refused(t, err, ProblemDecision)
}

// Where the days of two formats differ, a person is asked. In files of one format they never do, unless
// the first day is in the new file as well and has nothing.
func TestAnotherDayIsAskedAbout(t *testing.T) {
	h := newHome(t)
	h.read("csv", "checking", "06/15/2026,BUS,-2.50\n")
	h.add("csv")
	first := h.details("csv").Lines.New[0].TransactionID
	h.change(first, func(x *domain.Transaction) { x.Date = on(time.June, 28) })

	r := h.readBank("ofx", "checking", bankLine(17, "-2.50", "1", "BUS"))
	if r.Counts.Need != 1 || r.Lines.Need[0].Doubt != DoubtSame || r.Lines.Need[0].Others[0].TransactionID != first {
		t.Fatalf("another format: got %+v", r.Lines)
	}
	if r = h.decide("ofx", Decision{Kind: Same}, r.Lines.Need[0].ID); r.Counts.Here != 1 {
		t.Errorf("got %+v", r.Counts)
	}
	h.ok(h.s.Discard(t.Context(), "ofx"))
	h.counts("the next file of the same format", h.read("next", "checking", "06/16/2026,BUS,-2.50\n").Counts, Counts{Lines: 1, New: 1})
	h.counts("one that has nothing on that day", h.read("over", "checking", "06/14/2026,TEA,-1.00\n06/16/2026,BUS,-2.50\n").Counts, Counts{Lines: 2, New: 1, Need: 1})
	// It was moved to the day of another payment, which must not get lost.
	r = h.read("day", "checking", "06/28/2026,BUS,-2.50\n")
	h.counts("the day it was moved to", r.Counts, Counts{Lines: 1, Need: 1})
}

// What a person corrected in a review is known by what the file says, too.
func TestACorrectedLineIsKnownInAnotherFormat(t *testing.T) {
	h := newHome(t)
	h.read("csv", "checking", "06/15/2026,RNT,-90.00\n")
	amount := money.New(-900_00, "USD")
	h.ok(h.s.EditLine(t.Context(), "csv", LineEdit{ID: h.review("csv").Lines.New[0].ID, Day: on(time.June, 3), Text: "Rent", Amount: &amount}))
	h.add("csv")
	h.counts("what the file says", h.readBank("a", "checking", bankLine(15, "-90.00", "1", "RNT")).Counts, Counts{Lines: 1, Here: 1})
	h.counts("what it was corrected to", h.readBank("b", "checking", bankLine(3, "-900.00", "2", "RENT")).Counts, Counts{Lines: 1, Here: 1})
}

// A person who says that a line is another payment has seen one that it could be. The next one is asked
// about as well, and not booked without a word.
func TestSeparateIsSaidOfWhatWasShown(t *testing.T) {
	h := newHome(t)
	h.typed("one", on(time.June, 15), "Mine", -2_50)
	h.typed("two", on(time.June, 17), "Mine", -2_50)
	r := h.read("csv", "checking", "06/15/2026,BUS,-2.50\n")
	for _, want := range []string{"one", "two"} {
		if len(r.Lines.Need) != 1 || r.Lines.Need[0].Others[0].TransactionID != want {
			t.Fatalf("want a question about %s: %+v", want, r.Lines)
		}
		if want == "one" && len(r.Lines.Need[0].Others) == 2 { // it was shown beside the first one
			break
		}
		r = h.decide("csv", Decision{Kind: Separate}, r.Lines.Need[0].ID)
	}
}
