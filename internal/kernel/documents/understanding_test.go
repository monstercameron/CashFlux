// SPDX-License-Identifier: MIT

package documents

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
)

// stated is an account of a statement as a service answers it. A row is "day text amount category" with
// bars between.
type stated struct {
	name, number, from, to, start, end string
	rows                               []string
}

func answerOf(accounts ...stated) string {
	texts := make([]string, len(accounts))
	for i, a := range accounts {
		rows := make([]string, len(a.rows))
		for j, row := range a.rows {
			c := strings.Split(row, "|")
			rows[j] = fmt.Sprintf(`{"day":%q,"text":%q,"amount":%q,"category":%q,"currency":""}`, c[0], c[1], c[2], c[3])
		}
		texts[i] = fmt.Sprintf(`{"name":%q,"number":%q,"currency":"USD","from":%q,"to":%q,"balance_at_start":%q,"balance_at_end":%q,"rows":[%s]}`,
			a.name, a.number, a.from, a.to, a.start, a.end, strings.Join(rows, ","))
	}
	return `{"kind":"statement","shop":"","day":"","total":"","currency":"","rows":[],"accounts":[` + strings.Join(texts, ",") + "]}"
}

// juneStated is a statement that adds up.
func juneStated() stated {
	return stated{name: "Everyday", number: "", from: "2026-06-01", to: "2026-06-30", start: "1000.00", end: "2094.50",
		rows: []string{"2026-06-15|RENT|-900.00|Home", "2026-06-16|COFFEE|-5.50|Food", "2026-06-30|PAY|2000.00|"}}
}

var juneFile = pdfOf("Statement 06/01/2026 to 06/30/2026", "06/15 RENT -900.00", "06/16 COFFEE -5.50")

// drop reads a PDF on the device.
func (h home) drop(id, account string, data []byte) Outcome {
	h.Helper()
	out, err := h.s.Read(h.Context(), id, File{Name: id + ".pdf", Data: data, AccountID: account})
	if err != nil {
		h.Fatal(err)
	}
	return out
}

func (h home) smart(id string) Outcome {
	h.Helper()
	out, err := h.s.ReadWithService(h.Context(), id, h.offer(id, AskRead).Agreed)
	if err != nil {
		h.Fatal(err)
	}
	return out
}

// kept reports whether the file of an import is still there.
func (h home) kept(id string) bool {
	h.Helper()
	there := false
	_, err := kernel.Query(h.Context(), h.Kernel, func(r kernel.Reader) (string, error) {
		text, ok, err := kernel.Value(r, kernel.Values, fileName(id))
		there = ok && text != ""
		return "", err
	})
	if err != nil {
		h.Fatal(err)
	}
	return there
}

