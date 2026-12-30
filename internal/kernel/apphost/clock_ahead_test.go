// SPDX-License-Identifier: MIT

package apphost_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/money"
)

// An account comes from a device whose clock is an hour ahead. Here it is undone on Activity and put back.
func TestAnAccountOfADeviceWithAFastClockIsUndoneAndPutBack(t *testing.T) {
	for _, ahead := range []time.Duration{0, time.Hour} {
		t.Run(ahead.String(), func(t *testing.T) {
			at := filesDay(10)
			e := newC52Env(t, at)
			e.app.SetClock(func() time.Time { return at.Add(ahead) })
			made, err := e.host.Accounts.Add(e.ctx, accounts.Draft{
				ID:      "A",
				Details: accountedit.Details{Name: "Savings", Type: domain.TypeSavings, Currency: "USD", OwnerID: domain.GroupOwnerID},
				Start:   &accounts.Start{Amount: money.New(500_00, "USD")},
			})
			if err != nil {
				t.Fatal(err)
			}
			there := len(e.app.Accounts())
			// This device, whose clock is right, has the records and the history of the other one.
			e.app.SetClock(func() time.Time { return at.Add(time.Minute) })
			here, err := apphost.New(e.app, apphost.Options{})
			if err != nil {
				t.Fatal(err)
			}
			for i, want := range []int{there - 1, there, there - 1, there} {
				plan, err := here.Activity.Plan(e.ctx, made.EntryID)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := here.Activity.Undo(e.ctx, made.EntryID, plan.Stamp); err != nil {
					t.Fatalf("time %d: %v, and the plan says %v", i+1, err, plan.Blocked)
				}
				if got := len(e.app.Accounts()); got != want {
					t.Errorf("time %d: %d accounts, want %d", i+1, got, want)
				}
			}
		})
	}
}
