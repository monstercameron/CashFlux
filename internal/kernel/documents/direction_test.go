// SPDX-License-Identifier: MIT

package documents

import (
	"slices"
	"strings"
	"testing"
)

func (h home) file(id, account, text string) Review {
	h.Helper()
	if _, err := h.s.Read(h.Context(), id, File{Name: id + ".csv", AccountID: account, Data: []byte(text)}); err != nil {
		h.Fatal(err)
	}
	return h.review(id)
}

func kindsOf(r Review) []QuestionKind {
	var out []QuestionKind
	for _, q := range r.Questions {
		out = append(out, q.Kind)
	}
	return out
}

func wordsAsked(r Review) (open, settled []string) {
	for _, q := range r.Questions {
		switch {
		case q.Kind != QuestionWord:
		case q.Open:
			open = append(open, q.Example)
		default:
			settled = append(settled, q.Example+" "+q.Chosen)
		}
	}
	return open, settled
}

const slangHead = "Date,Description,Direction,Amount\n"

// Each word that nobody knows is a question of its own. The answers are kept for the next file of the account.
func TestEachUnknownWordForTheDirectionIsAskedAbout(t *testing.T) {
	h := newHome(t)
	r := h.file("one", "checking", slangHead+"2026-06-13,SHOP,Zig,5.00\n2026-06-14,BOSS,Zag,70.00\n2026-06-15,CAFE,out,3.00\n")
	open, settled := wordsAsked(r)
	if !slices.Equal(open, []string{"Zig", "Zag"}) || !slices.Equal(settled, []string{"out out:out"}) || slices.Contains(kindsOf(r), QuestionSign) {
		t.Fatalf("asks about %v and knows %v; %v", open, settled, kindsOf(r))
	}
	_, err := h.s.Add(t.Context(), "one", r.Stamp)
	refused(t, err, ProblemOpen)
	_, err = h.s.Answer(t.Context(), "one", QuestionWord, "in:zog")
	refused(t, err, ProblemChoice)
	h.ok(h.s.Answer(t.Context(), "one", QuestionWord, "out:zig"))
	if open, _ = wordsAsked(h.review("one")); !slices.Equal(open, []string{"Zag"}) {
		t.Errorf("still asks about %v", open)
	}
	h.ok(h.s.Answer(t.Context(), "one", QuestionWord, "in:zag"))
	if r = h.review("one"); r.Sums.In.Amount != 70_00 || r.Sums.Out.Amount != 8_00 {
		t.Errorf("adds %+v", r.Sums)
	}
	h.add("one")
	h.want("checking 06-13 SHOP -5.00", "checking 06-14 BOSS 70.00", "checking 06-15 CAFE -3.00")
	r = h.file("two", "checking", slangHead+"2026-06-23,SHOP,ZIG,6.00\n")
	if open, settled = wordsAsked(r); open != nil || !slices.Equal(settled, []string{"ZIG out:zig"}) || r.Sums.Out.Amount != 6_00 {
		t.Errorf("the next file asks about %v and knows %v: %+v", open, settled, r.Sums)
	}
}

// Of a word that can be both, every line is a question.
func TestAWordThatCanBeBothLeavesItsLinesOpen(t *testing.T) {
	h := newHome(t)
	h.file("one", "checking", slangHead+"2026-06-13,SHOP,Zig,5.00\n2026-06-14,BOSS,in,70.00\n")
	h.ok(h.s.Answer(t.Context(), "one", QuestionWord, "either:zig"))
	r := h.review("one")
	if len(r.Lines.Need) != 1 || r.Lines.Need[0].Problem != UnreadableDirection || r.Counts.New != 1 {
		t.Fatalf("got %+v", r.Lines)
	}
	need := r.Lines.Need[0]
	h.ok(h.s.EditLine(t.Context(), "one", LineEdit{ID: need.ID, Day: need.Day, Text: "SHOP", Amount: usd(-5_00)}))
	r = h.review("one")
	if r.Counts.New != 2 || r.Sums.Out.Amount != 5_00 {
		t.Errorf("got %+v, %+v", r.Counts, r.Sums)
	}
}