// A statement that the device can read is read there at once, and by a service when a person wants that.
func TestAStatementIsReadHereOrByAService(t *testing.T) {
	h, s := newHome(t).withService()
	out := h.drop("june", "checking", juneFile)
	if out.NeedsService || !out.ServiceToo || len(s.got) != 0 {
		t.Fatalf("got %+v, %d requests", out, len(s.got))
	}
	here := h.review("june")
	if here.Counts != (Counts{Lines: 2, New: 2}) || here.ReadBy != "" || !here.ReadsAgain {
		t.Fatalf("got %+v", here.Row)
	}
	h.ok(h.s.Categorize(t.Context(), "june", "food", "2"))
	if o := h.offer("june", AskRead); !o.Read || o.Lines != 2 || o.Answered != 1 || o.Picture || o.Size != int64(len(juneFile)) {
		t.Errorf("got %+v", o)
	}
	s.answer = answerOf(juneStated())
	if out = h.smart("june"); out.Others != 0 || out.ImportID != "june" {
		t.Errorf("got %+v", out)
	}
	if got := s.got[0]; got.MIME != "application/pdf" || string(got.Data) != string(juneFile) || got.Careful || !strings.Contains(got.Texts, "2026-07-01") {
		t.Errorf("sent %s, careful %v, %q", got.MIME, got.Careful, got.Texts)
	}
	r := h.review("june")
	if r.Counts != (Counts{Lines: 3, New: 3}) || r.AccountID != "checking" || r.ReadBy != "OpenAI" || len(r.Columns) != 0 || r.Check == nil || r.Check.Off == nil || !r.Check.Off.IsZero() ||
		!r.From.Equal(on(6, 1)) || !r.To.Equal(on(6, 30)) || r.Lines.New[1].ProposedCategory != "Food" || r.Lines.New[1].CategoryID != "" {
		t.Fatalf("got %+v, %+v", r.Row, r.Lines.New)
	}
	for _, q := range r.Questions {
		if q.Open {
			t.Errorf("it asks about %s", q.Kind)
		}
	}
	if o := h.offer("june", AskRead); !o.Read || o.Answered != 0 {
		t.Errorf("got %+v", o)
	}
	h.smart("june") // once more, with more thought
	if len(s.got) != 2 || !s.got[1].Careful {
		t.Errorf("%d requests", len(s.got))
	}
	h.add("june")
	booked := []string{"checking 06-15 RENT -900.00", "checking 06-16 COFFEE -5.50", "checking 06-30 PAY 2000.00"}
	h.want(booked...)
	if h.kept("june") {
		t.Error("the file is still kept")
	}
	if d := h.details("june"); d.ReadBy != "OpenAI" {
		t.Errorf("read by %q", d.ReadBy)
	}
	h.ok(h.s.TakeBack(t.Context(), "june", ChangedAsk))
	h.want()
}

// Undoing a reading brings the earlier one back, and undoing that the import was added brings its file back.
func TestAReadingIsUndone(t *testing.T) {
	h, s := newHome(t).withService()
	h.drop("june", "checking", juneFile)
	here := h.review("june")
	s.answer = answerOf(juneStated())
	out := h.smart("june")
	h.ok(h.Kernel.Undo(t.Context(), out.Receipt))
	if got := h.review("june"); !reflect.DeepEqual(got, here) {
		t.Errorf("got\n%+v\nwant\n%+v", got, here)
	}
	h.smart("june")
	added, err := h.s.Add(t.Context(), "june", h.review("june").Stamp)
	h.ok(added, err)
	h.ok(h.Kernel.Undo(t.Context(), added))
	h.want()
	if r := h.review("june"); !r.ReadsAgain || !h.kept("june") {
		t.Errorf("it cannot be read again: %+v", r.Row)
	}
	h.ok(h.s.Discard(t.Context(), "june"))
	if h.kept("june") {
		t.Error("the file stayed")
	}
}

// Without a service nobody is asked whether to send a file that was read.
func TestNothingIsOfferedWithoutAService(t *testing.T) {
	h, s := newHome(t).withService()
	for blocked, want := range map[aidesk.Blocked]bool{BlockedKey: false, BlockedOff: false, BlockedOffline: true, "": true} {
		s.terms.Blocked = blocked
		id := "file" + string(blocked)
		if out := h.drop(id, "checking", pdfOf("Statement 06/01/2026 to 06/30/2026", "06/15 "+strings.ToUpper(id)+" -9.00")); out.ServiceToo != want || out.NeedsService {
			t.Errorf("%q: got %+v", blocked, out)
		}
	}
	if out, err := h.s.Read(t.Context(), "table", File{Name: "june.csv", Data: []byte("Date,Description,Amount\n" + june), AccountID: "checking"}); err != nil || out.ServiceToo {
		t.Errorf("a table: %+v, %v", out, err)
	}
	if r := h.review("table"); r.ReadsAgain || h.kept("table") {
		t.Error("a table is kept")
	}
}

