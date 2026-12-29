// SPDX-License-Identifier: MIT

package randomtest

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"math/big"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// TestRandomDebtsAreWhatAPencilSays makes households with a loan or a card that has no bill, one, two or three: monthly, both
// halves of a month, weekly, every two weeks, higher than the payment, or something small on top; in dollars, yen and dinars.
// They are paid on the day, early, late, twice, too much and in parts, by hand with and without the bill, by Pay, by a
// workflow, from a file of the bank and by the app itself. Due dates are skipped and moved, payments corrected and
// removed, exchange rates and the rate of interest change, to zero and back and for days that have passed, and any of it is
// undone from Activity much later. After every step Loans, Debt, Bills, Home, Credit and Planning say what the sum of
// debts_truth_test.go says, and so the same as each other. Undo and Redo of a step bring back every record.
//
// CASHFLUX_DEBTS_SEED and CASHFLUX_DEBTS_SEEDS choose the households. A failure names its seed.
func TestRandomDebtsAreWhatAPencilSays(t *testing.T) {
	number := func(key string, usual int) int {
		if n, err := strconv.Atoi(os.Getenv(key)); err == nil {
			return n
		}
		return usual
	}
	seen := map[string]int{}
	first, count := number("CASHFLUX_DEBTS_SEED", 1), number("CASHFLUX_DEBTS_SEEDS", 60)
	for seed := first; seed < first+count && !t.Failed(); seed++ {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) { newDebtLife(t, seed, seen).run(12) })
	}
	if t.Failed() || count < 60 {
		return
	}
	for _, what := range []string{"none", "one", "higher", "halves", "thirds", "weekly", "biweekly", "extra", "payment and extra", "card", "statement day", "USD", "JPY", "KWD", "books itself",
		"by hand", "for the bill", "Pay", "workflow", "file", "the app", "skip", "move", "exchange rate", "rate", "correct", "remove", "undo later", "two are late", "paid off"} {
		if seen[what] == 0 {
			t.Errorf("no household had: %s", what)
		}
	}
	t.Log(seen)
}

// debtStep is something that a household did. does is what it changes in the truth.
type debtStep struct {
	what  string
	entry string // of the history, when it can be undone later
	does  func(t *pencil)
}

type debtLife struct {
	t      *testing.T
	seed   int
	r      *rand.Rand
	app    *appstate.App
	h      *apphost.Host
	now    time.Time
	seen   map[string]int
	kind   string
	code   string
	card   bool
	fx     *big.Rat  // dollars for one yen or dinar
	start  time.Time // the first day of a payment (firstDay)
	from   time.Time // the first month that asks for something
	base   pencil
	steps  []debtStep
	made   int
	each   int64 // dollars, or the currency of the debt without a bill, each month; zero when a month has no fixed amount
	gone   bool  // the app passed over a due date for which nothing was left
	hands  []string
	pays   map[string]string // the due dates that Pay booked, by the text of the step
	hasOwn bool
	// paidOnce are the moved due dates that were paid or skipped at some time, and forgot those of them whose day the app
	// does not know any more (forgotten).
	paidOnce, forgot map[string]bool
}

func (h *debtLife) must(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatalf("seed %d, step %d on %s: %v\n%s", h.seed, h.made, h.now.Format(time.DateOnly), err, h.story())
	}
}

func (h *debtLife) fail(format string, args ...any) {
	h.t.Helper()
	h.t.Fatalf("seed %d, step %d on %s: %s\n%s", h.seed, h.made, h.now.Format(time.DateOnly), fmt.Sprintf(format, args...), h.story())
}

func (h *debtLife) story() string {
	var out strings.Builder
	fmt.Fprintf(&out, "%s in %s, by hand:\n%s", h.kind, h.code, h.truth())
	for i, step := range h.steps {
		fmt.Fprintf(&out, "  step %d: %s\n", i+1, step.what)
	}
	return out.String()
}

func (h *debtLife) today() time.Time { return h.now.Truncate(24 * time.Hour) }

// truth is what is left of the steps.
func (h *debtLife) truth() *pencil {
	out := h.base
	out.paid, out.rates = slices.Clone(h.base.paid), slices.Clone(h.base.rates)
	out.marks, out.moves = map[string]truthMark{}, map[string]time.Time{}
	for _, step := range h.steps {
		step.does(&out)
	}
	for name := range h.forgot {
		delete(out.moves, name)
	}
	return &out
}

// converted turns dollar cents into the currency of the debt at the rate of now.
func (h *debtLife) converted(cents int64) int64 {
	if h.code == "USD" {
		return cents
	}
	size := map[string]int64{"JPY": 1, "KWD": 1000}[h.code]
	x := new(big.Rat).SetFrac64(cents*size, 100)
	x.Quo(x, h.fx).Add(x, big.NewRat(1, 2))
	return new(big.Int).Div(x.Num(), x.Denom()).Int64()
}

