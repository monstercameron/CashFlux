// SPDX-License-Identifier: MIT

package randomtest

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// sentPayment is a payment that was entered by itself: what the test sent last, and for which day.
type sentPayment struct {
	id     string
	day    time.Time
	amount int64
}

// termsHome is a loan with taxes and insurance in its payment, and a bill that pays it, or a smaller one beside it.
type termsHome struct {
	*loanHome
	bill bool
	// billed is what the bill asks for, or zero.
	billed int64
	sent   []sentPayment
	// other says that the entries can be others than those of a household with the same payments: the app booked
	// some for the bill or moved it on, or the payment of the loan was another one before.
	other bool
}

// TestRandomLoanTermsKeepWhatIsBooked pays, edits, moves and removes payments of a loan, changes its payment, its taxes,
// its rate and the exchange rate, splits entries, and lets the app book the bill by itself, down to nothing owed. After
// every step Loans and Debt show what the next payment will book, and:
//
//   - a new payment, new taxes and a new exchange rate change no entry, and open no due date again,
//   - a corrected rate leaves taxes as they are, but for a payment that was the last one with only one of the rates, and the lines of a split always add up,
//   - Pay and "Mark as paid" book nothing for a due date that is dealt with,
//   - nothing is due on a loan that owes nothing, and nothing booked to it by itself,
//   - the entries of the app are those of a household that entered the payments as they are now, in order, as long as
//     the loan asks for the same.
func TestRandomLoanTermsKeepWhatIsBooked(t *testing.T) {
	first, count := loanSeeds(24)
	for seed := first; seed < first+count && !t.Failed(); seed++ {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) { newTermsHome(t, seed).run(25) })
	}
}

func newTermsHome(t *testing.T, seed int) *termsHome {
	h := &termsHome{loanHome: newLoanHome(t, seed)}
	pick := func(of ...int64) int64 { return of[h.random.IntN(len(of))] }
	h.taxes = pick(0, 200_00, 200_00)
	payment, opening := pick(1_500_00, 1_500_00, 1_500_00, 0), pick(900_00, 5_000_00, 30_000_00, 200_000_00)
	billed := pick(0, 1_500_00, 1_500_00, 50_00, 1_800_00)
	h.bill, h.billed = billed > 0, billed
	if payment == 0 {
		h.taxes = 0 // the form asks for a payment that contains them
	}
	h.must(h.change(func(tx *kernel.Tx) error {
		loan, err := kernel.Require(tx, kernel.Accounts, "loan")
		if err != nil {
			return err
		}
		loan.MinPayment, loan.OpeningBalance = usd(payment), usd(-opening)
		if part := usd(h.taxes); payment > 0 {
			loan.PaymentIncludes = &part
		} else {
			loan.TermMonths, loan.OriginationDate = 36, dueIn(2026, time.January, h.day)
		}
		if err := kernel.Put(tx, kernel.Accounts, loan); err != nil {
			return err
		}
		bill, err := kernel.Require(tx, kernel.Recurring, "bill")
		if err != nil {
			return err
		}
		if !h.bill {
			_, err := kernel.Delete(tx, kernel.Recurring, "bill")
			return err
		}
		bill.Amount, bill.AccountID, bill.Autopost = usd(-billed), "dollars", h.random.IntN(4) == 0
		return kernel.Put(tx, kernel.Recurring, bill)
	}))
	h.must(h.change(func(tx *kernel.Tx) error { // the household begins with this
		loan, err := kernel.Require(tx, kernel.Accounts, "loan")
		if err != nil {
			return err
		}
		loan.PastPayments = nil
		return kernel.Put(tx, kernel.Accounts, loan)
	}))
	return h
}

