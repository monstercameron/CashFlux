// SPDX-License-Identifier: MIT

package randomtest

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// olderHome is a loan whose interest was booked by an older version, which gave an entry the name of the month of its
// payment, and not that of its due date.
type olderHome struct {
	*loanHome
	pencil olderPencil
	asMain bool
	billed bool // the app books the payment of each due date by itself since the history
}

// TestRandomLoansOfOlderVersionsAreChargedOnce books a random history of early, late, missed, double and partial
// payments the way an older version did, with its names. Then today's app goes on with it: payments, edits, deletions,
// entries that are matched with a statement, a bill that the app books by itself, and Undo. After every step:
//
//   - every due date that is reached is charged once, and what is owed is what a pencil says,
//   - an entry from before the change is the same as before,
//   - a matched one is never another one,
//   - Loans and Debt show what the next payment will book,
//   - Undo and Redo leave the records that were there.
//
// The seeds are those of TestRandomLoansAndBillsAddUp.
func TestRandomLoansOfOlderVersionsAreChargedOnce(t *testing.T) {
	first, count := loanSeeds(40)
	for seed := first; seed < first+count; seed++ {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) { newOlderHome(t, seed).run(12) })
	}
}

func newOlderHome(t *testing.T, seed int) *olderHome {
	h := &olderHome{loanHome: &loanHome{t: t, random: rand.New(rand.NewPCG(uint64(seed), 84)), seed: seed, last: "the history"}, asMain: seed%4 != 0, billed: seed%3 == 0}
	pick := func(of ...int64) int64 { return of[h.random.IntN(len(of))] }
	h.day, h.apr = 1+h.random.IntN(31), pick(6, 9, 12)
	first := dueIn(2026, time.January, h.day)
	h.pencil = olderPencil{day: h.day, apr: h.apr, least: pick(1_500_00, 2_500_00), opening: pick(60_000_00, 90_000_00, 200_000_00), first: first, silent: map[time.Time]bool{}, served: map[time.Time]bool{}, named: map[string]time.Time{}}
	if h.random.IntN(2) == 0 {
		h.pencil.confirmed = first.AddDate(0, 0, -h.random.IntN(28))
	}
	if h.billed {
		h.regular(3 + h.random.IntN(4))
	} else {
		h.history(3 + h.random.IntN(4))
	}
	if h.asMain {
		h.pencil.bookAsMain()
	} else {
		h.pencil.bookByDue()
	}
	h.open()
	h.pencil.entries() // finds the payments that nothing was charged for
	return h
}

// history makes payments for some due dates in a row, each in the way that a household may pay it.
func (h *olderHome) history(dues int) {
	p := &h.pencil
	add := func(day time.Time, amount int64) {
		if day.Before(p.confirmed) {
			day = p.confirmed
		}
		if amount > 0 {
			p.paid = append(p.paid, sentPayment{fmt.Sprintf("a%02d", len(p.paid)), day, amount})
		}
	}
	for due, i := p.first, 0; i < dues; due, i = p.next(due), i+1 {
		early, late := due.AddDate(0, 0, -h.random.IntN(24)), due.AddDate(0, 0, 1+h.random.IntN(24))
		switch part := p.least/4 + h.random.Int64N(p.least/2); h.random.IntN(8) {
		case 0, 1:
			add(due, p.least)
		case 2:
			add(early, p.least)
		case 3, 4:
			add(late, p.least)
		case 5:
			add(early, part)
			add(late, p.least-part)
		case 6: // and something extra
			add(due, p.least)
			add(late, part)
		case 7:
			if i == 0 {
				add(due, p.least)
			}
		}
		h.now = due.AddDate(0, 0, 25).Add(12 * time.Hour)
	}
}

// regular makes one whole payment for each due date, near to it, so that the bill that comes after them leaves no doubt
// about what each of them was for.
func (h *olderHome) regular(dues int) {
	p := &h.pencil
	for due := p.first; dues > 0; due, dues = p.next(due), dues-1 {
		day := later(due.AddDate(0, 0, h.random.IntN(11+repay.GraceDays)-10), p.confirmed)
		p.paid = append(p.paid, sentPayment{fmt.Sprintf("a%02d", len(p.paid)), day, p.least})
		h.now = due.AddDate(0, 0, 13).Add(12 * time.Hour)
	}
}

