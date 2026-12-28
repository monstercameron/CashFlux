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
