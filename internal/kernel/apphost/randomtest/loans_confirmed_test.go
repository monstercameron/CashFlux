// SPDX-License-Identifier: MIT

package randomtest

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

const (
	confirmedPayment = 400_00
	confirmedTaxes   = 50_00
)

// confirmedHome has a loan with $50.00 for taxes in every payment of $400.00.
type confirmedHome struct {
	*loanHome
	bill bool // there is a bill for it
	pays []loanPaid
	// said are all days on which the balance was confirmed.
	said []time.Time
	seen map[string]int
}

// TestRandomConfirmedLoansBookTaxesForWhatIsPaid pays loans in parts, late and not at all, and confirms what is owed in
// between. After every step, after its Undo and after its Redo a due date is paid on the pages when, and only when, its
// taxes are booked. The test works out itself what each due date got, and which one is late.
// A whole payment ahead of its days is left out: it is a payment of the next due date for the household, and something
// extra for the lender (repay.Book.paidDues).
func TestRandomConfirmedLoansBookTaxesForWhatIsPaid(t *testing.T) {
	first, count := loanSeeds(24)
	seen := map[string]int{}
	for seed := first; seed < first+count && !t.Failed(); seed++ {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) { newConfirmedHome(t, seed, seen).run(25) })
	}
	for _, what := range []string{"paid", "late", "over", "confirmed", "changed", "removed"} {
		if count >= 24 && seen[what] < 10 {
			t.Errorf("%q happened %d times, which says little: %v", what, seen[what], seen)
		}
	}
}