func (h *termsHome) run(steps int) {
	for h.made < steps && !h.t.Failed() {
		h.now = h.now.AddDate(0, 0, 1+h.random.IntN(14))
		sent, before := slices.Clone(h.sent), h.dump()
		receipt := h.step()
		h.made++
		h.check()
		if h.t.Failed() || len(receipt.Changes) == 0 {
			continue
		}
		after := h.dump()
		back, err := h.h.Kernel.Undo(h.t.Context(), receipt)
		h.must(err)
		if now := h.dump(); !bytes.Equal(before, now) {
			h.t.Fatalf("seed %d: Undo of %s leaves other records: %s", h.seed, h.last, difference(before, now))
		}
		if h.random.IntN(6) == 0 {
			h.sent = sent
			h.last += ", undone"
			h.check()
			continue
		}
		_, err = h.h.Kernel.Undo(h.t.Context(), back)
		h.must(err)
		if now := h.dump(); !bytes.Equal(after, now) {
			h.t.Fatalf("seed %d: Redo of %s leaves other records: %s", h.seed, h.last, difference(after, now))
		}
	}
}

func (h *termsHome) fail(format string, args ...any) {
	h.t.Helper()
	var list []string
	for _, p := range h.sent {
		list = append(list, fmt.Sprintf("%s %d", p.day.Format("01-02"), p.amount))
	}
	h.t.Errorf("seed %d, step %d on %s after %s: %s\npaid %s, due on day %d, terms %+v", h.seed, h.made, h.now.Format(time.DateOnly), h.last, fmt.Sprintf(format, args...),
		strings.Join(list, ", "), h.day, h.saved())
}

// saved is what the loan asks for, now and before.
func (h *termsHome) saved() string {
	loan, err := kernel.Query(h.t.Context(), h.h.Kernel, func(r kernel.Reader) (domain.Account, error) { return kernel.Require(r, kernel.Accounts, "loan") })
	h.must(err)
	return fmt.Sprintf("%v with %v, before %+v", loan.MinPayment, loan.PaymentIncludes, loan.PastPayments)
}

