// SPDX-License-Identifier: MIT

package documents

import (
	"strings"
	"testing"
	"time"
)

// cutAfter returns a text up to the end of a part of it.
func cutAfter(t *testing.T, text, part string) string {
	t.Helper()
	at := strings.Index(text, part)
	if at < 0 {
		t.Fatalf("%q is not in %q", part, text)
	}
	return text[:at+len(part)]
}

func (h home) open(id, name, text string) Review {
	h.Helper()
	if _, err := h.s.Read(h.Context(), id, File{Name: name, Data: []byte(text)}); err != nil {
		h.Fatal(err)
	}
	return h.review(id)
}

func TestABankFileThatEndsTooEarlyIsAskedAbout(t *testing.T) {
	h := newHome(t)
	whole := bankFile(ofxAccount("999", "7.00", ofxLine("a", "20260613", "-5.00", "SHOP"), ofxLine("b", "20260614", "-1200.50", "RENT")))
	h.open("cut", "cut.ofx", cutAfter(t, whole, "<TRNAMT>-1200"))
	h.ok(h.s.Answer(t.Context(), "cut", QuestionAccount, "savings"))
	r := h.review("cut")
	q := question(t, r, QuestionEnd)
	if !q.Open || q.Example != "2026-06-13" || q.Older || len(q.Options) != 1 || q.Options[0].ID != Accept || !r.Asks || r.Counts != (Counts{Lines: 1, New: 1}) {
		t.Fatalf("got %+v, %+v", q, r.Row)
	}
	if !r.To.Equal(on(time.June, 13)) {
		t.Errorf("the file is said to cover the days to %v", r.To)
	}
	_, err := h.s.Add(t.Context(), "cut", r.Stamp)
	refused(t, err, ProblemOpen)
	_, err = h.s.Answer(t.Context(), "cut", QuestionEnd, Yes)
	refused(t, err, ProblemChoice)
	h.ok(h.s.Answer(t.Context(), "cut", QuestionEnd, Accept))
	if q = question(t, h.review("cut"), QuestionEnd); q.Open || q.Chosen != Accept || q.Example != "2026-06-13" {
		t.Errorf("got %+v", q)
	}
	h.add("cut")
	h.want("savings 06-13 SHOP -5.00")
	// The whole file brings the rest. One that ends too early is asked about again.
	if r = h.open("whole", "whole.ofx", whole); r.AccountID != "savings" || r.Counts != (Counts{Lines: 2, New: 1, Here: 1}) || r.Asks || !r.To.Equal(on(time.June, 30)) {
		t.Errorf("got %+v, %+v", r.Row, r.Questions)
	}
	if q = question(t, h.open("again", "again.ofx", cutAfter(t, whole, "RENT</STMTTRN>")), QuestionEnd); !q.Open || q.Example != "2026-06-14" {
		t.Errorf("got %+v", q)
	}
	_, err = h.s.Read(t.Context(), "none", File{Name: "none.ofx", Data: []byte(cutAfter(t, whole, "<TRNAMT>-5"))})
	refused(t, err, ProblemDamaged)
}

func TestTheLastOfSeveralAccountsIsAskedAbout(t *testing.T) {
	h := newHome(t)
	whole := bankFile(ofxAccount("111", "7.00", ofxLine("a", "20260613", "-5.00", "SHOP")), ofxAccount("222", "7.00", ofxLine("b", "20260614", "-6.00", "CAFE")))
	asked := func(id string) bool {
		for _, q := range h.review(id).Questions {
			if q.Kind == QuestionEnd {
				return true
			}
		}
		return false
	}
	h.open("second", "second.ofx", cutAfter(t, whole, "CAFE</STMTTRN>"))
	if asked("second") || !asked("second-2") {
		t.Error("the account that is whole is asked about, or the other is not")
	}
	// The second account has no whole line, so there is no import of it to ask on.
	if h.open("first", "first.ofx", cutAfter(t, whole, "<TRNAMT>-6")); !asked("first") {
		t.Error("nothing is asked about the missing account")
	}
	// A table that has one account after the other, and one that mixes them.
	table := "Account,Date,Description,Amount\nJoint,2026-06-13,SHOP,-5.00\nHoliday,2026-06-14,CAFE,-6.00\n"
	h.open("apart", "apart.csv", table+"Holi")
	if asked("apart") || !asked("apart-2") || h.review("apart-2").Counts.Lines != 2 {
		t.Errorf("got %+v", h.review("apart-2").Lines)
	}
	h.open("mixed", "mixed.csv", table+"Joint,2026-06-15,BUS,-3.00\nHoliday,2026-06-1")
	if !asked("mixed") || !asked("mixed-2") {
		t.Error("an account that may miss lines is not asked about")
	}
}

func TestATableThatEndsTooEarlyIsAskedAbout(t *testing.T) {
	h := newHome(t)
	// The day would be one of 2020, and the amount another one.
	r := h.read("old", "checking", "06/15/2026,SHOP,-5.00\n06/14/2026,CAFE,-6.00\n06/13/20")
	q := question(t, r, QuestionEnd)
	if !q.Open || q.Example != "2026-06-14" || !q.Older || r.Counts != (Counts{Lines: 3, New: 2, Need: 1}) || r.Lines.Need[0].Doubt != DoubtUnreadable {
		t.Fatalf("got %+v, %+v", q, r.Lines)
	}
	h.ok(h.s.Answer(t.Context(), "old", QuestionEnd, Accept))
	h.ok(h.s.Decide(t.Context(), "old", Decision{Kind: Leave}, r.Lines.Need[0].ID))
	h.add("old")
	h.want("checking 06-14 CAFE -6.00", "checking 06-15 SHOP -5.00")
	// While day and month are not told apart, there is no day to name.
	r = h.receipt("open", "Date,Description,Amount\n03/04/2026,SHOP,-5.00\n03/05/2026,CA", File{Name: "open.csv", AccountID: "savings"})
	if q = question(t, r, QuestionEnd); !q.Open || q.Example != "" {
		t.Errorf("got %+v", q)
	}
	h.ok(h.s.Answer(t.Context(), "open", QuestionOrder, "2026-04-03"))
	if q = question(t, h.review("open"), QuestionEnd); q.Example != "2026-04-03" {
		t.Errorf("got %+v", q)
	}
	h.ok(h.s.Answer(t.Context(), "open", QuestionAccount, "checking"))
	if q = question(t, h.review("open"), QuestionEnd); !q.Open {
		t.Errorf("an answer about another file counts for this one: %+v", q)
	}
}