func newDebtLife(t *testing.T, seed int, seen map[string]int) *debtLife {
	h := &debtLife{t: t, seed: seed, r: rand.New(rand.NewPCG(uint64(seed), 924)), seen: seen, pays: map[string]string{}, paidOnce: map[string]bool{}}
	pick := func(of ...string) string { return of[h.r.IntN(len(of))] }
	start := time.Date(2026, time.Month(1+h.r.IntN(12)), 1, 0, 0, 0, 0, time.UTC)
	h.now = start.Add(12 * time.Hour)
	kinds := []string{"none", "one", "one", "higher", "halves", "halves", "thirds", "weekly", "biweekly", "extra", "payment and extra"}
	h.kind = kinds[seed%len(kinds)] // in turn, so that every run has each of them
	h.code, h.card = pick("USD", "USD", "JPY", "KWD"), h.r.IntN(5) == 0
	if h.kind == "extra" {
		h.code = "USD" // a due date in yen next to one in dollars shares a payment to the nearest unit
	}
	h.fx = map[string]*big.Rat{"USD": big.NewRat(1, 1), "JPY": big.NewRat(67, 10000), "KWD": big.NewRat(325, 100)}[h.code]
	h.hasOwn = h.kind == "none" || h.kind == "extra"
	day, dollars := 1+h.r.IntN(31), int64(3+h.r.IntN(10))*120_00
	least, months := h.converted(dollars), int64([]int{3, 5, 40, 120}[h.r.IntN(4)])
	if h.code != "USD" {
		months = max(months, 40)
	}
	h.base = pencil{manual: map[string]bool{}, owed: least*months + int64(h.r.IntN(900))*10, least: least, card: h.card, day: day, own: day, worth: func(v int64) int64 { return v },
		rates: []truthRate{{time.Time{}, []int64{0, 300, 600, 725}[h.r.IntN(4)]}}}
	if !h.hasOwn {
		h.base.worth = h.converted
	}
	seen[h.kind]++
	seen[h.code]++
	if h.card {
		seen["card"]++
		sr := rand.New(rand.NewPCG(uint64(seed), 7777))
		if sr.IntN(2) == 0 {
			h.base.statement = 1 + sr.IntN(28)
			seen["statement day"]++
		}
	}
	h.from, h.start = start, start
	h.bills(start, dollars)
	h.start = h.firstDay(start)
	h.open(start)
	return h
}

// bills makes what the household pays the debt with.
func (h *debtLife) bills(start time.Time, dollars int64) {
	on := func() time.Time { return dueIn(start.Year(), start.Month(), 1+h.r.IntN(31)) }
	add := func(id string, amount int64, first time.Time, every domain.RecurringCadence) {
		h.base.bills = append(h.base.bills, truthBill{id: "recurring:" + id, amount: amount, first: first, every: every})
	}
	month := domain.CadenceMonthly
	if h.hasOwn {
		h.base.bills = append(h.base.bills, truthBill{id: "debt", amount: h.base.least, first: dueIn(start.Year(), start.Month(), h.base.day), every: month, own: true})
		h.each = h.base.least
	}
	switch h.kind {
	case "one", "higher":
		if h.kind == "higher" {
			dollars += dollars / 5
		}
		first := on()
		if h.r.IntN(2) == 0 {
			first = dueIn(start.Year(), start.Month(), h.base.day)
		}
		add("a", dollars, first, month)
		h.each = dollars
	case "halves":
		add("a", dollars/2, on(), month)
		add("b", dollars/2, on(), month)
		h.each = dollars
	case "thirds":
		for _, id := range []string{"a", "b", "c"} {
			add(id, dollars/3, on(), month)
		}
		h.each = dollars
	case "weekly":
		add("a", dollars*12/52+1, start.AddDate(0, 0, h.r.IntN(7)), domain.CadenceWeekly)
	case "biweekly":
		add("a", dollars*12/26+1, start.AddDate(0, 0, h.r.IntN(14)), domain.CadenceBiweekly)
	case "extra":
		add("x", dollars/12, on(), month)
	case "payment and extra":
		add("a", dollars, on(), month)
		add("x", dollars/12, on(), month)
		h.each = dollars + dollars/12
	}
	if last := &h.base.bills[len(h.base.bills)-1]; !last.own && h.r.IntN(4) == 0 {
		last.itself = true
		h.seen["books itself"]++
	}
}

// firstDay is the first day on which money is for the first due dates of the bills. Until five days after the last one
// that they would have had before it is for that one, though no page lists it; loans_test.go has what holds then.
func (h *debtLife) firstDay(start time.Time) time.Time {
	first := start
	for _, b := range h.base.bills {
		if b.own {
			return start
		}
		last := start.AddDate(0, 0, -1)
		for last.Day() != min(b.first.Day(), dueIn(last.Year(), last.Month(), 31).Day()) && b.every == domain.CadenceMonthly {
			last = last.AddDate(0, 0, -1)
		}
		if b.every != domain.CadenceMonthly {
			last = b.first.AddDate(0, 0, map[domain.RecurringCadence]int{domain.CadenceWeekly: -7, domain.CadenceBiweekly: -14}[b.every])
		}
		first = atLeast(first, last.AddDate(0, 0, 6))
	}
	if h.base.statement > 0 {
		first = atLeast(first, prevOnDay(h.base.statement, dueIn(start.Year(), start.Month(), h.base.own)).AddDate(0, 0, 1))
	}
	return first
}