// One statement of a bank often has several accounts. Their lines are never booked in one.
func TestAStatementOfSeveralAccounts(t *testing.T) {
	h, s := newHome(t).withService()
	h.drop("june", "", juneFile)
	savings := stated{name: "SAVINGS", from: "2026-06-01", to: "2026-06-30", start: "0.00", end: "0.25", rows: []string{"2026-06-30|INTEREST|0.25|"}}
	first := juneStated()
	first.name = "checking"
	s.answer = answerOf(first, savings)
	if out := h.smart("june"); out.Others != 1 {
		t.Fatalf("got %+v", out)
	}
	one, two := h.review("june"), h.review("june-2")
	if one.AccountID != "checking" || two.AccountID != "savings" || one.Counts.New != 3 || two.Counts.New != 1 || one.ReadsAgain || two.ReadsAgain || h.kept("june") {
		t.Fatalf("got %+v and %+v", one.Row, two.Row)
	}
	h.add("june")
	h.add("june-2")
	h.want("checking 06-15 RENT -900.00", "checking 06-16 COFFEE -5.50", "checking 06-30 PAY 2000.00", "savings 06-30 INTEREST 0.25")
	// The file is known, with both.
	if out := h.drop("again", "", juneFile); out.ImportID != "june" && out.ImportID != "june-2" || out.Known.IsZero() || out.Others != 1 {
		t.Errorf("got %+v", out)
	}
	h.ok(h.s.TakeBack(t.Context(), "june-2", ChangedAsk))
	h.want("checking 06-15 RENT -900.00", "checking 06-16 COFFEE -5.50", "checking 06-30 PAY 2000.00")
}

// Whatever goes wrong between sending a file and saving what came back, the import is as it was, and can be
// read again. Nothing of an answer is ever there without the rest.
func TestAReadingIsThereAsAWholeOrNotAtAll(t *testing.T) {
	stop := errors.New("nothing can be saved")
	two := answerOf(juneStated(), stated{name: "Savings", rows: []string{"2026-06-30|INTEREST|0.25|"}})
	for name, c := range map[string]struct {
		answer string
		err    error
		before func(home)
		code   string // of the problem, or none for stop
	}{
		"saving breaks off":      {two, nil, func(h home) { h.Store.BeforeCommit(func() { h.Store.FailCommits(stop) }) }, ""},
		"half an answer":         {two[:len(two)-40], nil, nil, ProblemAnswer},
		"an answer without rows": {answerOf(stated{name: "Checking"}), nil, nil, ProblemAnswer},
		"too long for an answer": {"", aidesk.ErrLong, nil, ProblemLong},
		"no credit":              {"", aidesk.ErrCredit, nil, ProblemCredit},
	} {
		t.Run(name, func(t *testing.T) {
			h, s := newHome(t).withService()
			h.drop("june", "checking", juneFile)
			h.ok(h.s.Categorize(t.Context(), "june", "food", "2"))
			before := h.review("june")
			agreed := h.offer("june", AskRead).Agreed
			s.answer, s.err = c.answer, c.err
			if c.before != nil { // The cost is booked first, in a commit of its own.
				s.before = func() { c.before(h) }
			}
			_, err := h.s.ReadWithService(t.Context(), "june", agreed)
			h.Store.BeforeCommit(nil)
			h.Store.FailCommits(nil)
			if c.code == "" {
				if !errors.Is(err, stop) {
					t.Errorf("got %v", err)
				}
			} else {
				refused(t, err, c.code)
			}
			if after := h.review("june"); !reflect.DeepEqual(after, before) || !h.kept("june") {
				t.Errorf("got\n%+v\nwant\n%+v", after, before)
			}
			if _, err := h.s.Review(t.Context(), "june-2"); !errors.Is(err, kernel.ErrNotFound) {
				t.Errorf("a part of the answer is there: %v", err)
			}
			h.want()
			s.answer, s.err, s.before = answerOf(juneStated()), nil, nil
			h.smart("june")
			h.add("june")
			h.want("checking 06-15 RENT -900.00", "checking 06-16 COFFEE -5.50", "checking 06-30 PAY 2000.00")
		})
	}
}