// Where the file says the direction itself, a question that turns all lines around would contradict it.
func TestNoQuestionContradictsTheFile(t *testing.T) {
	const head = "Date,Description,Amount\n"
	for name, c := range map[string]struct {
		account, text string
		out, in       int64
		offered       bool
	}{
		"words":                 {"checking", "Datum;Omschrijving;Af Bij;Bedrag\n2026-06-13;WINKEL;Af;5,00\n2026-06-14;BAAS;Bij;70,00\n", 5_00, 70_00, false},
		"words on a card":       {"card", "Datum;Omschrijving;Af Bij;Bedrag\n2026-06-13;WINKEL;Af;50,00\n2026-06-14;WINKEL;Af;5,00\n2026-06-15;STORTING;Bij;20,00\n", 55_00, 20_00, false},
		"money in with a minus": {"card", "Date,Description,Debit,Credit\n2026-06-13,SHOP,5.00,\n2026-06-14,PAYMENT THANK YOU,,-70.00\n", 5_00, 70_00, false},
		"two plain columns":     {"checking", "Date,Description,Debit,Credit\n2026-06-13,SHOP,5.00,\n2026-06-14,BOSS,,70.00\n", 5_00, 70_00, true},
		"letters":               {"card", head + "2026-06-13,SHOP,5.00\n2026-06-14,PAYMENT THANK YOU,70.00 CR\n", 5_00, 70_00, false},
		"balances, checking":    {"checking", "Date,Description,Amount,Balance\n2026-06-13,SHOP,5.00,105.00\n2026-06-14,BOSS,-70.00,175.00\n2026-06-15,CAFE,1.00,174.00\n", 6_00, 70_00, false},
		"balances of a debt":    {"card", "Date,Description,Amount,Balance\n2026-06-13,SHOP,5.00,-105.00\n2026-06-14,THANK YOU,-70.00,-35.00\n2026-06-15,CAFE,1.00,-36.00\n", 6_00, 70_00, true},
		"what is owed":          {"card", "Date,Description,Amount,Balance\n2026-06-13,SHOP,5.00,105.00\n2026-06-14,THANK YOU,70.00,35.00\n2026-06-15,CAFE,1.00,36.00\n2026-06-16,CAFE,2.00,38.00\n", 3_00, 70_00, true},
		"signs":                 {"checking", head + "2026-06-13,SHOP,-5.00\n2026-06-14,BOSS,70.00\n", 5_00, 70_00, true},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHome(t)
			r := h.file("one", c.account, c.text)
			if got := slices.Contains(kindsOf(r), QuestionSign); got != c.offered {
				t.Errorf("the question about all lines is there: %v, want %v", got, c.offered)
			}
			if c.out+c.in > 0 && (r.Sums.Out.Amount != c.out || r.Sums.In.Amount != c.in) {
				t.Errorf("adds %v in and %v out, want %d and %d", r.Sums.In, r.Sums.Out, c.in, c.out)
			}
		})
	}
}

// The sections and the stated balances of a printed statement count, also after the import is stored.
func TestSectionsAndStatedBalancesOfAPrintedStatement(t *testing.T) {
	h := newHome(t)
	r := h.file("one", "checking", "First Bank\nJune 30, 2026\nBeginning balance $100.00\nDeposits\n06/05 PAYROLL 2,500.00\nWithdrawals\n06/02 RENT 1,300.00\n06/09 COFFEE 20.55\nEnding balance $1,279.45\nPage 1 of 1\n")
	if r.Counts.New != 3 || r.Sums.In.Amount != 2500_00 || r.Sums.Out.Amount != 1320_55 || slices.Contains(kindsOf(r), QuestionSign) {
		t.Errorf("got %+v, %+v, %v", r.Counts, r.Sums, kindsOf(r))
	}
	if r.Check == nil || r.Check.Start == nil || r.Check.Start.Amount != 100_00 || r.Check.End.Amount != 1279_45 || r.Check.Off != nil && r.Check.Off.Amount != 0 {
		t.Errorf("the check says %+v", r.Check)
	}
	// Without the sections, the two balances decide.
	r = h.file("two", "savings", "First Bank\nJune 30, 2026\nBeginning balance $100.00\n06/05 A 25.00\n06/06 B 13.00\nEnding balance $62.00\n")
	if r.Sums.Out.Amount != 38_00 || slices.Contains(kindsOf(r), QuestionSign) {
		t.Errorf("got %+v, %v", r.Sums, kindsOf(r))
	}
}