// open puts the household into the app. A debt without a bill was paid the month before, or nobody could say that a payment
// is missing.
func (h *debtLife) open(start time.Time) {
	apr := float64(h.base.rates[0].bps) / 100 // float: the rate as the account stores it
	loan := domain.Account{ID: "debt", Name: "Debt", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: h.code, OpeningBalance: money.New(-h.base.owed, h.code),
		InterestRateAPR: &apr, MinPayment: money.New(h.base.least, h.code), DueDayOfMonth: h.base.day}
	if h.card {
		loan.Type, loan.CreditLimit, loan.StatementDay = domain.TypeCreditCard, money.New(h.base.owed*2, h.code), h.base.statement
	}
	ds := store.Dataset{Settings: store.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"JPY": 0.0067, "KWD": 3.25})},
		Accounts:   []domain.Account{{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(900_000_00, "USD")}, loan},
		Categories: []domain.Category{{ID: "other", Name: "Other", Kind: domain.KindExpense}}}
	names := map[string]string{"a": "First", "b": "Second", "c": "Third", "x": "On top"}
	for _, b := range h.base.bills {
		if b.own {
			continue
		}
		id := strings.TrimPrefix(b.id, "recurring:")
		ds.Recurring = append(ds.Recurring, domain.Recurring{ID: id, Label: names[id], Amount: money.New(-b.amount, "USD"), Cadence: b.every, NextDue: b.first,
			AccountID: "checking", PaysAccountID: "debt", CreatedAt: start, Autopost: b.itself})
	}
	app, err := appstate.New(io.Discard, false)
	h.must(err)
	app.SetClock(func() time.Time { return h.now })
	h.must(app.Store().Load(ds))
	h.app = app
	h.h, err = apphost.New(app, apphost.Options{Settings: noDevice{}})
	h.must(err)
	if !h.hasOwn {
		return
	}
	before := start.AddDate(0, -1, 0)
	h.from = before
	day, sent := dueIn(before.Year(), before.Month(), h.base.day), h.dollarsFor(h.base.least)
	arrives := money.New(h.base.least, h.code)
	move := accounts.Transfer{ID: "before", FromAccountID: "checking", ToAccountID: "debt", Amount: money.New(sent, "USD"), Day: day}
	if h.code != "USD" {
		move.Received = &arrives
	}
	_, err = h.h.Accounts.Transfer(h.t.Context(), move)
	h.must(err)
	h.base.paid = append(h.base.paid, truthPaid{id: "before", day: day, arrives: h.base.least, counts: h.base.least, bill: -1})
	if x := len(h.base.bills) - 1; !h.base.bills[x].own { // it begins with this month
		h.base.bills[x].first = atLeast(h.base.bills[x].first, start)
	}
}

