// SPDX-License-Identifier: MIT

package randomtest

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// noDevice is all that the settings need for an exchange rate.
type noDevice struct{ settings.Host }

func (noDevice) Service(context.Context) (settings.Service, error) { return settings.Service{}, nil }
func (noDevice) SyncStatus(context.Context) (settings.SyncStatus, error) {
	return settings.SyncStatus{}, nil
}
func (noDevice) LockStatus(context.Context) (settings.LockStatus, error) {
	return settings.LockStatus{}, nil
}
func (noDevice) Books(context.Context) (settings.Books, error) { return settings.Books{}, nil }
func (noDevice) Outside(context.Context) (settings.Permission, error) {
	return settings.PermissionRefused, nil
}
func (noDevice) Guard(settings.Guard) {}

func (h *loanHome) rows() []domain.Transaction {
	h.t.Helper()
	rows, err := kernel.Query(h.t.Context(), h.h.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) { return kernel.List(r, kernel.Transactions) })
	h.must(err)
	return rows
}

// shares are the interest, and the taxes and insurance, that are booked on the loan.
func (h *loanHome) shares() (interest, taxes int64) {
	h.t.Helper()
	for _, row := range h.rows() {
		switch {
		case strings.HasPrefix(row.ID, repay.InterestPrefix+"loan-"):
			interest -= row.Amount.Amount
		case strings.HasPrefix(row.ID, repay.IncludedPrefix+"loan-"):
			taxes -= row.Amount.Amount
		}
	}
	return interest, taxes
}

// copied is the same household on another device. What the app books there is not taken back here, which it would remember.
func (h *loanHome) copied() *loanHome {
	h.t.Helper()
	raw, err := h.app.ExportJSON()
	h.must(err)
	out := *h
	out.app, err = appstate.New(io.Discard, false)
	h.must(err)
	out.app.SetClock(func() time.Time { return out.now })
	h.must(out.app.ImportJSON(raw))
	out.h, err = apphost.New(out.app, apphost.Options{Settings: noDevice{}})
	h.must(err)
	return &out
}

// bookedByApp reports whether the app books the next payment by itself on a day. When it books nothing else, what
// is booked is held against next.
func (h *loanHome) bookedByApp(next *loans.Month, day time.Time, fail func(format string, args ...any)) bool {
	h.t.Helper()
	there := h.copied()
	there.now = day.Add(12 * time.Hour)
	interest, taxes := there.shares()
	posted, err := there.h.Recurring.PostDue(h.t.Context())
	h.must(err)
	was, total, found := map[string]bool{}, next.Payment.Amount+next.Includes.Amount, false
	for _, row := range h.rows() {
		was[row.ID] = true
	}
	for _, row := range there.rows() {
		found = found || !was[row.ID] && row.AccountID == "loan" && row.IsTransfer() && row.Amount.Amount == total && row.Date.Equal(next.Day)
	}
	if !found || posted.Count != 1 {
		return found
	}
	interestAfter, taxesAfter := there.shares()
	after, err := there.h.Loans.Page(h.t.Context(), loans.View{AccountID: "loan"})
	h.must(err)
	if more := after.Loan.Next; more != nil && more.Day.Equal(next.Day) && more.Payment.Amount+more.Includes.Amount == total {
		return false // next was the bill that somebody pays by hand, which asks for the same on the same day
	}
	if got, tax := interestAfter-interest, taxesAfter-taxes; got != next.Interest.Amount || tax != next.Includes.Amount || after.Loan.Owed.Amount != next.Left.Amount {
		fail("the app books the payment of %s on %s with %d of interest and %d for taxes, and leaves %v; shown were %v, %v and %v", next.Day.Format(time.DateOnly), day.Format(time.DateOnly),
			got, tax, after.Loan.Owed, next.Interest, next.Includes, next.Left)
	}
	return true
}

// shown pays what Loans and Debt show for the next payment, on its day, holds what is booked against what they said,
// and takes it back.
func (h *loanHome) shown(fail func(format string, args ...any)) {
	h.t.Helper()
	page, err := h.h.Loans.Page(h.t.Context(), loans.View{AccountID: "loan"})
	h.must(err)
	detail, err := h.h.Debt.Detail(h.t.Context(), "loan", debt.View{})
	h.must(err)
	next := page.Loan.Next
	if next == nil {
		if detail.Next.AccountID != "" {
			fail("Debt says %+v, and Loans has no next payment", detail.Next)
		}
		return
	}
	total := next.Payment.Amount + next.Includes.Amount
	if next.Interest.Amount+next.Principal.Amount+next.Includes.Amount != total {
		fail("%v of interest, %v of taxes and %v off the loan are not %d", next.Interest, next.Includes, next.Principal, total)
	}
	inIt, taxesInIt := usd(max(0, min(next.Interest.Amount, next.Payment.Amount))), usd(min(next.Includes.Amount, total)) // Debt says how much of the payment they are
	if got := detail.Next; got.Amount.Amount+got.Includes.Amount != total || got.Includes != taxesInIt || !got.Day.Equal(next.Day) || detail.NextInterest != inIt {
		fail("Debt says %v, %v for taxes and %v of interest by %s, and Loans %v, %v and %v by %s", got.Amount, got.Includes, detail.NextInterest, got.Day.Format(time.DateOnly),
			next.Payment, next.Includes, next.Interest, next.Day.Format(time.DateOnly))
	}
	if page.Loan.State == loans.Ends && page.Answer.Interest.Amount != detail.Interest {
		fail("%v of interest to go on Loans and %v on Debt", page.Answer.Interest.Amount, detail.Interest)
	}
	if total <= 0 {
		return
	}
	now, day := h.now, next.Day
	if today := now.Truncate(24 * time.Hour); day.Before(today) {
		day = today
	}
	if h.bookedByApp(next, day, fail) {
		return
	}
	h.now = day.Add(12 * time.Hour)
	interest, taxes := h.shares()
	paid, err := h.h.Accounts.Transfer(h.t.Context(), accounts.Transfer{ID: fmt.Sprint("shown", h.made), FromAccountID: "dollars", ToAccountID: "loan", Amount: usd(total), Day: day})
	h.must(err)
	interestAfter, taxesAfter := h.shares()
	after, err := h.h.Loans.Page(h.t.Context(), loans.View{AccountID: "loan"})
	h.must(err)
	if got, tax := interestAfter-interest, taxesAfter-taxes; got != next.Interest.Amount || tax != next.Includes.Amount || after.Loan.Owed.Amount != next.Left.Amount {
		fail("%d on %s books %d of interest and %d for taxes, and leaves %v; shown were %v, %v and %v", total, day.Format(time.DateOnly), got, tax, after.Loan.Owed, next.Interest, next.Includes, next.Left)
	}
	_, err = h.h.Kernel.Undo(h.t.Context(), paid.Receipt)
	h.must(err)
	h.now = now
}
