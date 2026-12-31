// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func legacyBill(id, name string, minor int64) domain.Account {
	out := asset(id, name, domain.TypeUtilities, -minor)
	out.Class = domain.ClassLiability
	out.LiabilitySign = domain.LiabilityNegativeOwed
	out.BalanceAsOf = noon(16)
	return out
}

func TestLegacyBillAttentionBanner(t *testing.T) {
	t.Run("singular", func(t *testing.T) {
		app, api := household(t, checking(), legacyBill("city-power", "City Power", 120_00))
		s := open(t, app, api, "/accounts")
		s.WaitFor("legacy bill banner", has(s,
			"City Power is a legacy bill account. Bills are tracked on Bills & recurring now.",
			"Move to Bills & recurring",
		))
	})

	t.Run("plural", func(t *testing.T) {
		app, api := household(t, checking(), legacyBill("city-power", "City Power", 120_00), legacyBill("metro-water", "Metro Water", 60_00))
		s := open(t, app, api, "/accounts")
		s.WaitFor("plural legacy bill banner", has(s,
			"2 legacy bill accounts are listed under You owe. Bills are tracked on Bills & recurring now.",
			"Move to Bills & recurring",
		))
	})

	t.Run("hidden for viewer", func(t *testing.T) {
		app, api := household(t, checking(), legacyBill("city-power", "City Power", 120_00))
		app.Identity.Become(domain.RoleViewer)
		s := open(t, app, api, "/accounts")
		s.WaitFor("accounts list", has(s, "Everyday Checking"))
		if has(s, "legacy bill account")() || has(s, "Move to Bills & recurring")() {
			t.Errorf("viewer sees legacy bill banner: %s", s.Text())
		}
	})
}

func TestLegacyBillDrawerShowsNoticeWithoutDuplicateAction(t *testing.T) {
	app, api := household(t, checking(), legacyBill("city-power", "City Power", 120_00))
	s := open(t, app, api, "/accounts?open=city-power")
	s.WaitFor("drawer legacy bill notice", func() bool {
		got := inTheDrawer(s)
		return strings.Contains(got, "City Power is a legacy bill account. Bills are tracked on Bills & recurring now.") &&
			strings.Contains(got, "Move to Bills & recurring")
	})
	offered := texts(s, `[role="dialog"] button, [role="dialog"] a`)
	count := len(slices.DeleteFunc(slices.Clone(offered), func(name string) bool {
		return name != "Move to Bills & recurring"
	}))
	if count != 1 {
		t.Errorf("expected 1 'Move to Bills & recurring' action in drawer, got %d: %q", count, offered)
	}
	if strings.Contains(inTheDrawer(s), "See how to pay it off") {
		t.Error("legacy bill account drawer should not link to Debt payoff")
	}
}

func TestMoveBillFormSubmitAndUndo(t *testing.T) {
	bill := legacyBill("city-power", "City Power", 0)
	bill.Institution = "City Electric Co"
	bill.MinPayment = usd(120_00)
	bill.DueDayOfMonth = 25
	app, api := household(t, checking(), card("rewards", "Rewards Card", 50_00), bill)
	kerneltest.Seed(t, app.Fixture, kernel.Categories, domain.Category{ID: "util", Name: "Utilities", Kind: domain.KindExpense})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "tx-1", AccountID: "city-power", CategoryID: "util", Amount: usd(-120_00), Date: day(10), Desc: "Electric bill"},
	)

	s := open(t, app, api, "/accounts?open=city-power")
	s.WaitFor("drawer alert", func() bool { return strings.Contains(inTheDrawer(s), "Move to Bills & recurring") })
	inDrawer(s, "Move to Bills & recurring")

	s.WaitFor("move bill form", func() bool {
		got := inTheDrawer(s)
		return strings.Contains(got, "Creates a recurring bill and archives City Power. Its 1 past transaction stays in Transactions and Reports.")
	})
	if got := s.Field("Bill name").Value(); got != "City Power" {
		t.Errorf("Bill name = %q, want %q", got, "City Power")
	}
	if got := s.Field("Typical amount").Value(); got != "120" && got != "120.00" {
		t.Errorf("Typical amount = %q, want 120 or 120.00", got)
	}
	if got := s.Field("Paid from").Value(); got != "checking" {
		t.Errorf("Paid from = %q, want %q", got, "checking")
	}
	if got := s.Field("Category").Value(); got != "util" {
		t.Errorf("Category = %q, want %q", got, "util")
	}
	if got := s.Field("Company").Value(); got != "City Electric Co" {
		t.Errorf("Company = %q, want %q", got, "City Electric Co")
	}

	s.PressInDrawer("Move to Bills & recurring")
	s.WaitFor("moved toast", has(s, "Moved City Power to Bills & recurring"))
	s.WaitFor("drawer closed", closed(s))

	if !stored(t, app, "city-power").Archived {
		t.Fatal("expected City Power to be archived")
	}
	allRecurring := kerneltest.All(t, app.Fixture, kernel.Recurring)
	if len(allRecurring) != 1 {
		t.Fatalf("expected 1 recurring item, got %d", len(allRecurring))
	}
	gotRec := allRecurring[0]
	if !gotRec.Service || gotRec.Label != "City Power" || gotRec.Amount != usd(-120_00) || gotRec.AccountID != "checking" || gotRec.CategoryID != "util" {
		t.Fatalf("unexpected recurring item: %+v", gotRec)
	}

	s.Press("button", "Undo")
	s.WaitFor("undo restores account", func() bool {
		return !stored(t, app, "city-power").Archived && len(kerneltest.All(t, app.Fixture, kernel.Recurring)) == 0
	})
}