func (h *termsHome) step() kernel.Receipt {
	h.t.Helper()
	today, ctx := h.now.Truncate(24*time.Hour), h.t.Context()
	kind := h.random.IntN(14)
	if len(h.sent) == 0 && kind >= 6 && kind < 9 {
		kind = 0
	}
	switch kind {
	case 6, 7, 8: // another amount or day, or no payment at all
		at := h.random.IntN(len(h.sent))
		p := &h.sent[at]
		row := transfer.RowID(p.id, "in")
		if kind == 8 {
			h.last = fmt.Sprintf("removing the %d of %s", p.amount, p.day.Format(time.DateOnly))
			refs, err := h.h.Transactions.Refs(ctx, []string{row})
			h.must(err)
			receipt, err := h.h.Transactions.Remove(ctx, refs)
			h.must(err)
			h.sent = slices.Delete(slices.Clone(h.sent), at, at+1)
			return receipt
		}
		form, err := h.h.Transactions.Form(ctx, row, transactions.Seed{})
		h.must(err)
		h.last = fmt.Sprintf("editing the %d of %s", p.amount, p.day.Format(time.DateOnly))
		h.sent = slices.Clone(h.sent)
		p = &h.sent[at]
		if kind == 6 {
			p.amount = h.size()
			size := usd(p.amount)
			form.Edit.Amount = &size
			h.last += fmt.Sprintf(" to %d", p.amount)
		} else {
			p.day = today.AddDate(0, 0, -h.random.IntN(40))
			form.Edit.Day = p.day
			h.last += " to " + p.day.Format(time.DateOnly)
		}
		receipt, err := h.h.Transactions.Edit(ctx, form.Edit)
		h.must(err)
		return receipt
	case 9: // another payment, other taxes, or both
		h.last, h.other = "another payment", true
		return h.unchanged(today, func() kernel.Receipt {
			return h.terms(func(edit *loans.Edit) {
				if h.random.IntN(2) == 0 || edit.Payment == nil || !edit.Payment.IsPositive() {
					payment := usd(1_300_00 + h.random.Int64N(5)*100_00)
					edit.Payment = &payment
				}
				if h.random.IntN(2) == 0 {
					h.taxes = h.random.Int64N(4) * 100_00
					part := usd(h.taxes)
					edit.Includes = &part
				}
			})
		})
	case 10: // the old rate was wrong
		if h.apr == 0 {
			break // nothing is booked at 0 %, and only what is booked is corrected
		}
		was := h.rows()
		receipt := h.terms(func(edit *loans.Edit) {
			rate, err := money.Percent([]float64{6, 9, 7.777}[h.random.IntN(3)]) // float: a rate as it is typed
			h.must(err)
			if edit.Rate == nil || edit.Rate.Cmp(rate) != 0 {
				edit.Rate, edit.RateKind = &rate, loans.RateWasWrong
			}
		})
		h.last = "a corrected rate"
		h.sameTaxes(was, h.rows())
		return receipt
	case 11: // the rate of the euro
		h.last = "another exchange rate"
		return h.unchanged(today.AddDate(1, 0, 0), func() kernel.Receipt {
			page, err := h.h.Settings.Currencies(ctx)
			h.must(err)
			for _, rate := range page.Rates {
				if rate.Code == "EUR" {
					receipt, err := h.h.Settings.SetRate(ctx, settings.RateEdit{RateDraft: settings.RateDraft{Code: "EUR", Worth: fmt.Sprintf("1.%02d", 5+h.random.IntN(40)), Day: today}, Stamp: rate.Stamp})
					h.must(err)
					return receipt
				}
			}
			return kernel.Receipt{}
		})
	case 12: // a split of an entry that the app booked
		h.last = "a split"
		for _, row := range h.rows() {
			if strings.HasPrefix(row.ID, repay.InterestPrefix) || strings.HasPrefix(row.ID, repay.IncludedPrefix) {
				if first := row.Amount.Amount / 4; first != 0 && h.random.IntN(2) == 0 {
					row.SetSplits([]domain.CategorySplit{{MemberID: "a", Amount: usd(first)}, {MemberID: "b", Amount: usd(row.Amount.Amount - first)}})
					h.must(h.change(func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Transactions, row) }))
				}
			}
		}
		return kernel.Receipt{}
	case 13:
		if !h.bill {
			break
		}
		h.last = "what the app books"
		rows := len(h.rows())
		posted, err := h.h.Recurring.PostDue(ctx)
		h.must(err)
		// Also when it only moved the bill on, past due dates for which nothing was left: the bill of now says nothing of them.
		h.other = h.other || len(h.rows()) != rows || len(posted.Changes) > 0
		return posted.Receipt
	}
	p := sentPayment{fmt.Sprintf("t%02d", h.made), today, h.size()}
	if h.random.IntN(4) == 0 {
		p.day = today.AddDate(0, 0, -h.random.IntN(12))
	}
	h.last = fmt.Sprintf("paying %d on %s", p.amount, p.day.Format(time.DateOnly))
	h.sent = append(slices.Clone(h.sent), p)
	return h.pay(h.loanHome, p)
}

// sameTaxes holds the taxes after a corrected rate against those before it. Only those of a payment that paid the loan off
// with them can go, when something is left with the interest of now, and only those of one that does so now can come.
func (h *termsHome) sameTaxes(was, is []domain.Transaction) {
	h.t.Helper()
	opening := h.opening()
	taxes := func(rows []domain.Transaction) map[string]domain.Transaction {
		out := map[string]domain.Transaction{}
		for _, row := range rows {
			if strings.HasPrefix(row.ID, repay.IncludedPrefix+"loan-") {
				out[row.Date.Format(time.DateOnly)] = row
			}
		}
		return out
	}
	paysOff := func(rows []domain.Transaction, with domain.Transaction) bool {
		left := opening + with.Amount.Amount
		for _, row := range rows {
			if row.AccountID == "loan" && row.ID != with.ID && !row.Date.After(with.Date) {
				left += row.Amount.Amount
			}
		}
		return left >= 0
	}
	before, after := taxes(was), taxes(is)
	for _, x := range []struct {
		what         string
		in, of       map[string]domain.Transaction
		whole, short []domain.Transaction
	}{{"gone", before, after, was, is}, {"new", after, before, is, was}} {
		for day, row := range x.in {
			if _, both := x.of[day]; !both && (!paysOff(x.whole, row) || len(before) != len(after) && paysOff(x.short, row)) {
				h.fail("the taxes and insurance of %s are %s: before %v, after %v", day, x.what, before, after)
			}
		}
	}
}