// Two people have one file read at the same time. The answer that comes second changes nothing, whether the
// first one is still reviewed or was added already.
func TestTheSecondAnswerIsNotTaken(t *testing.T) {
	for name, added := range map[string]bool{"in review": false, "added": true} {
		t.Run(name, func(t *testing.T) {
			h, s := newHome(t).withService()
			h.drop("june", "checking", juneFile)
			mine, theirs := h.offer("june", AskRead).Agreed, h.offer("june", AskRead).Agreed
			s.answer = answerOf(juneStated())
			s.before = func() {
				s.before = nil
				if _, err := h.s.ReadWithService(t.Context(), "june", theirs); err != nil {
					t.Fatal(err)
				}
				h.ok(h.s.Categorize(t.Context(), "june", "home", "1"))
				if added {
					h.add("june")
				}
			}
			_, err := h.s.ReadWithService(t.Context(), "june", mine)
			if added {
				refused(t, err, ProblemFinished)
				h.want("checking 06-15 RENT -900.00", "checking 06-16 COFFEE -5.50", "checking 06-30 PAY 2000.00")
				return
			}
			refused(t, err, ProblemMeanwhile)
			if r := h.review("june"); r.Lines.New[0].CategoryID != "home" {
				t.Errorf("what a person said is gone: %+v", r.Lines.New[0])
			}
		})
	}
}

// Somebody files a line while the service still reads. That stays, and the next offer says what would go.
func TestAnswersGivenMeanwhileStay(t *testing.T) {
	h, s := newHome(t).withService()
	h.drop("june", "checking", juneFile)
	s.answer = answerOf(juneStated())
	h.smart("june") // The service read it once, and is asked to read it again.
	agreed := h.offer("june", AskRead).Agreed
	s.before = func() {
		s.before = nil
		h.ok(h.s.Categorize(t.Context(), "june", "home", "1"))
	}
	_, err := h.s.ReadWithService(t.Context(), "june", agreed)
	refused(t, err, ProblemMeanwhile)
	if r := h.review("june"); r.Lines.New[0].CategoryID != "home" {
		t.Errorf("what a person said is gone: %+v", r.Lines.New[0])
	}

	// An agreement from before an answer does not hold after it either, and nothing is sent.
	old := h.offer("june", AskRead)
	h.ok(h.s.Categorize(t.Context(), "june", "home", "2"))
	sent := len(s.got)
	_, err = h.s.ReadWithService(t.Context(), "june", old.Agreed)
	refused(t, err, ProblemAgreed)
	if len(s.got) != sent {
		t.Error("it was sent without anybody agreeing to lose the answers")
	}
	if o := h.offer("june", AskRead); o.Answered != 2 {
		t.Errorf("the offer says %d answers would go, not 2", o.Answered)
	}
	h.smart("june")
}

// question returns what an import asks about the whole file, or nil.
func (h home) question(id string, kind QuestionKind) *Question {
	h.Helper()
	for _, q := range h.review(id).Questions {
		if q.Kind == kind {
			return &q
		}
	}
	return nil
}