func atLeast(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// dollarsFor is about what an amount of the debt costs.
func (h *debtLife) dollarsFor(amount int64) int64 {
	if h.code == "USD" {
		return amount
	}
	size := map[string]int64{"JPY": 1, "KWD": 1000}[h.code]
	x := new(big.Rat).SetFrac64(amount*100, size)
	x.Mul(x, h.fx).Add(x, big.NewRat(1, 2))
	return new(big.Int).Div(x.Num(), x.Denom()).Int64()
}

func (h *debtLife) dump() []byte {
	h.t.Helper()
	all, err := dumpStorage(h.t.Context(), h.app, false)
	h.must(err)
	return all.raw
}

func (h *debtLife) run(steps int) {
	h.check()
	for h.made < steps && !h.t.Failed() && !h.gone {
		h.now = h.now.AddDate(0, 0, h.r.IntN(17))
		before, was := h.dump(), slices.Clone(h.steps)
		receipt, step, ok := h.step()
		if !ok {
			h.made++
			continue
		}
		if step != nil {
			h.steps = append(h.steps, *step)
			h.seen[strings.SplitN(step.what, ":", 2)[0]]++
		}
		h.made++
		h.check()
		if receipt == nil || !receipt.Changed() || h.gone {
			continue
		}
		after := h.dump()
		back, err := h.h.Kernel.Undo(h.t.Context(), *receipt)
		h.must(err)
		if now := h.dump(); !bytes.Equal(before, now) {
			h.fail("Undo leaves other records: %s", difference(before, now))
		}
		if h.r.IntN(8) == 0 && !strings.HasPrefix(h.steps[len(h.steps)-1].what, "the app") {
			h.takenBack(h.steps[len(h.steps)-1])
			h.steps = was
			h.check()
			continue
		}
		_, err = h.h.Kernel.Undo(h.t.Context(), back)
		h.must(err)
		if now := h.dump(); !bytes.Equal(after, now) {
			h.fail("Redo leaves other records: %s", difference(after, now))
		}
	}
}

// takenBack remembers that the app leaves a due date to somebody who undid its booking.
func (h *debtLife) takenBack(step debtStep) {
	if name, booked := h.pays[step.what]; booked {
		h.base.manual[name] = true
	}
}

// size is what somebody sends, in dollars: what is asked for, a part, two at once, too much, or anything.
func (h *debtLife) size() int64 {
	whole := h.base.bills[h.r.IntN(len(h.base.bills))].amount
	if h.hasOwn {
		whole = h.dollarsFor(whole)
	}
	return []int64{whole, whole, whole / 3, whole * 2, whole + 37_00, 1 + h.r.Int64N(whole*3)}[h.r.IntN(6)]
}

// sent is the step of a transfer that names no due date.
func (h *debtLife) sent(what, id string, day time.Time, dollars int64) *debtStep {
	arrives := h.converted(dollars)
	paid := truthPaid{id: id, day: day, arrives: arrives, counts: dollars, bill: -1}
	if h.hasOwn {
		paid.counts = arrives
	}
	return &debtStep{what: fmt.Sprintf("%s: %d on %s", what, dollars, day.Format(time.DateOnly)), does: func(t *pencil) { t.paid = append(t.paid, paid) }}
}

func (h *debtLife) step() (*kernel.Receipt, *debtStep, bool) {
	h.t.Helper()
	ctx, today, id := h.t.Context(), h.today(), fmt.Sprintf("p%02d", h.made)
	truth := h.truth()
	lines := truth.lines(h.from, today, today.AddDate(0, 0, 40))
	what := h.r.IntN(16)
	if today.Before(h.start) && (what == 2 || what == 3 || what > 8) {
		return nil, nil, false
	}
	switch what {
	case 0, 1:
		if len(lines) == 0 {
			break
		}
		return h.pay(lines[h.r.IntN(min(3, len(lines)))])
	case 2, 3:
		return h.forTheBill(id)
	case 4:
		return h.postDue(truth, lines)
	case 5, 6:
		return h.shift(truth, lines)
	case 7:
		return h.fxRate()
	case 8:
		return h.rate(truth)
	case 9, 10:
		return h.correct()
	case 11, 12:
		return h.undoLater()
	case 13:
		return h.other(id, today)
	}
	day := today
	if h.r.IntN(3) == 0 {
		day = atLeast(today.AddDate(0, 0, -h.r.IntN(12)), h.start)
	}
	dollars := h.size()
	out, err := h.h.Accounts.Transfer(ctx, accounts.Transfer{ID: id, FromAccountID: "checking", ToAccountID: "debt", Amount: money.New(dollars, "USD"), Day: day})
	h.must(err)
	step := h.sent("by hand", id, day, dollars)
	step.entry = out.EntryID
	h.hands = append(h.hands, id)
	return &out.Receipt, step, true
}

// pay is Pay on Bills, for one of the open due dates.
func (h *debtLife) pay(line truthLine) (*kernel.Receipt, *debtStep, bool) {
	if h.base.bills[line.bill].own {
		return nil, nil, false // Pay of a debt without a bill is a transfer
	}
	id := strings.TrimPrefix(line.id, "recurring:")
	done, err := h.h.Recurring.Pay(h.t.Context(), recurring.Payment{ID: id, Due: line.day})
	h.must(err)
	if done.Already {
		h.fail("Pay says that %s of %s is paid", line.day.Format(time.DateOnly), id)
	}
	paid := truthPaid{id: "pay" + id, day: h.today(), arrives: h.converted(line.left), counts: line.left, bill: line.bill, due: line.named}
	what := fmt.Sprintf("Pay: %d of %s for %s", line.left, id, line.day.Format(time.DateOnly))
	h.pays[what] = dueName(line.bill, line.named)
	return &done.Receipt, &debtStep{what: what, entry: done.EntryID, does: func(t *pencil) {
		t.paid = append(t.paid, paid)
		t.marks[dueName(line.bill, line.named)] = truthMark{paid.day}
	}}, true
}

// forTheBill is a transfer with the bill that the form offers.
func (h *debtLife) forTheBill(id string) (*kernel.Receipt, *debtStep, bool) {
	form, err := h.h.Accounts.TransferForm(h.t.Context(), "checking", "debt")
	h.must(err)
	if form.Bill == nil || form.Bill.ID == "debt" {
		return nil, nil, false
	}
	at := slices.IndexFunc(h.base.bills, func(b truthBill) bool { return b.id == form.Bill.ID })
	today, dollars := h.today(), form.Bill.Amount.Amount
	part := h.r.IntN(3) == 0 && dollars > 3
	if part {
		dollars /= 3
	}
	out, err := h.h.Accounts.Transfer(h.t.Context(), accounts.Transfer{ID: id, FromAccountID: "checking", ToAccountID: "debt", Amount: money.New(dollars, "USD"), Day: today, Bill: &form.Bill.BillDue})
	h.must(err)
	step := h.sent("for the bill", id, today, dollars)
	named := form.Bill.Day
	for name, to := range h.truth().moves {
		if to.Equal(form.Bill.Day) && strings.HasPrefix(name, fmt.Sprint(at, " ")) {
			named, err = time.Parse(time.DateOnly, strings.TrimPrefix(name, fmt.Sprint(at, " ")))
			h.must(err)
		}
	}
	if sends := step.does; !part {
		step.does = func(t *pencil) {
			sends(t)
			t.marks[dueName(at, named)] = truthMark{today}
		}
	}
	step.what += " for " + form.Bill.Day.Format(time.DateOnly)
	step.entry = out.EntryID
	return &out.Receipt, step, true
}

// postDue lets the app book what it books by itself.
func (h *debtLife) postDue(truth *pencil, lines []truthLine) (*kernel.Receipt, *debtStep, bool) {
	posted, err := h.h.Recurring.PostDue(h.t.Context())
	h.must(err)
	var made []truthPaid
	for _, line := range lines {
		if truth.itself(line.truthDue) && !line.day.After(h.today()) {
			made = append(made, truthPaid{id: "app", day: line.day, arrives: h.converted(line.left), counts: line.left, bill: line.bill, due: line.named})
		}
	}
	if posted.Count != len(made) {
		h.fail("the app booked %d by itself, by hand it is %d", posted.Count, len(made))
	}
	for i, b := range h.base.bills { // nothing was left for these, and the bill went on
		for month := h.from; b.itself && !month.After(h.today()); month = month.AddDate(0, 1, 0) {
			for _, d := range truth.dates(i, month) {
				_, dealt := truth.marks[dueName(i, d.named)]
				h.gone = h.gone || truth.itself(d) && !dealt && !d.day.After(h.today()) && !slices.ContainsFunc(made, func(p truthPaid) bool { return p.bill == i && p.due.Equal(d.named) })
			}
		}
	}
	if len(made) == 0 {
		return nil, nil, false
	}
	return &posted.Receipt, &debtStep{what: fmt.Sprintf("the app: %d due dates", len(made)), does: func(t *pencil) {
		for _, p := range made {
			t.paid = append(t.paid, p)
			t.marks[dueName(p.bill, p.due)] = truthMark{p.day}
		}
	}}, true
}

// shift skips an open due date or puts it on another day.
func (h *debtLife) shift(truth *pencil, lines []truthLine) (*kernel.Receipt, *debtStep, bool) {
	lines = slices.DeleteFunc(slices.Clone(lines), func(l truthLine) bool { return h.base.bills[l.bill].own })
	if len(lines) == 0 {
		return nil, nil, false
	}
	line := lines[0]
	id := strings.TrimPrefix(line.id, "recurring:")
	if h.r.IntN(2) == 0 {
		receipt, err := h.h.Recurring.Skip(h.t.Context(), id, line.day)
		h.must(err)
		return &receipt, &debtStep{what: "skip: " + id + " " + line.day.Format(time.DateOnly), entry: receipt.EntryID,
			does: func(t *pencil) { t.marks[dueName(line.bill, line.named)] = truthMark{} }}, true
	}
	to := atLeast(h.today(), line.named.AddDate(0, 0, h.r.IntN(9)-4))
	receipt, err := h.h.Recurring.Move(h.t.Context(), id, line.day, to)
	if err != nil || !receipt.Changed() {
		return nil, nil, false // the rules of the form
	}
	return &receipt, &debtStep{what: "move: " + id + " " + line.day.Format(time.DateOnly) + " to " + to.Format(time.DateOnly), does: func(t *pencil) {
		if t.moves[dueName(line.bill, line.named)] = to; to.Equal(line.named) {
			delete(t.moves, dueName(line.bill, line.named))
		}
	}}, true
}

func (h *debtLife) fxRate() (*kernel.Receipt, *debtStep, bool) {
	if h.code == "USD" {
		return nil, nil, false
	}
	page, err := h.h.Settings.Currencies(h.t.Context())
	h.must(err)
	at := slices.IndexFunc(page.Rates, func(r settings.Rate) bool { return r.Code == h.code })
	quote := map[string][]string{"JPY": {"0.0067", "0.00671", "0.0061", "0.0083"}, "KWD": {"3.25", "3.26", "2.9", "3.9"}}[h.code][h.r.IntN(4)]
	fx, _ := new(big.Rat).SetString(quote)
	if fx.Cmp(h.fx) == 0 {
		return nil, nil, false
	}
	_, err = h.h.Settings.SetRate(h.t.Context(), settings.RateEdit{RateDraft: settings.RateDraft{Code: h.code, Worth: quote, Day: h.today()}, Stamp: page.Rates[at].Stamp})
	h.must(err)
	h.fx = fx
	return nil, &debtStep{what: "exchange rate: " + quote, does: func(*pencil) {}}, true
}

// rate gives the loan another rate since a day that may have passed.
func (h *debtLife) rate(truth *pencil) (*kernel.Receipt, *debtStep, bool) {
	bps := []int64{0, 0, 300, 600, 1200}[h.r.IntN(5)]
	if h.card || bps == truth.rateOn(h.today()) {
		return nil, nil, false
	}
	from := h.today().AddDate(0, 0, -h.r.IntN(75))
	form, err := h.h.Loans.Form(h.t.Context(), "debt")
	h.must(err)
	rate, err := money.NewRate(bps, 10000)
	h.must(err)
	form.Edit.Rate, form.Edit.RateKind, form.Edit.RateFrom = &rate, loans.RateChanged, from
	said, err := h.h.Loans.PreviewTerms(h.t.Context(), form.Edit.Terms)
	h.must(err)
	receipt, err := h.h.Loans.SetTerms(h.t.Context(), form.Edit)
	h.must(err)
	step := &debtStep{what: fmt.Sprintf("rate: %d since %s", bps, from.Format(time.DateOnly)), entry: receipt.EntryID, does: func(t *pencil) {
		t.rates = slices.DeleteFunc(slices.Clone(t.rates), func(r truthRate) bool { return !r.from.IsZero() && !r.from.Before(from) })
		t.rates = append(t.rates, truthRate{from, bps})
	}}
	before, _, _ := truth.books(truth.paid)
	step.does(truth)
	after, _, _ := truth.books(truth.paid)
	changed, more := 0, int64(0)
	months := maps.Clone(before)
	maps.Copy(months, after)
	for month := range months {
		if before[month] != after[month] {
			changed++
			more += after[month] - before[month]
		}
	}
	if said.Months != changed || said.OwedChange.Amount != more {
		h.fail("the form said that %d months change by %v, by hand it is %d by %d", said.Months, said.OwedChange, changed, more)
	}
	return &receipt, step, true
}

// correct changes the day or the amount of a payment by hand, or removes it.
func (h *debtLife) correct() (*kernel.Receipt, *debtStep, bool) {
	there := slices.DeleteFunc(slices.Clone(h.hands), func(id string) bool {
		return !slices.ContainsFunc(h.truth().paid, func(p truthPaid) bool { return p.id == id })
	})
	if len(there) == 0 {
		return nil, nil, false
	}
	id := there[h.r.IntN(len(there))]
	row := ""
	for _, r := range h.rows() {
		if r.AccountID == "checking" && r.ID == transfer.RowID(id, "out") {
			row = r.ID
		}
	}
	if row == "" {
		return nil, nil, false
	}
	if h.r.IntN(2) == 0 {
		refs, err := h.h.Transactions.Refs(h.t.Context(), []string{row})
		h.must(err)
		receipt, err := h.h.Transactions.Remove(h.t.Context(), refs)
		h.must(err)
		return &receipt, &debtStep{what: "remove: " + id, entry: receipt.EntryID, does: func(t *pencil) {
			t.paid = slices.DeleteFunc(slices.Clone(t.paid), func(p truthPaid) bool { return p.id == id })
		}}, true
	}
	form, err := h.h.Transactions.Form(h.t.Context(), row, transactions.Seed{})
	h.must(err)
	day := form.Edit.Day.AddDate(0, 0, h.r.IntN(25)-12)
	if day.After(h.today()) {
		day = h.today()
	}
	day = atLeast(day, h.start)
	form.Edit.Day = day
	receipt, err := h.h.Transactions.Edit(h.t.Context(), form.Edit)
	h.must(err)
	return &receipt, &debtStep{what: "correct: " + id + " to " + day.Format(time.DateOnly), does: func(t *pencil) {
		t.paid = slices.Clone(t.paid)
		for i := range t.paid {
			if t.paid[i].id == id {
				t.paid[i].day = day
			}
		}
	}}, true
}

// undoLater takes one of the older steps back from Activity.
func (h *debtLife) undoLater() (*kernel.Receipt, *debtStep, bool) {
	if len(h.steps) < 2 {
		return nil, nil, false
	}
	at := h.r.IntN(len(h.steps) - 1)
	step := h.steps[at]
	if step.entry == "" {
		return nil, nil, false
	}
	for _, other := range h.steps[at+1:] { // what builds on it would not be the same without it
		if strings.HasPrefix(other.what, "correct") || strings.HasPrefix(other.what, "remove") || strings.HasPrefix(step.what, "rate") && strings.HasPrefix(other.what, "rate") {
			return nil, nil, false
		}
	}
	plan, err := h.h.Activity.Plan(h.t.Context(), step.entry)
	h.must(err)
	if plan.Blocked != "" || len(plan.Also) > 0 {
		return nil, nil, false
	}
	receipt, err := h.h.Activity.Undo(h.t.Context(), step.entry, plan.Stamp)
	h.must(err)
	h.steps = slices.Delete(slices.Clone(h.steps), at, at+1)
	h.takenBack(step)
	h.seen["undo later"]++
	return &receipt, &debtStep{what: "undone: " + step.what, does: func(*pencil) {}}, true
}

// other is a payment by a workflow, or one that comes from a file of the bank and is made a transfer.
func (h *debtLife) other(id string, today time.Time) (*kernel.Receipt, *debtStep, bool) {
	ctx, dollars := h.t.Context(), h.size()
	amount := money.New(dollars, "USD")
	if h.r.IntN(2) == 0 {
		_, err := h.h.Workflows.Add(ctx, workflows.Draft{ID: id, Name: "Send " + id, On: true, Start: workflows.Start{Kind: workflow.TriggerManual},
			Actions: []workflows.Action{{Kind: workflow.ActionTransfer, FromAccountID: "checking", ToAccountID: "debt", Amount: &amount}}})
		h.must(err)
		_, err = h.h.Workflows.Run(ctx, id, "press "+id)
		h.must(err)
		return nil, h.sent("workflow", id, today, dollars), true
	}
	day := atLeast(today.AddDate(0, 0, -h.r.IntN(5)), h.start)
	text := fmt.Sprintf("Date,Description,Amount,Account\n%s,Sent %s,-%d.%02d,Checking\n", day.Format(time.DateOnly), id, dollars/100, dollars%100)
	_, err := h.h.Documents.Read(ctx, id, documents.File{Name: id + ".csv", Data: []byte(text)})
	h.must(err)
	review, err := h.h.Documents.Review(ctx, id)
	h.must(err)
	known := map[string]bool{}
	for _, row := range h.rows() {
		known[row.ID] = true
	}
	if _, err = h.h.Documents.Add(ctx, id, review.Stamp); err != nil {
		return nil, nil, false // it looks like a payment that is there already, and somebody has to say
	}
	for _, row := range h.rows() {
		if known[row.ID] || row.AccountID != "checking" {
			continue
		}
		refs, err := h.h.Transactions.Refs(ctx, []string{row.ID})
		h.must(err)
		pairing := transactions.Pairing{Transaction: refs[0], NewID: "other-" + id, AccountID: "debt"}
		if arrives := money.New(h.converted(dollars), h.code); h.code != "USD" {
			pairing.Received = &arrives
		}
		_, err = h.h.Transactions.MakeTransfer(ctx, pairing)
		h.must(err)
		return nil, h.sent("file", id, day, dollars), true
	}
	h.fail("the file brought nothing")
	return nil, nil, false
}

func (h *debtLife) rows() []domain.Transaction {
	h.t.Helper()
	rows, err := kernel.Query(h.t.Context(), h.h.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) { return kernel.List(r, kernel.Transactions) })
	h.must(err)
	return rows
}

