// SPDX-License-Identifier: MIT

package notifications_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
)

// Pay of March 6 did not come: one alert, a warning and nothing critical, that goes when the pay was there.
func TestPayThatDidNotComeIsAWarningUntilItIsThere(t *testing.T) {
	f, n := household(t)
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "job", Label: "Job", AccountID: "checking", Amount: usd(2_000_00), Cadence: domain.CadenceMonthly, NextDue: day(time.March, 6)})
	check(t, n)
	about := func() (found []notifications.Alert) {
		for _, group := range board(t, n, notifications.View{}).Groups {
			for _, entry := range group.Entries {
				if entry.Kind == notifications.PayAbsent {
					found = append(found, entry.Alerts...)
				}
			}
		}
		return found
	}
	got := about()
	if len(got) != 1 || got[0].Severity != notifications.Warning || !strings.HasPrefix(got[0].Title.String(), "Job has not come in") {
		t.Fatalf("got %+v", got)
	}
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "came", AccountID: "checking", Desc: "Job", Date: day(time.March, 7), Amount: usd(2_000_00)})
	check(t, n)
	if got := about(); len(got) != 0 {
		t.Errorf("the pay is there: %+v", got)
	}
}
