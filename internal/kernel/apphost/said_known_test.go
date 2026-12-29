// SPDX-License-Identifier: MIT

package apphost_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// edited changes the day and the amount of an entry.
func (e *c52Env) edited(id string, day int, minor int64) (kernel.Receipt, error) {
	e.t.Helper()
	form, err := e.host.Transactions.Form(e.ctx, id, transactions.Seed{})
	if err != nil {
		e.t.Fatal(err)
	}
	form.Edit.Day, form.Edit.Amount = sept(day), c52Money(minor, "USD")
	return e.host.Transactions.Edit(e.ctx, form.Edit)
}

// Somebody looks at the bank, enters what is in the account today, and then deletes a payment of the morning that is there
// twice. The balance went up by it, although the bank had said what there is. So it was when they corrected its amount, or
// gave a payment of yesterday the date of today.
func TestABalanceOfTodayHasWhatWasEnteredBefore(t *testing.T) {
	for name, change := range map[string]func(*c52Env) (kernel.Receipt, error){
		"deleted": func(e *c52Env) (kernel.Receipt, error) {
			return e.host.Transactions.Remove(e.ctx, []transactions.Ref{e.refOf("morning")})
		},
		"another amount":      func(e *c52Env) (kernel.Receipt, error) { return e.edited("morning", 30, 70_00) },
		"the day before":      func(e *c52Env) (kernel.Receipt, error) { return e.edited("morning", 29, 50_00) },
		"from the day before": func(e *c52Env) (kernel.Receipt, error) { return e.edited("yesterday", 30, 20_00) },
		"joined with a later copy": func(e *c52Env) (kernel.Receipt, error) {
			group, err := e.host.Duplicates.Compare(e.ctx, "copy", nil)
			if err != nil {
				return kernel.Receipt{}, err
			}
			if len(group.Effects) != 1 || group.Effects[0].After.Amount != 800_00 {
				e.t.Errorf("the comparison shows %+v", group.Effects)
			}
			return e.host.Duplicates.Merge(e.ctx, duplicates.Merge{Group: group.Entries, TickedIDs: group.Ticked})
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := joinHome(t)
			e.pay("yesterday", 29, -20_00, "food")
			e.pay("morning", 30, -50_00, "food")
			e.saysOf(30, 800_00)
			e.now = e.now.Add(time.Minute)
			if name == "joined with a later copy" {
				e.pay("copy", 30, -50_00, "food")
				e.heldAll("with a copy", map[int]int64{30: 750_00})
			}
			e.exactly(name, func() (kernel.Receipt, error) { return change(e) })
			e.heldAll(name, map[int]int64{30: 800_00})
			e.pay("evening", 30, -5_00, "food")
			e.heldAll("something new", map[int]int64{30: 795_00})
		})
	}
}
