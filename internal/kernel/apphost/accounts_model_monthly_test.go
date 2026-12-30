// SPDX-License-Identifier: MIT

package apphost_test

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// TestTheMonthlyTransfersMoveWhatTheBooksSay turns on both transfers that run by themselves in random households, and
// works out what they move a second way: what is above the amount to keep and what goals have there, and what last
// month's purchases need up to a whole unit.
func TestTheMonthlyTransfersMoveWhatTheBooksSay(t *testing.T) {
	var together sync.Mutex
	seen := map[string]int{}
	t.Run("households", func(t *testing.T) {
		for seed := range uint64(90) {
			t.Run(fmt.Sprint("seed_", seed), func(t *testing.T) {
				t.Parallel()
				h := newAMHome(t, seed+4000, map[string]int{})
				h.now = h.today().AddDate(0, 0, 20-h.now.Day()).Add(12 * time.Hour) // the 20th, so that last month is near
				for range 8 {
					amOne(h, h.pay, h.aside, h.aside, h.transfer, h.correct)()
				}
				var cash []domain.Account
				for _, a := range h.books().accounts {
					if a.Type == domain.TypeChecking || a.Type == domain.TypeSavings {
						cash = append(cash, a)
					}
				}
				if len(cash) < 2 {
					return
				}
				for i := range 3 {
					d := transactions.Draft{ID: h.id("t"), AccountID: cash[0].ID, Day: h.today().AddDate(0, 0, -21-7*i), Payee: "Shop", Amount: mcAmt(h.amount(), cash[0].Currency), CategoryID: "fun"}
					h.do("payment", func() (kernel.Receipt, error) { return h.host.Transactions.Add(h.ctx, d) })
				}
				h.monthly(cash[0], cash[1]) // once: what somebody took back is not moved again in the same month
				together.Lock()
				defer together.Unlock()
				for what, times := range h.seen {
					seen[what] += times
				}
			})
		}
	})
	t.Log(seen)
	for what, least := range map[string]int{"monthly, moved": 15, "monthly, nothing": 5, "monthly, no rate": 5, "round-up, moved": 15} {
		if seen[what] < least {
			t.Errorf("only %d times: %s", seen[what], what)
		}
	}
}

// monthly runs both transfers from one account to another and takes them back.
func (h *amHome) monthly(from, to domain.Account) {
	h.Helper()
	b, keep := h.books(), amOne(h, 0, h.rnd.Int64N(2_000), h.rnd.Int64N(50_000))
	h.prefers(map[string]any{"sweepEnabled": true, "sweepFromAccountId": from.ID, "sweepToAccountId": to.ID, "sweepBufferMinor": keep,
		"roundUpEnabled": true, "roundUpFromAccountId": from.ID, "roundUpToAccountId": to.ID, "roundUpLastPeriod": "2020-01"})
	aside, known := b.set(from)
	floor, rated := b.in(keep, b.base, from.Currency)
	_, arrives := b.in(1, from.Currency, to.Currency)
	month := mcDay(b.today.Year(), b.today.Month(), 1)
	change := func(start time.Time) (small int64) {
		for _, t := range b.entries[from.ID] {
			if t.Amount.Amount < 0 && t.TransferAccountID == "" && !t.OnlyCorrects() && !t.Date.Before(start) && t.Date.Before(start.AddDate(0, 1, 0)) {
				step := max(amUnits[from.Currency], 100)
				small += (step - -t.Amount.Amount%step) % step
			}
		}
		return small
	}
	small, waits := change(month.AddDate(0, -1, 0)), int64(0)
	// The change of last month leaves today, and that of this month on the first of the next, so both stay.
	for _, batch := range []int64{small, change(month)} {
		if value, ok := b.in(batch, from.Currency, to.Currency); ok && value != 0 {
			waits += batch
		}
	}
	spare := max(0, b.now(from)-floor-aside-waits)
	for _, run := range []struct {
		name string
		do   func() (accounts.AutomaticMove, error)
		want int64
		can  bool
	}{
		{"monthly", func() (accounts.AutomaticMove, error) { return h.host.Accounts.RunMonthlySweep(h.ctx, "Extra") }, spare, rated && known},
		{"round-up", func() (accounts.AutomaticMove, error) { return h.host.Accounts.RunMonthlyRoundUp(h.ctx, "Change") }, small, true},
	} {
		what := fmt.Sprint(run.name, " from ", from.Name, " to ", to.Name)
		got, err := run.do()
		if _, whole := b.in(run.want, from.Currency, to.Currency); err != nil {
			h.seen[run.name+", no rate"]++
			value, _ := b.in(run.want, from.Currency, to.Currency)
			h.is(what+", refused with a reason", run.can && (run.want == 0 || whole && value != 0), false)
			continue
		}
		h.is(what, got.Amount.Amount, run.want)
		h.is(what+", can be done", run.can && (run.want == 0 || arrives), true)
		if run.want == 0 {
			h.seen[run.name+", nothing"]++
			continue
		}
		h.seen[run.name+", moved"]++
		value, _ := b.in(run.want, from.Currency, to.Currency)
		after := h.books()
		h.is(what+", left", after.now(from), b.now(from)-run.want)
		h.is(what+", arrived", after.now(to), b.now(to)+value)
		_, err = h.host.Kernel.Undo(h.ctx, got.Receipt)
		h.must(err)
		h.is(what+", taken back", h.books().now(from), b.now(from))
	}
}

// prefers writes the preferences of the household.
func (h *amHome) prefers(values map[string]any) {
	h.Helper()
	raw, err := json.Marshal(values)
	h.must(err)
	_, err = h.host.Kernel.Do(h.ctx, kernel.Command{Name: "test.prefers", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.SettingValues, "cashflux:prefs", string(raw))
	}})
	h.must(err)
}