// open is the household as this device opens it: the older version saved the payments and the entries.
func (h *olderHome) open() {
	h.t.Helper()
	apr := float64(h.apr) // float: the rate as the account stores it
	account := func(id string, class domain.AccountClass, kind domain.AccountType, opening int64) domain.Account {
		return domain.Account{ID: id, Name: id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: class, Type: kind, Currency: "USD", OpeningBalance: usd(opening)}
	}
	loan := account("loan", domain.ClassLiability, domain.TypeLoan, -h.pencil.opening)
	loan.MinPayment, loan.DueDayOfMonth, loan.InterestRateAPR, loan.BalanceAsOf = usd(h.pencil.least), h.day, &apr, h.pencil.confirmed
	saved := store.EmptyDataset()
	saved.Settings.BaseCurrency = "USD"
	saved.Accounts = []domain.Account{account("dollars", domain.ClassAsset, domain.TypeChecking, 900_000_00), loan}
	for _, p := range h.pencil.paid {
		saved.Transactions = append(saved.Transactions,
			domain.Transaction{ID: transfer.RowID(p.id, "out"), AccountID: "dollars", Date: p.day, Desc: "Payment", Amount: usd(-p.amount), TransferAccountID: "loan", TransferGroupID: p.id},
			domain.Transaction{ID: transfer.RowID(p.id, "in"), AccountID: "loan", Date: p.day, Desc: "Payment", Amount: usd(p.amount), TransferAccountID: "dollars", TransferGroupID: p.id})
	}
	for i := range h.pencil.older {
		e := &h.pencil.older[i]
		e.id = repay.InterestPrefix + "loan-" + e.id
		saved.Transactions = append(saved.Transactions, domain.Transaction{ID: e.id, AccountID: "loan", Date: e.day, Desc: "Interest, estimated", Amount: usd(-e.amount)})
	}
	if h.billed {
		due := h.pencil.first
		for !due.After(h.now) {
			due = h.pencil.next(due)
		}
		saved.Recurring = []domain.Recurring{{ID: "bill", Label: "Loan payment", Amount: usd(-h.pencil.least), Cadence: domain.CadenceMonthly, NextDue: due, AccountID: "dollars", PaysAccountID: "loan", CreatedAt: h.now, Autopost: true}}
	}
	app, err := appstate.New(io.Discard, false)
	h.must(err)
	app.SetClock(func() time.Time { return h.now })
	h.must(app.Store().Load(saved))
	h.app = app
	h.h, err = apphost.New(app, apphost.Options{Settings: noDevice{}})
	h.must(err)
}

func (h *olderHome) fail(format string, args ...any) {
	h.t.Helper()
	var list, older []string
	for _, p := range h.pencil.sorted() {
		list = append(list, fmt.Sprintf("%s %d", p.day.Format("01-02"), p.amount))
	}
	for _, e := range h.pencil.older {
		older = append(older, fmt.Sprintf("%s %d for %d (matched %t)", e.day.Format("01-02"), e.amount, e.months, e.matched))
	}
	h.t.Errorf("seed %d (as main: %t), step %d on %s after %s: %s\n%d at %d %%, %d due on day %d, confirmed %s, changed since %s\npaid %s\nolder %s", h.seed, h.asMain, h.made, h.now.Format(time.DateOnly), h.last,
		fmt.Sprintf(format, args...), h.pencil.opening, h.apr, h.pencil.least, h.day, h.pencil.confirmed.Format(time.DateOnly), h.pencil.since.Format(time.DateOnly), strings.Join(list, ", "), strings.Join(older, ", "))
}