// forgotten takes the moves out of the truth that the app dropped. A bill keeps the other day of a due date only until the
// next one is paid or moved after it (DropUsed in formal/recurring/Moved.tla). So one that was paid counts for its day in the
// rhythm from then on, and when its payment is taken back it is asked for on that day: a known gap, with which the
// household ends here. A move of a due date that nobody ever paid must not be lost.
func (h *debtLife) forgotten() {
	h.t.Helper()
	items, err := kernel.Query(h.t.Context(), h.h.Kernel, func(r kernel.Reader) ([]domain.Recurring, error) { return kernel.List(r, kernel.Recurring) })
	h.must(err)
	h.forgot = nil
	truth := h.truth()
	open := map[string]bool{}
	for _, line := range truth.lines(h.from, h.today(), h.today().AddDate(0, 4, 0)) {
		open[dueName(line.bill, line.named)] = true
	}
	forgot := map[string]bool{}
	for name := range truth.moves {
		h.paidOnce[name] = h.paidOnce[name] || !open[name]
		kept := slices.ContainsFunc(items, func(item domain.Recurring) bool {
			at := slices.IndexFunc(h.base.bills, func(b truthBill) bool { return b.id == "recurring:"+item.ID })
			return slices.ContainsFunc(item.Moves, func(m domain.DueMove) bool { return dueName(at, m.From) == name })
		})
		if kept {
			continue
		}
		if !h.paidOnce[name] {
			h.fail("the app forgot on which day %s is due", name)
		}
		forgot[name] = true
		if open[name] {
			h.seen["ended: moved, paid and taken back"]++
			h.gone = true
		}
	}
	h.forgot = forgot
}