// opening is what the balance of the loan began with.
func (h *termsHome) opening() int64 {
	loan, err := kernel.Query(h.t.Context(), h.h.Kernel, func(r kernel.Reader) (domain.Account, error) { return kernel.Require(r, kernel.Accounts, "loan") })
	h.must(err)
	return loan.OpeningBalance.Amount
}

func (h *termsHome) pay(to *loanHome, p sentPayment) kernel.Receipt {
	h.t.Helper()
	paid, err := to.h.Accounts.Transfer(h.t.Context(), accounts.Transfer{ID: p.id, FromAccountID: "dollars", ToAccountID: "loan", Amount: usd(p.amount), Day: p.day})
	h.must(err)
	return paid.Receipt
}

// size is a whole payment, a half, a part, or more.
func (h *termsHome) size() int64 {
	return []int64{1_500_00, 1_500_00, 1_500_00, 750_00, 750_00, 200_00, 1_300_00, 1_800_00, 1 + h.random.Int64N(1_600_00)}[h.random.IntN(9)]
}

func (h *termsHome) terms(change func(edit *loans.Edit)) kernel.Receipt {
	h.t.Helper()
	form, err := h.h.Loans.Form(h.t.Context(), "loan")
	h.must(err)
	change(&form.Edit)
	receipt, err := h.h.Loans.SetTerms(h.t.Context(), form.Edit)
	h.must(err)
	return receipt
}

// unchanged does something that changes no entry and opens no due date again, or none before a day. Before somebody said for the first time
// what is paid a month, any payment was that of its due date. A bill that reaches the payment since then is no longer
// something extra with due dates of its own.
func (h *termsHome) unchanged(before time.Time, change func() kernel.Receipt) kernel.Receipt {
	h.t.Helper()
	unsaid, stands := strings.HasPrefix(h.saved(), "0 "), h.stands()
	rows, open := h.rows(), h.open()
	receipt := change()
	if rowsAfter := h.rows(); !slices.EqualFunc(rows, rowsAfter, func(x, y domain.Transaction) bool {
		return x.ID == y.ID && x.Amount == y.Amount && x.Date.Equal(y.Date)
	}) {
		h.fail("the entries changed from %+v to %+v", rows, rowsAfter)
	}
	after := h.open()
	for day := range after {
		if !open[day] && !unsaid && stands == h.stands() && day.Before(before) {
			h.fail("%s is open again: %v and not %v", day.Format(time.DateOnly), after, open)
		}
	}
	return receipt
}

// stands reports whether the bill is the payment of the loan.
func (h *termsHome) stands() bool {
	loan, err := kernel.Query(h.t.Context(), h.h.Kernel, func(r kernel.Reader) (domain.Account, error) { return kernel.Require(r, kernel.Accounts, "loan") })
	h.must(err)
	return h.billed >= loan.MinPayment.Amount
}

// open are the due dates of the loan and its bill that Bills lists until the end of next month.
func (h *termsHome) open() map[time.Time]bool {
	h.t.Helper()
	ahead, err := kernel.Query(h.t.Context(), h.h.Kernel, func(r kernel.Reader) ([]dues.Due, error) {
		book, err := dues.Read(r, h.now)
		if err != nil {
			return nil, err
		}
		return book.Ahead(h.now.Truncate(24*time.Hour).AddDate(0, 0, 40))
	})
	h.must(err)
	out := map[time.Time]bool{}
	for _, due := range ahead {
		out[due.Day] = true
	}
	return out
}