func (h *olderHome) run(steps int) {
	h.check()
	for h.made < steps && !h.t.Failed() {
		h.now = h.now.AddDate(0, 0, 1+h.random.IntN(20))
		pencil, before, was := h.pencil, h.dump(), h.rows()
		h.pencil.paid = slices.Clone(pencil.paid)
		receipt, from := h.step()
		h.made++
		h.check()
		h.kept(was, from)
		if h.t.Failed() || len(receipt.Changes) == 0 {
			continue
		}
		after := h.dump()
		back, err := h.h.Kernel.Undo(h.t.Context(), receipt)
		h.must(err)
		if now := h.dump(); !bytes.Equal(before, now) {
			h.fail("Undo leaves other records: %s", difference(before, now))
		}
		if h.random.IntN(6) == 0 && len(h.pencil.named) == len(pencil.named) { // the app does not book again what somebody took back
			h.pencil = pencil
			h.last += ", undone"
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

// step does something with the loan, and returns the first day that it touched.
func (h *olderHome) step() (kernel.Receipt, time.Time) {
	h.t.Helper()
	p, today, ctx := &h.pencil, h.now.Truncate(24*time.Hour), h.t.Context()
	loan := &termsHome{loanHome: h.loanHome}
	kind := h.random.IntN(9)
	if h.billed { // the app books what is due before anybody does something else
		if receipt, from := h.posts(); len(receipt.Changes) > 0 {
			return receipt, from
		}
	}
	at := -1
	if free := h.free(); len(free) > 0 && !h.billed {
		at = free[h.random.IntN(len(free))]
	}
	switch {
	case kind == 5 && at >= 0: // no payment at all
		x := p.paid[at]
		h.last = fmt.Sprintf("removing the %d of %s", x.amount, x.day.Format(time.DateOnly))
		refs, err := h.h.Transactions.Refs(ctx, []string{transfer.RowID(x.id, "in")})
		h.must(err)
		receipt, err := h.h.Transactions.Remove(ctx, refs)
		h.must(err)
		p.paid = slices.Delete(p.paid, at, at+1)
		p.touch(x.day)
		return receipt, x.day
	case (kind == 6 || kind == 7) && at >= 0: // another amount or day
		x := &p.paid[at]
		form, err := h.h.Transactions.Form(ctx, transfer.RowID(x.id, "in"), transactions.Seed{})
		h.must(err)
		was := x.day
		h.last = fmt.Sprintf("editing the %d of %s", x.amount, x.day.Format(time.DateOnly))
		if kind == 6 {
			x.amount = h.size()
			size := usd(x.amount)
			form.Edit.Amount = &size
			h.last += fmt.Sprintf(" to %d", x.amount)
		} else {
			x.day = later(today.AddDate(0, 0, -h.random.IntN(50)), p.confirmed)
			form.Edit.Day = x.day
			h.last += " to " + x.day.Format(time.DateOnly)
		}
		receipt, err := h.h.Transactions.Edit(ctx, form.Edit)
		h.must(err)
		from := was
		if x.day.Before(from) {
			from = x.day
		}
		if len(receipt.Changes) > 0 {
			p.touch(from)
		}
		return receipt, from
	case kind == 8 || h.billed && kind == 7: // the statement has an entry
		return h.match(), today
	}
	x := sentPayment{fmt.Sprintf("t%02d", h.made), today, h.size()}
	if h.billed {
		x.amount = p.least / 4
	} else if h.random.IntN(4) == 0 {
		x.day = later(today.AddDate(0, 0, -h.random.IntN(40)), p.confirmed)
	}
	h.last = fmt.Sprintf("paying %d on %s", x.amount, x.day.Format(time.DateOnly))
	p.paid = append(p.paid, x)
	p.touch(x.day)
	return loan.pay(h.loanHome, x), x.day
}

// posts lets the app book the payments that are due. The pencil hears their days and amounts, and works out the interest.
func (h *olderHome) posts() (kernel.Receipt, time.Time) {
	h.t.Helper()
	h.last = "what the app books"
	was := map[string]bool{}
	for _, row := range h.rows() {
		was[row.ID] = true
	}
	posted, err := h.h.Recurring.PostDue(h.t.Context())
	h.must(err)
	from := h.now.Truncate(24 * time.Hour)
	for _, row := range h.rows() {
		if was[row.ID] || row.AccountID != "loan" || !row.IsTransfer() {
			continue
		}
		h.last += fmt.Sprintf(" %d on %s", row.Amount.Amount, row.Date.Format(time.DateOnly))
		h.pencil.paid = append(h.pencil.paid, sentPayment{row.TransferGroupID, row.Date, row.Amount.Amount})
		h.pencil.named = maps.Clone(h.pencil.named)
		h.pencil.named[row.TransferGroupID] = dueIn(row.Date.Year(), row.Date.Month(), h.day) // the bill can be due on another day of the month
		h.pencil.touch(row.Date)
		if row.Date.Before(from) {
			from = row.Date
		}
	}
	return posted.Receipt, from
}

// match says of an entry of the older version that it is on a statement.
func (h *olderHome) match() kernel.Receipt {
	h.t.Helper()
	h.last = "nothing to match"
	p := &h.pencil
	if len(p.older) == 0 {
		return kernel.Receipt{}
	}
	p.older = slices.Clone(p.older)
	e := &p.older[h.random.IntN(len(p.older))]
	h.last, e.matched = "matching the interest of "+e.day.Format(time.DateOnly), true
	receipt, err := h.h.Kernel.Do(h.t.Context(), kernel.Command{Name: "test.match", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		row, err := kernel.Require(tx, kernel.Transactions, e.id)
		if err != nil {
			return err
		}
		row.Cleared = true
		return kernel.Put(tx, kernel.Transactions, row)
	}})
	h.must(err)
	return receipt
}

// free are the places of the payments that somebody may change: those without a matched entry on their day, which would be left without a payment.
func (h *olderHome) free() []int {
	var out []int
	for i, x := range h.pencil.paid {
		if !slices.ContainsFunc(h.pencil.older, func(e olderEntry) bool { return e.matched && e.day.Equal(x.day) }) {
			out = append(out, i)
		}
	}
	return out
}

// size is a whole payment, a part of one, or more.
func (h *olderHome) size() int64 {
	least := h.pencil.least
	return []int64{least, least, least, least / 2, least / 4, least + 300_00, 1 + h.random.Int64N(least)}[h.random.IntN(7)]
}

// bookedInterest are the entries for interest by id.
func bookedInterest(rows []domain.Transaction) map[string]domain.Transaction {
	out := map[string]domain.Transaction{}
	for _, row := range rows {
		if strings.HasPrefix(row.ID, repay.InterestPrefix+"loan-") {
			out[row.ID] = row
		}
	}
	return out
}

// kept holds the entries against those before a change from a day on. Those of earlier days and the matched ones are the
// same.
func (h *olderHome) kept(was []domain.Transaction, from time.Time) {
	h.t.Helper()
	before, after := bookedInterest(was), bookedInterest(h.rows())
	for id, row := range before {
		if now := after[id]; (row.Cleared || row.Date.Before(from)) && (now.Amount != row.Amount || !now.Date.Equal(row.Date)) {
			h.fail("%s was %v on %s, and is %v on %s", id, row.Amount, row.Date.Format(time.DateOnly), now.Amount, now.Date.Format(time.DateOnly))
		}
	}
	for id, row := range after {
		if _, had := before[id]; !had && row.Date.Before(from) && !h.pencil.servedOn(row.Date) {
			h.fail("%s of %s is new, and nothing was changed before %s", id, row.Date.Format(time.DateOnly), from.Format(time.DateOnly))
		}
	}
}

func (h *olderHome) check() {
	h.t.Helper()
	if err := checkIntegrity(h.t.Context(), h.h.Kernel, h.now.Truncate(24*time.Hour)); err != nil {
		h.fail("%v", err)
	}
	want, got, owed := []string{}, []string{}, h.pencil.opening
	for _, e := range h.pencil.entries() {
		want = append(want, fmt.Sprintf("%s %d", e.day.Format("01-02"), e.amount))
	}
	for row := range maps.Values(bookedInterest(h.rows())) {
		got = append(got, fmt.Sprintf("%s %d", row.Date.Format("01-02"), -row.Amount.Amount))
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		h.fail("the interest is\n%v, want\n%v", got, want)
	}
	for _, x := range h.pencil.paid {
		owed -= x.amount
	}
	for _, e := range h.pencil.entries() {
		owed += e.amount
	}
	page, err := h.h.Loans.Page(h.t.Context(), loans.View{AccountID: "loan"})
	h.must(err)
	if page.Loan.Owed.Amount != owed {
		h.fail("%v is owed, want %d", page.Loan.Owed, owed)
	}
	h.shown(h.fail)
	if testing.Verbose() {
		h.t.Log(h.made, h.now.Format("01-02"), h.last, got)
	}
}