// check holds every page against the truth.
func (h *debtLife) check() {
	h.t.Helper()
	if h.forgotten(); h.gone {
		return
	}
	ctx, today, truth := h.t.Context(), h.today(), h.truth()
	until := today.AddDate(0, 0, 35)
	interest, owed, _ := truth.books(truth.paid)
	booked := map[string]int64{}
	balance := -h.base.owed
	for _, row := range h.rows() {
		if row.AccountID == "debt" {
			balance += row.Amount.Amount
			if strings.HasPrefix(row.ID, repay.InterestPrefix) {
				booked[strings.TrimPrefix(row.ID, repay.InterestPrefix+"debt-")] -= row.Amount.Amount
			}
		}
	}
	maps.DeleteFunc(booked, func(_ string, amount int64) bool { return amount == 0 })
	if !maps.Equal(booked, interest) || -balance != owed {
		h.fail("%d is owed with interest %v, by hand %d with %v", -balance, booked, owed, interest)
	}
	all := truth.lines(h.from, today, today.AddDate(0, 4, 0))
	within := slices.DeleteFunc(slices.Clone(all), func(l truthLine) bool { return l.day.After(until) })
	want := listed(within, today)
	ahead, err := kernel.Query(ctx, h.h.Kernel, func(r kernel.Reader) ([]dues.Due, error) {
		book, err := dues.Read(r, h.now)
		if err != nil {
			return nil, err
		}
		return book.Ahead(until)
	})
	h.must(err)
	var got, asked []string
	thisMonth, soon := int64(0), int64(0)
	for _, due := range ahead {
		if due.BillID == "" {
			continue
		}
		got = append(got, fmt.Sprintf("%s %s %d +%d", due.BillID, due.Day.Format("01-02"), -due.Amount.Amount, due.Missed))
		if monthStart(due.Day).Equal(monthStart(today)) || due.Day.Before(today) {
			thisMonth -= due.Value.Amount
		}
		if !due.Day.After(today.AddDate(0, 0, 30)) {
			soon -= due.Value.Amount
		}
		if due.Missed > 0 {
			h.seen["two are late"]++
		}
	}
	for _, line := range want {
		asked = append(asked, fmt.Sprintf("%s %s %d +%d", line.id, line.day.Format("01-02"), line.left, line.later))
	}
	slices.Sort(got)
	slices.Sort(asked)
	if !slices.Equal(got, asked) {
		h.fail("Bills asks for\n  %s\nby hand it is\n  %s", strings.Join(got, "\n  "), strings.Join(asked, "\n  "))
	}
	home, err := h.h.Dashboard.Page(ctx, dashboard.View{})
	h.must(err)
	if home.Spendable.BillsTotal.Amount != thisMonth {
		h.fail("Home counts %v of bills, Bills %d until the end of the month", home.Spendable.BillsTotal, thisMonth)
	}
	cash, err := h.h.Planning.Cash(ctx, 30)
	h.must(err)
	planned := int64(0)
	for _, move := range cash.Moves {
		planned -= move.Amount.Amount
	}
	if planned != soon {
		h.fail("Planning takes off %d in 30 days, Bills %d", planned, soon)
	}
	h.checkPlan(truth, all, owed)
	if h.card {
		h.checkCredit(all, owed)
	}
}

