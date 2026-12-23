// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
)

// plansThatSay answers every question about a price with the same words.
type plansThatSay struct {
	planning.API
	says  planning.Purchase
	err   error
	asked planning.PurchaseTry
}

func (p *plansThatSay) Purchase(_ context.Context, try planning.PurchaseTry) (planning.Purchase, error) {
	p.asked = try
	return p.says, p.err
}

// The assistant passes on every answer of Planning, and none that it does not know.
func TestEveryAnswerOfPlanningIsPassedOn(t *testing.T) {
	july := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	left := money.New(1200, "USD")
	for _, c := range []struct {
		state planning.PurchaseState
		month time.Time // asked for
		heard time.Time // the month Planning answers for
		want  assistant.AffordState
	}{
		{planning.PurchaseNoAccount, time.Time{}, time.Time{}, assistant.AffordNoCash},
		{planning.PurchaseNoAccount, july, time.Time{}, assistant.AffordNoCash},
		{planning.PurchaseFits, july, time.Time{}, assistant.AffordTooFar},
		{planning.PurchaseFits, july, july, assistant.AffordFits},
		{planning.PurchaseFits, time.Time{}, time.Time{}, assistant.AffordFits},
		{planning.PurchaseLater, time.Time{}, time.Time{}, assistant.AffordLater},
		{planning.PurchaseNever, time.Time{}, time.Time{}, assistant.AffordNot},
		{planning.PurchaseNotNow, time.Time{}, time.Time{}, assistant.AffordNot},
		{planning.PurchaseNoPace, july, july, assistant.AffordUnclear},
	} {
		plans := &plansThatSay{says: planning.Purchase{State: c.state, Month: c.heard, Left: left, By: july, Missing: []string{"XAU"}}}
		got, err := afford(plans)(t.Context(), money.New(1250, "USD"), c.month)
		if err != nil || got.State != c.want || got.Left != left || !got.By.Equal(july) || len(got.Missing) != 1 {
			t.Errorf("%q in %v: %+v, %v", c.state, c.month, got, err)
		}
		if plans.asked.Price != "12.50" || !plans.asked.Month.Equal(c.month) {
			t.Errorf("asked %+v", plans.asked)
		}
	}
	if _, err := afford(&plansThatSay{says: planning.Purchase{State: "perhaps"}})(t.Context(), left, time.Time{}); !errors.Is(err, kernel.ErrInternal) {
		t.Errorf("an unknown answer: %v", err)
	}
	broken := errors.New("broken")
	if _, err := afford(&plansThatSay{err: broken})(t.Context(), left, time.Time{}); !errors.Is(err, broken) {
		t.Errorf("no answer: %v", err)
	}
}

// What no longer fits the records is refused by the area that owns them, and changes nothing.
func TestAChangeThatNoLongerFitsIsRefused(t *testing.T) {
	app, h := assistedHost(t, false, &aiService{state: assistant.Ready})
	today := h.Kernel.Today()
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Accounts, domain.Account{ID: "chk", Name: "Everyday", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: money.New(100000, "USD"), BalanceAsOf: today}); err != nil {
			return err
		}
		return addAll(tx, kernel.Transactions, []domain.Transaction{
			{ID: "one", AccountID: "chk", Date: today, Payee: "Baker", Desc: "Baker", Amount: money.New(-700, "USD")},
			{ID: "copy", AccountID: "chk", Date: today, Payee: "Baker", Desc: "Baker", Amount: money.New(-700, "USD")},
			{ID: "two", AccountID: "chk", Date: today.AddDate(0, 0, -40), Payee: "Landlord", Desc: "Landlord", Amount: money.New(-90000, "USD")},
		})
	}}); err != nil {
		t.Fatal(err)
	}
	before := recordsOf(t, app)
	for name, c := range map[string]struct {
		change assistant.Planned
		want   error
	}{
		"a payment that is gone":           {assistant.Planned{Kind: assistant.ChangeCategory, TransactionIDs: []string{"gone"}}, kernel.ErrNotFound},
		"an account that is gone":          {assistant.Planned{Kind: assistant.ChangeBalance, ID: "b", AccountID: "gone", Amount: money.New(1, "USD")}, kernel.ErrNotFound},
		"payments that are not the same":   {assistant.Planned{Kind: assistant.ChangeMerge, TransactionIDs: []string{"two", "one"}}, kernel.ErrNotFound},
		"copies and another payment":       {assistant.Planned{Kind: assistant.ChangeMerge, TransactionIDs: []string{"one", "copy", "two"}}, kernel.ErrConflict},
		"copies of a payment that is gone": {assistant.Planned{Kind: assistant.ChangeMerge, TransactionIDs: []string{"gone", "one"}}, kernel.ErrNotFound},
		"a change nobody makes":            {assistant.Planned{Kind: "sell the house"}, kernel.ErrInternal},
	} {
		if err := change(h.Kernel)(t.Context(), c.change); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if after := recordsOf(t, app); len(after.Transactions) != len(before.Transactions) || len(after.Accounts) != len(before.Accounts) {
		t.Errorf("something changed: %+v", after)
	}
}

// What a helper finds is told in the notifications by its number alone.
func TestWhatAHelperFindsIsTold(t *testing.T) {
	_, h := assistedHost(t, false, &aiService{state: assistant.Ready})
	for id, count := range map[string]int{"first": 1, "second": 3} {
		if err := assistantOutside(h.Kernel, nil).Tell(t.Context(), id, count, assistant.Fact{}); err != nil {
			t.Fatal(err)
		}
	}
	page, err := h.Notifications.Page(t.Context(), notifications.Lens{Tab: notifications.Watching})
	if err != nil {
		t.Fatal(err)
	}
	told := map[string]bool{}
	for _, entry := range page.Entries {
		for _, alert := range entry.Alerts {
			told[alert.Title.String()] = true
		}
	}
	if !told["Something new looks unusual"] || !told["3 new things look unusual"] {
		t.Errorf("%v", told)
	}
}