// A service can leave out a line or read it wrongly. The balances of the statement tell, and then nothing is
// added before a person has looked.
func TestLinesThatMissTheStatementAreAskedAbout(t *testing.T) {
	short := juneStated()
	short.rows = append([]string{}, "2026-06-15|RENT|-900.00|", "2026-06-30|PAY|2000.00|")
	read := func(t *testing.T) home {
		h, s := newHome(t).withService()
		h.drop("june", "checking", juneFile)
		s.answer = answerOf(short)
		h.smart("june")
		q := h.question("june", QuestionSums)
		if q == nil || !q.Open || *q.Amount != money.New(5_50, "USD") {
			t.Fatalf("got %+v", q)
		}
		_, err := h.s.Add(t.Context(), "june", h.review("june").Stamp)
		refused(t, err, ProblemOpen)
		h.want()
		return h
	}
	coffee := LineEdit{ID: "missing", Day: on(6, 16), Text: "COFFEE", Amount: &money.Money{Amount: -5_50, Currency: "USD"}}

	t.Run("the missing line is added", func(t *testing.T) {
		h := read(t)
		h.ok(h.s.EditLine(t.Context(), "june", coffee))
		if q := h.question("june", QuestionSums); q != nil {
			t.Errorf("it still asks: %+v", q)
		}
		h.add("june")
		h.want("checking 06-15 RENT -900.00", "checking 06-16 COFFEE -5.50", "checking 06-30 PAY 2000.00")
	})
	t.Run("somebody accepts it", func(t *testing.T) {
		h := read(t)
		_, err := h.s.Answer(t.Context(), "june", QuestionSums, "5.50")
		refused(t, err, ProblemChoice)
		h.ok(h.s.Answer(t.Context(), "june", QuestionSums, Accept))
		if q := h.question("june", QuestionSums); q == nil || q.Open || q.Chosen != Accept {
			t.Errorf("got %+v", q)
		}
		// Leaving out a line is not a reading that went wrong.
		h.decide("june", Decision{Kind: Leave}, "1")
		if q := h.question("june", QuestionSums); q == nil || q.Open {
			t.Errorf("got %+v", q)
		}
		// They miss by something else now, so it is asked anew.
		coffee.Amount = &money.Money{Amount: -1_00, Currency: "USD"}
		h.ok(h.s.EditLine(t.Context(), "june", coffee))
		if q := h.question("june", QuestionSums); q == nil || !q.Open || q.Amount.Amount != 4_50 {
			t.Errorf("got %+v", q)
		}
		h.ok(h.s.Answer(t.Context(), "june", QuestionSums, Accept))
		h.add("june")
		h.want("checking 06-16 COFFEE -1.00", "checking 06-30 PAY 2000.00")
	})
	t.Run("a line too many is left out", func(t *testing.T) {
		h, s := newHome(t).withService()
		h.drop("june", "checking", juneFile)
		long := juneStated()
		long.rows = append(long.rows, "2026-06-30|BALANCE FORWARD|2094.50|")
		s.answer = answerOf(long)
		h.smart("june")
		if q := h.question("june", QuestionSums); q == nil || !q.Open {
			t.Fatalf("got %+v", q)
		}
		h.decide("june", Decision{Kind: Leave}, "4")
		if q := h.question("june", QuestionSums); q != nil {
			t.Errorf("it still asks: %+v", q)
		}
		h.add("june")
		h.want("checking 06-15 RENT -900.00", "checking 06-16 COFFEE -5.50", "checking 06-30 PAY 2000.00")
	})
	t.Run("a file that the device read says it without asking", func(t *testing.T) {
		h := newHome(t)
		h.read("june", "checking", june)
		start, end := money.New(0, "USD"), money.New(1, "USD")
		h.ok(h.s.SetStatement(t.Context(), "june", &start, &end))
		if q := h.question("june", QuestionSums); q != nil {
			t.Errorf("got %+v", q)
		}
	})
}

// A card statement where the service took the purchases for payments is not added without a question.
func TestACardWithTheWrongSignIsAskedAbout(t *testing.T) {
	h, s := newHome(t).withService()
	h.drop("card", "card", juneFile)
	s.answer = answerOf(stated{name: "Card", from: "2026-06-01", to: "2026-06-30", start: "0.00", end: "12.00", rows: []string{"2026-06-03|SHOP|7.00|", "2026-06-04|CAFE|5.00|"}})
	h.smart("card")
	if q := h.question("card", QuestionSign); q == nil || !q.Open {
		t.Fatalf("got %+v", q)
	}
	h.ok(h.s.Answer(t.Context(), "card", QuestionSign, SignPlus))
	if q := h.question("card", QuestionSums); q != nil {
		t.Errorf("they add up now: %+v", q)
	}
	h.add("card")
	h.want("card 06-03 SHOP -7.00", "card 06-04 CAFE -5.00")
	// The next one is read as the service gives it, because that was its mistake and not the way of the bank.
	h.drop("next", "card", pdfOf("Statement 06/01/2026 to 06/30/2026", "06/20 LATER -9.00"))
	s.answer = answerOf(stated{name: "Card", rows: []string{"2026-06-20|LATER|-9.00|"}})
	h.smart("next")
	if r := h.review("next"); r.Lines.New[0].Amount.Amount != -9_00 {
		t.Errorf("got %+v", r.Lines.New[0])
	}
}