// checkPlan holds Loans and Debt against the lines of Bills and against each other.
func (h *debtLife) checkPlan(truth *pencil, lines []truthLine, owed int64) {
	h.t.Helper()
	ctx, today := h.t.Context(), h.today()
	plan, err := h.h.Debt.Detail(ctx, "debt", debt.View{})
	h.must(err)
	if owed <= 0 {
		h.seen["paid off"]++
		if plan.State != debt.PaidOff && plan.State != debt.InFavor {
			h.fail("nothing is owed, and Debt says %v", plan.State)
		}
		return
	}
	if len(lines) == 0 {
		return
	}
	first := lines[0]
	pays := truth.worth(first.left)
	if !plan.Next.Day.Equal(first.day) || plan.Next.Amount.Amount != pays {
		h.fail("Debt names %v on %s next, Bills has %d on %s first", plan.Next.Amount, plan.Next.Day.Format(time.DateOnly), pays, first.day.Format(time.DateOnly))
	}
	if h.card {
		return
	}
	page, err := h.h.Loans.Page(ctx, loans.View{AccountID: "debt"})
	h.must(err)
	loan := page.Loan
	if loan.Next == nil || !loan.Next.Day.Equal(first.day) || loan.Next.Payment.Amount != pays || loan.Owed.Amount != owed {
		h.fail("Loans names %+v next of %v, Bills has %d on %s first of %d", loan.Next, loan.Owed, pays, first.day.Format(time.DateOnly), owed)
	}
	if (loan.State == loans.Ends) != (plan.State == debt.InPlan) {
		h.fail("Loans says %v and Debt %v", loan.State, plan.State)
	}
	if loan.State != loans.Ends {
		return
	}
	if !loan.Ends.Equal(plan.Done) || loan.Interest != plan.Interest {
		h.fail("Loans ends on %s with %v of interest, Debt on %s with %v", loan.Ends.Format(time.DateOnly), loan.Interest, plan.Done.Format(time.DateOnly), plan.Interest)
	}
	if h.each == 0 {
		return // a month with four weeks and one with five
	}
	each, monthly := truth.worth(h.each), *truth
	if h.kind == "one" || h.kind == "higher" {
		monthly.day = h.base.bills[0].first.Day()
	}
	if h.code != "USD" && !h.hasOwn { // every bill is converted by itself
		each = 0
		for _, b := range h.base.bills {
			each += h.converted(b.amount)
		}
	}
	if last, interest := monthly.ends(lines, today, each); !last.Equal(loan.Ends) || interest != loan.Interest.Amount {
		h.fail("Loans ends on %s with %v of interest, by hand on %s with %d", loan.Ends.Format(time.DateOnly), loan.Interest, last.Format(time.DateOnly), interest)
	}
}

