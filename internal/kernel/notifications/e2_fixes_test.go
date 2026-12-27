// SPDX-License-Identifier: MIT

package notifications_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestHistoryReflectsLiveEscalatedSeverity(t *testing.T) {
	f, n := household(t)
	f.Store.Write(t, "appkv", "cashflux:notify:feed", `[{"id":"bill_due@rec-gym@2026-07-03","title":"Pay Gym membership","at":200,"severity":"critical"}]`)
	f.Store.Write(t, "appkv", "cashflux:notifhistory", `{"items":[{"id":"bill_due@rec-gym@2026-07-03","severity":"warning","message":"Pay Gym membership","at":100}]}`)

	got, err := n.History(t.Context(), notifications.Search{Severity: notifications.Critical})
	if err != nil || len(got.Alerts) != 1 || got.Alerts[0].Severity != notifications.Critical {
		t.Fatalf("history critical filter got %+v, %v", got, err)
	}
	gotWarn, err := n.History(t.Context(), notifications.Search{Severity: notifications.Warning})
	if err != nil || len(gotWarn.Alerts) != 0 {
		t.Fatalf("history warning filter should be empty after live escalation, got %+v, %v", gotWarn, err)
	}
}

func TestWaitingDebtPaymentInGraceWindowDoesNotRaiseOverdueAlert(t *testing.T) {
	f, n := household(t)
	due := f.Today().AddDate(0, 0, -2)
	prev := due.AddDate(0, -1, 0)
	// A card due 2 days ago (inside the 5-day grace window) is Waiting, not missed, so Notifications
	// must not alert it as overdue.
	card := domain.Account{
		ID: "grace-visa", Name: "Grace Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		Currency: "USD", OpeningBalance: money.New(-500_00, "USD"),
		DueDayOfMonth: due.Day(), MinPayment: money.New(50_00, "USD"),
	}
	kerneltest.Seed(t, f, kernel.Accounts, card)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "prev-in", AccountID: "grace-visa", TransferAccountID: "checking", TransferGroupID: "p", Date: prev, Amount: money.New(50_00, "USD")},
		domain.Transaction{ID: "prev-out", AccountID: "checking", TransferAccountID: "grace-visa", TransferGroupID: "p", Date: prev, Amount: money.New(-50_00, "USD")},
	)
	got, err := n.Check(t.Context())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	for _, a := range got.New {
		if a.Kind == notifications.BillDue && a.About.ID == "grace-visa" && a.DaysLeft < 0 {
			t.Errorf("waiting debt payment raised overdue BillDue alert: %+v", a)
		}
	}
}