func TestMoveBillFormZeroHistoryAndViewer(t *testing.T) {
	app, api := household(t, checking(), legacyBill("metro-water", "Metro Water", 60_00))
	s := open(t, app, api, "/accounts?move-bill=metro-water")
	s.WaitFor("zero history intro", func() bool {
		return strings.Contains(inTheDrawer(s), "Creates a recurring bill and archives Metro Water so it leaves You owe.")
	})
	if got := s.Field("Bill name").Value(); got != "Metro Water" {
		t.Errorf("Bill name = %q, want %q", got, "Metro Water")
	}

	app.Identity.Become(domain.RoleViewer)
	s = open(t, app, api, "/accounts?move-bill=metro-water")
	s.WaitFor("viewer notice", has(s, "You can look at this page, but not change it."))
	if len(s.QueryAll(`[role="dialog"] button[type="submit"]`)) > 0 {
		t.Error("viewer sees submit button on ?move-bill=metro-water")
	}
}

func TestMoveBillDirectLinkRefusals(t *testing.T) {
	t.Run("non-utility account", func(t *testing.T) {
		app, api := household(t, checking(), legacyBill("city-power", "City Power", 120_00))
		s := open(t, app, api, "/accounts?move-bill=checking")
		s.WaitFor("refusal dialog", func() bool {
			return strings.Contains(inTheDrawer(s), "Only legacy bill accounts can be moved to Bills & recurring.")
		})
		got := inTheDrawer(s)
		if strings.Contains(got, "Try again") {
			t.Errorf("non-utility refusal offered retryable error: %s", got)
		}
		if len(s.QueryAll(`[role="dialog"] button[type="submit"]`)) > 0 {
			t.Error("non-utility refusal shows submit button")
		}
		offered := texts(s, `[role="dialog"] button, [role="dialog"] a`)
		if !slices.Contains(offered, "Close") || !slices.Contains(offered, "Open account") {
			t.Fatalf("expected Close and Open account actions, got %q", offered)
		}
		inDrawer(s, "Open account")
		s.WaitFor("checking drawer opened", func() bool {
			got := inTheDrawer(s)
			return strings.Contains(got, "Everyday Checking") && strings.Contains(got, "Edit")
		})
	})

	t.Run("archived utility account", func(t *testing.T) {
		old := legacyBill("old-power", "Old Power", 45_00)
		old.Archived = true
		app, api := household(t, checking(), old)
		s := open(t, app, api, "/accounts?move-bill=old-power")
		s.WaitFor("archived refusal dialog", func() bool {
			return strings.Contains(inTheDrawer(s), "Old Power is archived. Restore it first.")
		})
		got := inTheDrawer(s)
		if strings.Contains(got, "Try again") {
			t.Errorf("archived refusal offered retryable error: %s", got)
		}
		offered := texts(s, `[role="dialog"] button, [role="dialog"] a`)
		if !slices.Contains(offered, "Close") || !slices.Contains(offered, "Open account") {
			t.Fatalf("expected Close and Open account actions, got %q", offered)
		}
		inDrawer(s, "Open account")
		s.WaitFor("archived account drawer opened", func() bool {
			got := inTheDrawer(s)
			return strings.Contains(got, "Old Power") && strings.Contains(got, "Restore")
		})
	})
}