const wallet = "Completed Date,Description,Amount,Fee,State\n2026-06-13,SHOP,-5.00,0.50,COMPLETED\n2026-06-14,HOTEL,-90.00,0.00,REVERTED\n2026-06-15,TAXI,-9.00,0.00,DECLINED\n"

// What the bank called off is left out with its word, and a person can add it all the same.
func TestWhatTheBankCalledOffIsLeftOut(t *testing.T) {
	h := newHome(t)
	r := h.file("one", "checking", wallet)
	if r.Counts != (Counts{Lines: 3, New: 1, Left: 2}) || r.Lines.Left[0].CalledOff != "REVERTED" || r.Lines.Left[1].CalledOff != "DECLINED" || r.Sums.Out.Amount != 5_50 {
		t.Fatalf("got %+v, %+v", r.Counts, r.Sums)
	}
	taxi := r.Lines.Left[1].ID
	if r = h.decide("one", Decision{Kind: Separate}, taxi); r.Counts.New != 2 || r.Sums.Out.Amount != 14_50 {
		t.Errorf("added all the same: %+v, %+v", r.Counts, r.Sums)
	}
	if r = h.decide("one", Decision{Kind: Again}, taxi); r.Counts.Left != 2 {
		t.Errorf("taken back: %+v", r.Counts)
	}
	h.decide("one", Decision{Kind: Separate}, taxi)
	h.add("one")
	h.want("checking 06-13 SHOP -5.50", "checking 06-15 TAXI -9.00")
	if d := h.details("one"); len(d.Lines.Left) != 1 || d.Lines.Left[0].CalledOff != "REVERTED" {
		t.Errorf("the finished import says %+v", d.Lines.Left)
	}
	if r = h.file("two", "checking", wallet+"\n"); r.Counts.New != 0 || r.Counts.Here != 2 {
		t.Errorf("the same file again: %+v", r.Counts)
	}
}

// An earlier version left the fee out. Its lines are known again.
func TestAFeeDoesNotMakeALineAnotherOne(t *testing.T) {
	h := newHome(t)
	h.file("one", "checking", strings.ReplaceAll(wallet, "Fee", "Extra"))
	h.add("one")
	if r := h.file("two", "checking", wallet); r.Counts.Here != 1 || r.Counts.New != 0 {
		t.Errorf("got %+v", r.Counts)
	}
}

// A card is declined, and the same payment goes through a minute later. Whatever the order of the two in the
// files, the payment is booked once and the other line never.
func TestAPaymentThatWentThroughAfterItWasDeclined(t *testing.T) {
	const head = "Date,Description,Amount,Status\n"
	const declined, done = "2026-06-15,TAXI,-9.00,Declined\n", "2026-06-15,TAXI,-9.00,Completed\n"
	for name, files := range map[string][]string{
		"declined, then both":     {declined, done + declined, declined + done},
		"both, then one":          {done + declined, done, declined},
		"declined once more":      {done, done + declined + declined},
		"declined, then done":     {declined, done},
		"completed, then nothing": {done, declined},
	} {
		h := newHome(t)
		for i, lines := range files {
			id := string(rune('a' + i))
			r := h.file(id, "checking", head+lines)
			if n := strings.Count(lines, declined); r.Counts.Left != n || r.Counts.Need != 0 {
				t.Errorf("%s, file %s: %+v, want %d left out", name, id, r.Counts, n)
			}
			h.add(id)
		}
		if got := h.ledger(); !slices.Equal(got, []string{"checking 06-15 TAXI -9.00"}) {
			t.Errorf("%s: %v", name, got)
		}
	}
}