func (h *termsHome) check() {
	h.t.Helper()
	today, ctx := h.now.Truncate(24*time.Hour), h.t.Context()
	if err := checkIntegrity(ctx, h.h.Kernel, today); err != nil {
		h.fail("%v", err)
	}
	for _, row := range h.rows() {
		if !row.SplitsReconcile() {
			h.fail("%s is %v, and its split %+v", row.ID, row.Amount, row.Splits)
		}
	}
	h.shown(h.fail)
	if testing.Verbose() {
		h.t.Log(h.made, h.now.Format("01-02"), h.last, h.booked(h.loanHome))
	}
	page, err := h.h.Loans.Page(ctx, loans.View{AccountID: "loan"})
	h.must(err)
	owed := page.Loan.Owed.Amount
	if h.bill {
		h.dealtWith(today)
		h.billOf(owed)
	}
	if open := h.open(); owed <= 0 && len(open) > 0 {
		h.fail("nothing is owed, and %v are due", slices.Collect(maps.Keys(open)))
	}
	if !h.other {
		h.replay()
	}
}

// billOf holds the bill against what is owed.
func (h *termsHome) billOf(owed int64) {
	h.t.Helper()
	page, err := h.h.Recurring.Page(h.t.Context(), recurring.View{})
	h.must(err)
	for _, item := range page.Items {
		if item.ID == "bill" && (item.Waits == recurring.WaitsPaidOff) != (owed <= 0) {
			h.fail("%d is owed, and the bill says %q", owed, item.Waits)
		}
	}
	// One that is late may pay all that is left, and then no regular one follows.
	if zero := page.Out.Month.Amount.IsZero(); owed <= 0 && !zero || owed > 5_000_00 && zero {
		h.fail("%d is owed, and the regular bills are %v a month", owed, page.Out.Month.Amount)
	}
	if owed > 0 {
		return
	}
	posted, err := h.h.Recurring.PostDue(h.t.Context())
	h.must(err)
	if posted.Count != 0 {
		h.fail("%d is owed, and the app booked %d by itself", owed, posted.Count)
	}
	if len(posted.Changes) > 0 { // the days have passed
		_, err = h.h.Kernel.Undo(h.t.Context(), posted.Receipt)
		h.must(err)
	}
}

