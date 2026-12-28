// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
)

// Two devices each said on their own days what is owed on the same loan. A person decides, and the loan then has the days
// of the commands that stay: a day of one that goes would be half of a command, and the notice names the loan for it.
func TestALoanHasTheConfirmedDaysOfTheCommandsThatStay(t *testing.T) {
	for _, order := range homeOrders {
		homeStory(t, fmt.Sprint(order), max(2, len(order)), func(r *homeRun) {
			confirm := func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
				return h.Accounts.ConfirmBalances(ctx, "loan")
			}
			days := func(dev int) string {
				ds := r.devs[dev].data()
				a := ds.Accounts[slices.IndexFunc(ds.Accounts, func(a domain.Account) bool { return a.ID == "loan" })]
				var out []string
				for _, day := range append(slices.Clone(a.PastConfirmed), a.BalanceAsOf) {
					out = append(out, day.Format(time.DateOnly))
				}
				return strings.Join(out, " ")
			}
			r.day = 1
			r.must(0, "says what is owed", confirm)
			r.day = 20
			r.must(1, "says what is owed", confirm)
			r.day = 60
			r.must(0, "says what is owed", confirm)
			before := []string{days(0), days(1)}
			if !r.meet(order...) {
				r.t.Error("nobody was asked")
			}
			for i := range r.devs {
				if got := days(i); got != days(0) || !slices.Contains(before, got) {
					r.t.Errorf("device %c has %s, and before the devices had %v", 'a'+i, got, before)
				}
			}
			if !strings.Contains(strings.Join(r.drops, "\n"), "Name:Car loan") {
				r.t.Errorf("told %v", r.drops)
			}
		})
	}
}

// Two devices confirm the same accounts on their own days, and one of them enters a new value. On both, every account still
// goes back to the day it was added, whoever's confirmation stays.
func TestConfirmingOnTwoDevicesKeepsTheFirstDay(t *testing.T) {
	for _, order := range homeOrders {
		homeStory(t, fmt.Sprint(order), max(2, len(order)), func(r *homeRun) {
			since := func(dev int) string {
				var out []string
				for _, a := range r.devs[dev].data().Accounts {
					out = append(out, a.ID+" "+a.KnownFrom().UTC().Format(time.DateTime))
				}
				slices.Sort(out)
				return strings.Join(out, ", ")
			}
			confirm := func(ids ...string) homeDo {
				return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
					return h.Accounts.ConfirmBalances(ctx, ids...)
				}
			}
			first := since(0)
			r.day = 1
			r.must(0, "says that two are right", confirm("eloan", "loan"))
			r.day = 20
			r.must(1, "says that one is right", confirm("eloan"))
			r.meet(order...)
			r.day = 40
			r.must(1, "says that all are right", confirm("eloan", "loan"))
			r.meet(order...)
			for i, d := range r.devs {
				if got := since(i); got != first {
					r.t.Errorf("device %c goes back to %s, not %s", 'a'+i, got, first)
				}
				ds := d.data()
				euro := ds.Accounts[slices.IndexFunc(ds.Accounts, func(a domain.Account) bool { return a.ID == "eloan" })]
				if euro.KnownSince.IsZero() || !euro.BalanceAsOf.After(euro.KnownSince) {
					r.t.Errorf("device %c: euro was confirmed last on %v and first on %v", 'a'+i, euro.BalanceAsOf, euro.KnownSince)
				}
			}
		})
	}
}
