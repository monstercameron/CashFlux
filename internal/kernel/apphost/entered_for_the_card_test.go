// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
)

// TestATransferEnteredForTheCardIsCountedOnce is worked out by hand. Checking has $1,000 on 10 May, and the card a bill of
// $300 on 25 May. Somebody enters a transfer to the card for 20 May. On 31 May Checking has $1,000 less the transfer, less what
// it leaves of the bill. Both were taken off in full in Bills, Planning, Home and the days ahead of Checking.
func TestATransferEnteredForTheCardIsCountedOnce(t *testing.T) {
	for _, tt := range []struct{ transfer, left, end int64 }{{300_00, 0, 700_00}, {100_00, 200_00, 700_00}, {350_00, 0, 650_00}} {
		h := newBooks(t)
		h.now = onDay(2026, 5, 10).Add(9 * time.Hour)
		h.account("chk", "chk", domain.TypeChecking, "USD", 1_000_00)
		h.account("visa", "visa", domain.TypeCreditCard, "USD", -5_000_00)
		_, err := h.h.Recurring.Add(h.ctx, recurring.Draft{ID: "card", Name: "card", Amount: dollars(-300_00), Cadence: domain.CadenceMonthly, NextDue: onDay(2026, 5, 25), AccountID: "chk", PaysAccountID: "visa"})
		h.ok(err)
		_, err = h.h.Accounts.Transfer(h.ctx, accounts.Transfer{ID: "t", FromAccountID: "chk", ToAccountID: "visa", Amount: dollars(tt.transfer), Day: onDay(2026, 5, 20)})
		h.ok(err)

		until := onDay(2026, 5, 31)
		forecast, err := kernel.Query(h.ctx, h.h.Kernel, func(r kernel.Reader) (dues.Forecast, error) {
			book, err := dues.Read(r, h.h.Kernel.Now())
			if err != nil {
				return dues.Forecast{}, err
			}
			return book.Forecast(until)
		})
		h.ok(err)
		if got := forecast.End.Amount; got != tt.end {
			t.Errorf("after a transfer of %d the cash is expected to end at %d, want %d", tt.transfer, got, tt.end)
		}
		page, err := h.h.Recurring.Page(h.ctx, recurring.View{From: h.now, To: until})
		h.ok(err)
		left := int64(0)
		for _, d := range page.Agenda.Dues {
			if d.BillID != "" {
				left -= d.Amount.Amount
			}
		}
		if left != tt.left || page.Agenda.ToPay.Amount.Amount != tt.transfer+tt.left {
			t.Errorf("after a transfer of %d Bills asks for %d and lists %d in all, want %d and %d", tt.transfer, left, page.Agenda.ToPay.Amount.Amount, tt.left, tt.transfer+tt.left)
		}
		details, err := h.h.Accounts.Details(h.ctx, "chk", 6)
		h.ok(err)
		for _, day := range details.Ahead {
			if day.Day.Equal(until) && day.Amount.Amount != tt.end {
				t.Errorf("after a transfer of %d Checking is expected to hold %d, want %d", tt.transfer, day.Amount.Amount, tt.end)
			}
		}
	}
}