// A statement leaves out the year of its lines, and a service can take the wrong one.
func TestADayThatIsNotOnTheStatement(t *testing.T) {
	h, s := newHome(t).withService()
	h.drop("year", "checking", juneFile)
	s.answer = answerOf(stated{name: "Everyday", from: "2025-12-05", to: "2026-01-04", rows: []string{
		"2025-12-06|RIGHT|-1.00|", "2025-11-20|BOUGHT BEFORE|-2.00|", "2026-12-20|A YEAR LATE|-3.00|", "2025-01-02|A YEAR EARLY|-4.00|", "2026-02-30|NO DAY|-5.00|"}})
	h.smart("year")
	r := h.review("year")
	if r.Counts != (Counts{Lines: 5, New: 2, Need: 3}) {
		t.Fatalf("got %+v", r.Counts)
	}
	for i, want := range []Unreadable{UnreadableStrange, UnreadableStrange, UnreadableDay} {
		if l := r.Lines.Need[i]; l.Doubt != DoubtUnreadable || l.Problem != want {
			t.Errorf("%s: %s", l.Text, l.Problem)
		}
	}
	h.ok(h.s.EditLine(t.Context(), "year", LineEdit{ID: "3", Day: on(1, 2), Text: "IN TIME", Amount: &money.Money{Amount: -3_00, Currency: "USD"}}))
	h.decide("year", Decision{Kind: Leave}, "4", "5")
	h.add("year")
	h.want("checking 12-06 RIGHT -1.00", "checking 11-20 BOUGHT BEFORE -2.00", "checking 01-02 IN TIME -3.00")
}

// Banks protect files that everybody can open. A service reads those, and nobody can read one with a password.
func TestAProtectedFile(t *testing.T) {
	h, s := newHome(t).withService()
	locked := []byte(strings.Replace(string(juneFile), "%%EOF", "trailer << /Encrypt 9 0 R >>\n%%EOF", 1))
	if out := h.drop("locked", "savings", locked); !out.NeedsService {
		t.Fatalf("got %+v", out)
	}
	if o := h.offer("locked", AskRead); !o.Locked || o.Read || o.Agreed == "" {
		t.Errorf("got %+v", o)
	}
	s.err = aidesk.ErrDeclined
	_, err := h.s.ReadWithService(t.Context(), "locked", h.offer("locked", AskRead).Agreed)
	refused(t, err, ProblemLocked)
	s.err, s.answer = nil, answerOf(juneStated())
	h.smart("locked")
	if r := h.review("locked"); r.Unread || r.AccountID != "savings" || r.Counts.New != 3 {
		t.Errorf("got %+v", r.Row)
	}
}

// A picture for a payment is a receipt. A statement says nothing about what was bought.
func TestAStatementIsNoReceipt(t *testing.T) {
	h, s := newHome(t).withService()
	h.typed("paid", on(6, 14), "Corner Market", -4_50)
	if _, err := h.s.Read(t.Context(), "photo", File{Name: "photo.png", Data: []byte("\x89PNG\r\n\x1a\n and the rest"), TransactionID: "paid"}); err != nil {
		t.Fatal(err)
	}
	s.answer = answerOf(juneStated())
	_, err := h.s.ReadWithService(t.Context(), "photo", h.offer("photo", AskRead).Agreed)
	refused(t, err, ProblemAnswer)
	if s.got[0].MIME != "image/png" {
		t.Errorf("sent as %q", s.got[0].MIME)
	}
	s.answer = photo
	h.smart("photo")
	if r := h.review("photo"); r.Kind != Receipt || r.Receipt.Total.Amount != 4_50 {
		t.Errorf("got %+v", r.Row)
	}
}