// dealtWith asks Pay and "Mark as paid" for the due dates that are done:
//   - Pay always reports Already and changes nothing.
//   - MarkPaid on a due date settled on time (or already dealt/confirmed/paid off) changes nothing
//     at all (strictly zero receipt changes and identical store dump).
//   - MarkPaid on a due date settled only because a later payment was pulled back onto it records
//     the self-healing mark, frees the later payment off due, rebooks exact due-date interest/taxes
//     matching Loans/Debt preview (and replay when terms have not changed), and Undo restores the
//     exact prior store byte for byte.
func (h *termsHome) dealtWith(today time.Time) {
	h.t.Helper()
	ctx := h.t.Context()
	queryDue := func(due time.Time) (done, byLater bool, paid int64) {
		_, err := kernel.Query(ctx, h.h.Kernel, func(r kernel.Reader) (struct{}, error) {
			book, err := dues.Read(r, h.now)
			if err != nil {
				return struct{}{}, err
			}
			done, err = book.Settled("recurring:bill", due)
			if err != nil || !done {
				return struct{}{}, err
			}
			home := book.Payable()
			byLater, err = home.SettledByLater("recurring:bill", due)
			if err != nil {
				return struct{}{}, err
			}
			loan, err := kernel.Require(r, kernel.Accounts, "loan")
			if err != nil {
				return struct{}{}, err
			}
			p, err := home.Payments(loan)
			if err != nil {
				return struct{}{}, err
			}
			paid, err = p.PaidToward(due)
			return struct{}{}, err
		})
		h.must(err)
		return done, byLater, paid
	}
	nonShareRows := func(rows []domain.Transaction) []domain.Transaction {
		var out []domain.Transaction
		for _, r := range rows {
			if !repay.IsShare("loan", r.ID) {
				out = append(out, r)
			}
		}
		return out
	}
	for back := range time.Month(3) {
		due := dueIn(2026, today.Month()+1-back, h.day)
		if due.Before(h.first) {
			continue
		}
		done, byLater, paidBefore := queryDue(due)
		if !done {
			continue
		}
		beforeRows, beforeDump := h.rows(), h.dump()
		paid, err := h.h.Recurring.Pay(ctx, recurring.Payment{ID: "bill", Due: due})
		if err != nil && strings.Contains(err.Error(), recurring.ProblemNotDue) {
			continue // the bill went on to the next one
		}
		h.must(err)
		if !paid.Already || len(h.rows()) != len(beforeRows) {
			h.fail("%s is done, and Pay changed something: paid=%+v", due.Format(time.DateOnly), paid)
		}
		marked, err := h.h.Recurring.MarkPaid(ctx, "recurring:bill", due)
		h.must(err)
		if !byLater {
			if len(marked.Changes) != 0 || !bytes.Equal(h.dump(), beforeDump) {
				h.fail("%s was settled on time, and Mark as paid changed %d records", due.Format(time.DateOnly), len(marked.Changes))
			}
			continue
		}
		// Self-healing case: due was settled only by a later payment.
		if !marked.Changed() {
			h.fail("%s was settled only by a later payment, and Mark as paid changed nothing", due.Format(time.DateOnly))
		}
		if !slices.EqualFunc(nonShareRows(h.rows()), nonShareRows(beforeRows), func(a, b domain.Transaction) bool {
			return a.ID == b.ID && a.Amount == b.Amount && a.Date.Equal(b.Date) && a.AccountID == b.AccountID
		}) {
			h.fail("%s self-healing Mark as paid altered non-share transactions", due.Format(time.DateOnly))
		}
		doneAfter, byLaterAfter, paidAfter := queryDue(due)
		// When MarkAt dated the mark on due (because a payment also arrived on today) and another
		// payment already fell on due itself while the loan and bill share the month, pour() moves
		// the bill onto due's payment and leaves the loan short by the same amount, which the later
		// payment still fills. PaidToward(due) then equals paidBefore (never exceeds it).
		paidOn := func(d time.Time) bool {
			return slices.ContainsFunc(h.rows(), func(r domain.Transaction) bool {
				return r.AccountID == "loan" && r.IsTransfer() && r.Amount.IsPositive() && r.Date.Equal(d)
			})
		}
		sameDayMark := paidAfter == paidBefore && h.bill && paidOn(today) && paidOn(due)
		if !doneAfter || byLaterAfter || paidAfter > paidBefore || paidAfter == paidBefore && !sameDayMark {
			h.fail("%s after self-healing MarkPaid: done=%v byLater=%v paid=%d (was %d)", due.Format(time.DateOnly), doneAfter, byLaterAfter, paidAfter, paidBefore)
		}
		if err := checkIntegrity(ctx, h.h.Kernel, today); err != nil {
			h.fail("%s after self-healing MarkPaid: %v", due.Format(time.DateOnly), err)
		}
		// No due date may be charged interest twice, and Loans/Debt preview must match what the next payment books.
		seenInt := map[string]bool{}
		for _, r := range h.rows() {
			if month, ok := repay.ShareMonthOf(repay.InterestPrefix, "loan", r.ID); ok {
				if seenInt[month] {
					h.fail("%s after self-healing MarkPaid: duplicate interest for %s", due.Format(time.DateOnly), month)
				}
				seenInt[month] = true
			}
		}
		h.shown(h.fail)
		if !h.other {
			h.replayWithPaidKey()
		}
		if _, err := h.h.Kernel.Undo(ctx, marked); err != nil {
			h.must(err)
		}
		if now := h.dump(); !bytes.Equal(beforeDump, now) {
			h.fail("%s: Undo of self-healing MarkPaid leaves other records: %s", due.Format(time.DateOnly), difference(beforeDump, now))
		}
	}
}