func TestMoveBillCadenceOptions(t *testing.T) {
	app, api := household(t, checking(), legacyBill("metro-water", "Metro Water", 60_00))
	s := open(t, app, api, "/accounts?move-bill=metro-water")
	s.WaitFor("cadence picker", func() bool {
		return len(s.QueryAll(`[role="dialog"] select option`)) > 0
	})
	var values, labels []string
	for _, opt := range s.QueryAll(`[role="dialog"] select option`) {
		val, _ := opt.Attr("value")
		if val == "" || val == "checking" {
			continue
		}
		values = append(values, val)
		labels = append(labels, opt.Text())
	}
	wantValues := make([]string, 0, len(accounts.BillCadences()))
	for _, c := range accounts.BillCadences() {
		wantValues = append(wantValues, string(c))
	}
	if len(values) != 9 || !slices.Equal(values, wantValues) {
		t.Fatalf("cadence values = %q, want %q", values, wantValues)
	}
	if !slices.Contains(labels, "Every 4 weeks") || !slices.Contains(labels, "Twice a year") {
		t.Fatalf("missing new cadence labels in %q", labels)
	}
}

func TestMoveBillDueDayForwarding(t *testing.T) {
	feb10 := time.Date(2026, time.February, 10, 12, 0, 0, 0, time.UTC)
	feb28 := time.Date(2026, time.February, 28, 0, 0, 0, 0, time.UTC)
	mar05 := time.Date(2026, time.March, 5, 0, 0, 0, 0, time.UTC)

	setup := func(t *testing.T) (*webuitest.App, accounts.API) {
		t.Helper()
		bill := legacyBill("city-power", "City Power", 0)
		bill.MinPayment = usd(95_00)
		bill.DueDayOfMonth = 31
		app, api := household(t, checking(), bill)
		app.Clock.Set(feb10)
		return app, api
	}

	t.Run("unchanged clamped date preserves DueDay", func(t *testing.T) {
		app, api := setup(t)
		s := open(t, app, api, "/accounts?move-bill=city-power")
		s.WaitFor("clamped next due", func() bool {
			return s.Field("Next due").Value() == "2026-02-28"
		})
		s.PressInDrawer("Move to Bills & recurring")
		s.WaitFor("moved toast", has(s, "Moved City Power to Bills & recurring"))
		all := kerneltest.All(t, app.Fixture, kernel.Recurring)
		if len(all) != 1 {
			t.Fatalf("expected 1 recurring item, got %d", len(all))
		}
		if !all[0].NextDue.Equal(feb28) || all[0].DueDay != 31 {
			t.Fatalf("got NextDue=%s DueDay=%d, want 2026-02-28 DueDay=31", all[0].NextDue.Format(time.DateOnly), all[0].DueDay)
		}
	})

	t.Run("edited date clears DueDay", func(t *testing.T) {
		app, api := setup(t)
		s := open(t, app, api, "/accounts?move-bill=city-power")
		s.WaitFor("clamped next due", func() bool {
			return s.Field("Next due").Value() == "2026-02-28"
		})
		s.Field("Next due").Change("2026-03-05")
		s.PressInDrawer("Move to Bills & recurring")
		s.WaitFor("moved toast", has(s, "Moved City Power to Bills & recurring"))
		all := kerneltest.All(t, app.Fixture, kernel.Recurring)
		if len(all) != 1 {
			t.Fatalf("expected 1 recurring item, got %d", len(all))
		}
		if !all[0].NextDue.Equal(mar05) || all[0].DueDay != 0 {
			t.Fatalf("got NextDue=%s DueDay=%d, want 2026-03-05 DueDay=0", all[0].NextDue.Format(time.DateOnly), all[0].DueDay)
		}
	})
}