func newConfirmedHome(t *testing.T, seed int, seen map[string]int) *confirmedHome {
	h := &confirmedHome{loanHome: newLoanHome(t, seed), seen: seen}
	h.bill = h.random.IntN(4) == 0
	h.said = []time.Time{h.now.Truncate(24 * time.Hour)}
	h.must(h.change(func(tx *kernel.Tx) error {
		loan, err := kernel.Require(tx, kernel.Accounts, "loan")
		if err != nil {
			return err
		}
		loan.MinPayment, loan.PaymentIncludes, loan.BalanceAsOf = usd(confirmedPayment), new(usd(confirmedTaxes)), h.now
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
		bill.Amount, bill.AccountID = usd(-confirmedPayment), "dollars"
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

func (h *confirmedHome) run(steps int) {
	for h.made < steps && !h.t.Failed() {
		h.now = h.now.AddDate(0, 0, h.random.IntN(16)) // also twice on one day
		pays, said, before := slices.Clone(h.pays), slices.Clone(h.said), h.dump()
		receipt := h.step()
		h.made++
		if len(receipt.Changes) == 0 {
			continue
		}
		_, ahead := h.given()
		if !ahead {
			h.check()
		}
		after, now, confirmed := h.dump(), h.pays, h.said
		back, err := h.h.Kernel.Undo(h.t.Context(), receipt)
		h.must(err)
		if !bytes.Equal(before, h.dump()) {
			h.t.Fatalf("seed %d: Undo of %s leaves other records", h.seed, h.last)
		}
		h.pays, h.said = pays, said
		h.last += ", undone"
		h.check()
		if ahead {
			continue
		}
		_, err = h.h.Kernel.Undo(h.t.Context(), back)
		h.must(err)
		if !bytes.Equal(after, h.dump()) {
			h.t.Fatalf("seed %d: Redo of %s leaves other records", h.seed, h.last)
		}
		h.pays, h.said = now, confirmed
		h.last += " and done again"
		h.check()
	}
}

// step pays, confirms, or changes or removes a payment. One from before the last confirmed balance stays as it is: that
// balance has it already, with its taxes or without, so nothing is booked for it any more.
func (h *confirmedHome) step() kernel.Receipt {
	h.t.Helper()
	today, ctx := h.now.Truncate(24*time.Hour), h.t.Context()
	size := []int64{100_00, 150_00, 250_00, 400_00, 400_00, 400_00}[h.random.IntN(6)]
	since := slices.IndexFunc(h.pays, func(p loanPaid) bool { return !p.day.Before(h.said[len(h.said)-1]) })
	switch what := h.random.IntN(12); {
	case what < 2:
		h.last = "confirmed"
		h.seen["confirmed"]++
		h.said = append(h.said, today)
		receipt, err := h.h.Accounts.ConfirmBalances(ctx, "loan")
		h.must(err)
		return receipt
	case what < 8 || since < 0:
		id := fmt.Sprintf("p%02d", h.made)
		h.last = fmt.Sprintf("paid %d", size/100)
		h.pays = append(h.pays, loanPaid{id: id, day: today, arrives: size})
		result, err := h.h.Accounts.Transfer(ctx, accounts.Transfer{ID: id, FromAccountID: "dollars", ToAccountID: "loan", Amount: usd(size), Day: today})
		h.must(err)
		return result.Receipt
	default:
		slices.SortStableFunc(h.pays, func(a, b loanPaid) int { return a.day.Compare(b.day) })
		since = slices.IndexFunc(h.pays, func(p loanPaid) bool { return !p.day.Before(h.said[len(h.said)-1]) })
		i := since + h.random.IntN(len(h.pays)-since)
		p := h.pays[i]
		h.pays = slices.Delete(slices.Clone(h.pays), i, i+1)
		receipt, err := h.h.Kernel.Do(ctx, kernel.Command{Name: "test.payment", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			for _, side := range []string{"in", "out"} {
				row, err := kernel.Require(tx, kernel.Transactions, transfer.RowID(p.id, side))
				if err != nil {
					return err
				}
				if what < 10 {
					if _, err = kernel.Delete(tx, kernel.Transactions, row.ID); err != nil {
						return err
					}
					continue
				}
				if row.Amount.Amount = size; side == "out" {
					row.Amount.Amount = -size
				}
				if err := kernel.Put(tx, kernel.Transactions, row); err != nil {
					return err
				}
			}
			return nil
		}})
		h.must(err)
		if what < 10 {
			h.last = "removed " + p.id
			h.seen["removed"]++
			return receipt
		}
		h.last = fmt.Sprintf("changed %s to %d", p.id, size/100)
		h.seen["changed"]++
		p.arrives = size
		h.pays = append(h.pays, p)
		return receipt
	}
}

// dueBefore is the last due date before a day.
func (h *confirmedHome) dueBefore(day time.Time) time.Time {
	if due := dueIn(day.Year(), day.Month(), h.day); due.Before(day) {
		return due
	}
	return dueIn(day.Year(), day.Month()-1, h.day)
}

// begins is the first day on which a payment is for a due date.
func (h *confirmedHome) begins(due time.Time) time.Time {
	return h.dueBefore(due).AddDate(0, 0, repay.GraceDays+1)
}

func (h *confirmedHome) after(due time.Time) time.Time {
	return dueIn(due.Year(), due.Month()+1, h.day)
}

// given is what each due date got. A bill lists the older ones until they are paid. Without one, late money is what the due
// date before lacks, when somebody had said before it was due what is owed, and did not say it again since. The rest is for
// the due date in whose days it came, or for the next one. ahead says that one got a whole payment before its days began.
func (h *confirmedHome) given() (out map[time.Time]int64, ahead bool) {
	out = map[time.Time]int64{}
	list := slices.Clone(h.pays)
	slices.SortFunc(list, func(a, b loanPaid) int {
		return cmp.Or(a.day.Compare(b.day), cmp.Compare(b.arrives, a.arrives), strings.Compare(a.id, b.id))
	})
	for _, p := range list {
		due, rest := h.dueBefore(p.day), p.arrives
		for !p.day.Before(h.begins(h.after(due))) {
			due = h.after(due)
		}
		fill := func(older time.Time) {
			late := min(rest, max(0, confirmedPayment-out[older]))
			out[older] += late
			rest -= late
		}
		if before := h.dueBefore(due); h.bill {
			for older := h.first; older.Before(due); older = h.after(older) {
				fill(older)
			}
		} else if p.day.Before(due) && !before.Before(h.said[0]) &&
			!slices.ContainsFunc(h.said, func(at time.Time) bool { return before.Before(at) && at.Before(p.day) }) {
			fill(before)
		}
		if out[due] >= confirmedPayment {
			due = h.after(due)
		}
		if out[due] += rest; out[due] >= confirmedPayment && p.day.Before(h.begins(due)) {
			ahead = true
		}
	}
	return out, ahead
}

// check compares every due date on the pages with the entries for taxes and with what the test expects.
func (h *confirmedHome) check() {
	h.t.Helper()
	today := h.now.Truncate(24 * time.Hour)
	want, _ := h.given()
	paid, entries := 0, 0
	for due := h.dueBefore(h.first); !due.After(today.AddDate(0, 2, 0)); due = h.after(due) {
		got, booked := h.paidAndBooked(due)
		if got != want[due] {
			h.fail("%s got %d on the pages, want %d", due.Format(time.DateOnly), got, want[due])
		}
		if whole := got >= confirmedPayment; whole != (booked > 0) {
			h.fail("%s got %d, and %d of taxes are booked for it", due.Format(time.DateOnly), got, booked)
		} else if whole {
			paid++
			h.seen["paid"]++
		}
	}
	for _, row := range h.rows() {
		if strings.HasPrefix(row.ID, repay.IncludedPrefix+"loan-") {
			entries++
		}
	}
	if entries != paid {
		h.fail("%d due dates are paid, and %d entries of taxes are booked", paid, entries)
	}
	if !h.bill {
		h.checkLate(today, want)
	}
}

// checkLate asks the list that every page reads for the last due date before today. It is there when it is not paid, what
// is owed was not confirmed since, and the household records its payments.
func (h *confirmedHome) checkLate(today time.Time, given map[time.Time]int64) {
	h.t.Helper()
	due := h.dueBefore(today)
	if h.dueBefore(today.AddDate(0, 0, 1)).Equal(today) {
		return // the next one is due today
	}
	over := due.Before(h.said[len(h.said)-1])
	want := !over && given[due] < confirmedPayment && len(h.pays) > 0
	listed, err := kernel.Query(h.t.Context(), h.h.Kernel, func(r kernel.Reader) ([]dues.Due, error) {
		book, err := dues.Read(r, h.now)
		if err != nil {
			return nil, err
		}
		return book.Listed(today)
	})
	h.must(err)
	is := slices.ContainsFunc(listed, func(d dues.Due) bool {
		return d.Day.Equal(due) && d.Amount.Amount == given[due]-confirmedPayment
	})
	if is != want || !want && len(listed) > 0 {
		h.fail("%s got %d and is late: %v, want %v; listed is %+v", due.Format(time.DateOnly), given[due], is, want, listed)
	}
	if want {
		h.seen["late"]++
	} else if over && given[due] < confirmedPayment {
		h.seen["over"]++
	}
}

func (h *confirmedHome) fail(format string, args ...any) {
	h.t.Helper()
	story := fmt.Sprintf("due on day %d, bill %v, confirmed", h.day, h.bill)
	for _, at := range h.said {
		story += at.Format(" 01-02")
	}
	for _, p := range h.pays {
		story += fmt.Sprintf(", %s %s %d", p.id, p.day.Format("01-02"), p.arrives/100)
	}
	h.t.Fatalf("seed %d, step %d on %s, %s: %s\n%s", h.seed, h.made, h.now.Format(time.DateOnly), h.last, fmt.Sprintf(format, args...), story)
}

// paidAndBooked are what a due date got on the pages, and the taxes that are booked for it.
func (h *confirmedHome) paidAndBooked(due time.Time) (paid, booked int64) {
	h.t.Helper()
	_, err := kernel.Query(h.t.Context(), h.h.Kernel, func(r kernel.Reader) (none struct{}, err error) {
		book, err := dues.Read(r, h.now)
		if err != nil {
			return none, err
		}
		loan, err := kernel.Require(r, kernel.Accounts, "loan")
		if err != nil {
			return none, err
		}
		home := book.Payable()
		payments, err := home.Payments(loan)
		if err != nil {
			return none, err
		}
		if paid, err = payments.PaidToward(due); err != nil {
			return none, err
		}
		booked, err = repay.NewBook(loan, h.rows(), h.now).AskedBy(&home).IncludedFor(due)
		return none, err
	})
	h.must(err)
	return paid, booked
}