// replayWithPaidKey verifies that booked loan shares match a fresh household with the current
// bills.PaidKey and payments entered in chronological order.
func (h *termsHome) replayWithPaidKey() {
	h.t.Helper()
	paidRaw, err := kernel.Query(h.t.Context(), h.h.Kernel, func(r kernel.Reader) (string, error) {
		v, _, err := kernel.Value(r, kernel.Values, bills.PaidKey)
		return v, err
	})
	h.must(err)
	h.replayWith(paidRaw)
}

// replay enters the payments as they are now, in order, for a loan with the terms and the bill of now, and compares the
// entries. The bill says which due dates were open, so it says as well for which one a payment has taxes, and the exchange
// rates say how much of a bill in euros a payment is.
func (h *termsHome) replay() {
	h.replayWith("")
}

func (h *termsHome) replayWith(paidRaw string) {
	h.t.Helper()
	loan, err := kernel.Query(h.t.Context(), h.h.Kernel, func(r kernel.Reader) (domain.Account, error) { return kernel.Require(r, kernel.Accounts, "loan") })
	h.must(err)
	household, err := kernel.Query(h.t.Context(), h.h.Kernel, kernel.Settings)
	h.must(err)
	var bill domain.Recurring
	if h.bill {
		bill, err = kernel.Query(h.t.Context(), h.h.Kernel, func(r kernel.Reader) (domain.Recurring, error) { return kernel.Require(r, kernel.Recurring, "bill") })
		h.must(err)
	}
	other := newLoanHome(h.t, h.seed)
	other.now = h.now
	h.must(other.change(func(tx *kernel.Tx) error {
		if err := kernel.PutSettings(tx, household); err != nil {
			return err
		}
		if paidRaw != "" {
			if err := kernel.SetValue(tx, kernel.Values, bills.PaidKey, paidRaw); err != nil {
				return err
			}
		}
		var err error
		if h.bill {
			err = kernel.Put(tx, kernel.Recurring, bill)
		} else {
			_, err = kernel.Delete(tx, kernel.Recurring, "bill")
		}
		if err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Accounts, loan)
	}))
	h.must(other.change(func(tx *kernel.Tx) error { // with their own past payments and amounts
		if h.bill {
			if err := kernel.Put(tx, kernel.Recurring, bill); err != nil {
				return err
			}
		}
		return kernel.Put(tx, kernel.Accounts, loan)
	}))
	list := slices.Clone(h.sent)
	slices.SortStableFunc(list, func(x, y sentPayment) int { return x.day.Compare(y.day) })
	for _, p := range list {
		h.pay(other, p)
	}
	if got, want := h.booked(h.loanHome), h.booked(other); !slices.Equal(got, want) {
		h.fail("booked is\n%v, and with the payments entered in order\n%v", got, want)
	}
}

// booked are the entries of the app in a household, by day.
func (h *termsHome) booked(of *loanHome) []string {
	h.t.Helper()
	var out []string
	for _, row := range of.rows() {
		for _, prefix := range []string{repay.InterestPrefix, repay.IncludedPrefix} {
			if strings.HasPrefix(row.ID, prefix) && row.Amount.Amount != 0 {
				out = append(out, fmt.Sprintf("%s%s %d", prefix, row.Date.Format("01-02"), row.Amount.Amount))
			}
		}
	}
	slices.Sort(out)
	return out
}

// difference is where two texts part.
func difference(x, y []byte) string {
	at := 0
	for at < min(len(x), len(y)) && x[at] == y[at] {
		at++
	}
	part := func(of []byte) string { return strconv.Quote(string(of[max(0, at-200):min(len(of), at+200)])) }
	return fmt.Sprintf("%s\nand not\n%s", part(y), part(x))
}