// checkCredit holds the payment that Credit names against the lines of Bills.
func (h *debtLife) checkCredit(lines []truthLine, owed int64) {
	h.t.Helper()
	page, err := h.h.Credit.Page(h.t.Context(), credit.View{})
	h.must(err)
	card := page.Cards[0]
	if owed <= 0 || card.Due.IsZero() {
		return
	}
	// The due dates of the month of the one that Credit names, which somebody may have put on a day in another one.
	// By hand, half on the 9th and half on the 26th: November 9 was skipped and November 26 put on December 9, so two are due
	// on December 9. Credit names the older payment, which is the one half of November, and not the two of December. In thirds
	// on the 7th, 9th and 28th, with December 9 put on January 7 and December 28 late on that day: December is late and has its
	// place there, and Credit names the three thirds of January.
	open, on := int64(0), -1
	for i, l := range lines {
		late := slices.ContainsFunc(lines, func(other truthLine) bool {
			return monthStart(other.named).Equal(monthStart(l.named)) && other.day.Before(h.today())
		})
		if !l.day.Equal(card.Due) || l.id == "recurring:x" && h.kind == "extra" || late && monthStart(l.named).Before(monthStart(h.today())) {
			continue
		}
		if on < 0 || l.named.Before(lines[on].named) {
			on = i
		}
	}
	if on < 0 != card.DuePaid {
		h.fail("Credit says paid %v for %s, and Bills has %+v", card.DuePaid, card.Due.Format(time.DateOnly), lines)
	}
	for _, line := range lines {
		extra := line.id == "recurring:x"
		if on >= 0 && !(extra && h.kind == "extra") && monthStart(line.named).Equal(monthStart(lines[on].named)) {
			open += h.base.worth(line.left)
		}
	}
	if card.DuePaid && open > 0 || !card.DuePaid && card.DueLeast.Amount != open && h.each > 0 {
		h.fail("Credit says paid %v with %v left for %s, and Bills asks for %d in that month", card.DuePaid, card.DueLeast, card.Due.Format(time.DateOnly), open)
	}
}
