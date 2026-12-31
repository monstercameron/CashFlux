// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func legacyFixture(t *testing.T) (*kerneltest.Fixture, accounts.API) {
	t.Helper()
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC))
	power := debt("city-power", "City Power", domain.TypeUtilities, domain.LiabilityPositiveOwed)
	power.Institution = "Metro Electric"
	water := debt("metro-water", "Metro Water", domain.TypeUtilities, domain.LiabilityPositiveOwed)
	water.DueDayOfMonth = 25
	water.MinPayment = usd(65_00)
	checking := in("USD", asset("checking", "Checking", domain.TypeChecking), 1_500_00)
	card := in("USD", debt("rewards-card", "Rewards Card", domain.TypeCreditCard, domain.LiabilityPositiveOwed), 200_00)
	euro := in("EUR", asset("euro-chk", "Euro Checking", domain.TypeChecking), 500_00)
	archivedChk := in("USD", asset("old-chk", "Old Checking", domain.TypeChecking), 100_00)
	archivedChk.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts, power, water, checking, card, euro, archivedChk)
	setRates(t, f, map[string]float64{"EUR": 1.1})
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense},
		domain.Category{ID: "auto", Name: "Auto", Kind: domain.KindExpense},
		domain.Category{ID: "util-home", Name: "Utilities", Kind: domain.KindExpense, ParentID: "home"},
		domain.Category{ID: "util-auto", Name: "Utilities", Kind: domain.KindExpense, ParentID: "auto"},
		domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
	)
	return f, accounts.New(f.Kernel)
}

func TestLegacyBillConcernRankingAndVisibility(t *testing.T) {
	f, api := legacyFixture(t)
	p := page(t, api, accounts.View{})
	if want := []accounts.Concern{{Kind: accounts.LegacyBill, AccountID: "city-power", Account: "City Power", Count: 2}}; !reflect.DeepEqual(p.Concerns, want) {
		t.Fatalf("page concerns: got %+v, want %+v", p.Concerns, want)
	}
	d := details(t, api, "metro-water", 1)
	if want := []accounts.Concern{{Kind: accounts.LegacyBill, AccountID: "metro-water", Account: "Metro Water", Count: 1}}; !reflect.DeepEqual(d.Concerns, want) {
		t.Fatalf("details concerns: got %+v, want %+v", d.Concerns, want)
	}

	// Spare ranks above LegacyBill.
	kerneltest.Seed(t, f, kernel.Accounts, in("USD", asset("savings", "Savings", domain.TypeSavings), 200_00))
	kerneltest.Seed(t, f, kernel.SweepRules, domain.SweepRule{
		ID: "sr-1", SourceAccountID: "checking", DestAccountID: "savings", KeepMinor: 500_00, Enabled: true,
	})
	p = page(t, api, accounts.View{})
	if len(p.Concerns) != 2 || p.Concerns[0].Kind != accounts.Spare || p.Concerns[1].Kind != accounts.LegacyBill {
		t.Fatalf("expected Spare before LegacyBill, got %+v", p.Concerns)
	}

	// Overdrawn also ranks above LegacyBill.
	kerneltest.Seed(t, f, kernel.Accounts, in("USD", asset("red", "Red", domain.TypeCash), -20_00))
	p = page(t, api, accounts.View{})
	if len(p.Concerns) != 2 || p.Concerns[0].Kind != accounts.Overdrawn || p.Concerns[1].Kind != accounts.LegacyBill {
		t.Fatalf("expected Overdrawn before LegacyBill, got %+v", p.Concerns)
	}

	// Viewers are not asked to migrate legacy bill accounts.
	f.Identity.Become(domain.RoleViewer)
	p = page(t, api, accounts.View{})
	if slices.ContainsFunc(p.Concerns, func(c accounts.Concern) bool { return c.Kind == accounts.LegacyBill }) {
		t.Fatalf("viewer saw LegacyBill on page: %+v", p.Concerns)
	}
	d = details(t, api, "city-power", 1)
	if slices.ContainsFunc(d.Concerns, func(c accounts.Concern) bool { return c.Kind == accounts.LegacyBill }) {
		t.Fatalf("viewer saw LegacyBill on details: %+v", d.Concerns)
	}

	// Archiving removes the concern.
	f.Identity.Become(domain.RoleOwner)
	if _, err := api.SetArchived(t.Context(), "city-power", true); err != nil {
		t.Fatal(err)
	}
	p = page(t, api, accounts.View{})
	var gotLegacy []accounts.Concern
	for _, c := range p.Concerns {
		if c.Kind == accounts.LegacyBill {
			gotLegacy = append(gotLegacy, c)
		}
	}
	if want := []accounts.Concern{{Kind: accounts.LegacyBill, AccountID: "metro-water", Account: "Metro Water", Count: 1}}; !reflect.DeepEqual(gotLegacy, want) {
		t.Fatalf("after archive concerns: got %+v, want %+v", gotLegacy, want)
	}
}

func TestBillMoveFormInferenceAndChoices(t *testing.T) {
	f, api := legacyFixture(t)
	ctx := t.Context()
	// Legacy transactions: checkpoint (ignored for history count), excluded (ignored for inference), real bill payment.
	f.Broken("imported transfer leg carries a category and no counterpart", integrity.CheckTransferExtras, integrity.CheckTransferOrphan)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{
			ID: "cp-1", AccountID: "city-power", Date: time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC),
			Amount: usd(-50_00), BalanceCheckpointAt: time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC),
		},
		domain.Transaction{
			ID: "leg-old", AccountID: "city-power", Date: time.Date(2026, time.October, 10, 0, 0, 0, 0, time.UTC),
			CategoryID: "util-home", Amount: usd(-110_00), Desc: "Electric bill",
		},
		domain.Transaction{
			ID: "leg-excl", AccountID: "city-power", Date: time.Date(2026, time.December, 12, 0, 0, 0, 0, time.UTC),
			CategoryID: "util-auto", Amount: usd(-999_00), ExcludeFromReports: true,
		},
		// Newer payment in same category from a real funding account.
		domain.Transaction{
			ID: "card-pay", AccountID: "rewards-card", Date: time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC),
			CategoryID: "util-home", Amount: usd(-120_00), Desc: "City Power autopay",
		},
		// Transfer in same category must be ignored.
		domain.Transaction{
			ID: "chk-xfer", AccountID: "checking", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC),
			CategoryID: "util-home", Amount: usd(-500_00), TransferAccountID: "rewards-card",
		},
	)

	form, err := api.BillMoveForm(ctx, "city-power")
	if err != nil {
		t.Fatal(err)
	}
	if !form.CanMove || form.AccountName != "City Power" || form.Currency != "USD" || form.HistoryCount != 2 {
		t.Fatalf("unexpected form metadata: %+v", form)
	}
	wantNextDue := time.Date(2027, time.January, 15, 0, 0, 0, 0, time.UTC) // today is 2026-12-18, so 2026-12-15 advances one month
	if form.Draft.Label != "City Power" || form.Draft.Provider != "Metro Electric" ||
		form.Draft.Amount != usd(120_00) || form.Draft.Cadence != domain.CadenceMonthly ||
		!form.Draft.NextDue.Equal(wantNextDue) || form.Draft.PaidFromID != "rewards-card" ||
		form.Draft.CategoryID != "util-home" || form.Draft.RecurringID != "" || form.Draft.Stamp == "" {
		t.Fatalf("unexpected draft: %+v", form.Draft)
	}
	wantAccounts := []accounts.BillAccountChoice{
		{ID: "checking", Name: "Checking", Currency: "USD"},
		{ID: "rewards-card", Name: "Rewards Card", Currency: "USD"},
	}
	if !reflect.DeepEqual(form.Accounts, wantAccounts) {
		t.Fatalf("accounts: got %+v, want %+v", form.Accounts, wantAccounts)
	}
	// Duplicate "Utilities" expense categories are disambiguated with "Parent / Child"; income is excluded.
	wantCats := []accounts.BillCategoryChoice{
		{ID: "auto", Name: "Auto"},
		{ID: "util-auto", Name: "Auto / Utilities"},
		{ID: "home", Name: "Home"},
		{ID: "util-home", Name: "Home / Utilities"},
	}
	if !reflect.DeepEqual(form.Categories, wantCats) {
		t.Fatalf("categories: got %+v, want %+v", form.Categories, wantCats)
	}

	// Account with no transactions falls back to MinPayment and DueDayOfMonth.
	waterForm, err := api.BillMoveForm(ctx, "metro-water")
	if err != nil {
		t.Fatal(err)
	}
	if waterForm.HistoryCount != 0 || waterForm.Draft.Amount != usd(65_00) ||
		!waterForm.Draft.NextDue.Equal(time.Date(2026, time.December, 25, 0, 0, 0, 0, time.UTC)) ||
		waterForm.Draft.PaidFromID != "checking" {
		t.Fatalf("unexpected water defaults: %+v", waterForm)
	}

	// Viewer gets CanMove=false.
	f.Identity.Become(domain.RoleViewer)
	viewerForm, err := api.BillMoveForm(ctx, "city-power")
	if err != nil || viewerForm.CanMove {
		t.Fatalf("viewer form: canMove=%v err=%v", viewerForm.CanMove, err)
	}
	f.Identity.Become(domain.RoleOwner)

	// Non-utilities and archived accounts are refused.
	_, err = api.BillMoveForm(ctx, "checking")
	wantProblems(t, err, accounts.ProblemNotBill)
	if _, err := api.SetArchived(ctx, "metro-water", true); err != nil {
		t.Fatal(err)
	}
	_, err = api.BillMoveForm(ctx, "metro-water")
	wantProblems(t, err, accounts.ProblemArchived)
}

func TestMoveToBillsAtomicAndUndo(t *testing.T) {
	f, api := legacyFixture(t)
	ctx := t.Context()
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "leg-1", AccountID: "city-power", Date: time.Date(2026, time.November, 10, 0, 0, 0, 0, time.UTC),
		CategoryID: "util-home", Amount: usd(-120_00), Desc: "City Power Nov",
	})

	form, err := api.BillMoveForm(ctx, "city-power")
	if err != nil {
		t.Fatal(err)
	}
	move := form.Draft
	move.RecurringID = "bill-city-power"
	move.Label = "  City Power  "
	move.Provider = "  Metro Electric\nInc  "
	move.Amount = usd(120_00)
	move.PaidFromID = "checking"
	move.CategoryID = "util-home"
	move.NextDue = time.Date(2027, time.January, 10, 15, 30, 0, 0, time.UTC)

	before := f.Store.Dump()
	moved, err := api.MoveToBills(ctx, move)
	if err != nil {
		t.Fatal(err)
	}
	if !moved.Receipt.Changed() || moved.RecurringID != "bill-city-power" {
		t.Fatalf("unexpected moved result: %+v", moved)
	}

	gotRec, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (domain.Recurring, error) {
		return kernel.Require(r, kernel.Recurring, "bill-city-power")
	})
	if err != nil {
		t.Fatal(err)
	}
	wantRec := domain.Recurring{
		ID:         "bill-city-power",
		Label:      "City Power",
		Provider:   "Metro Electric Inc",
		Service:    true,
		PaysNoDebt: true,
		Amount:     usd(-120_00),
		Cadence:    domain.CadenceMonthly,
		NextDue:    time.Date(2027, time.January, 10, 0, 0, 0, 0, time.UTC),
		AccountID:  "checking",
		CategoryID: "util-home",
		CreatedAt:  f.Today(),
	}
	if !reflect.DeepEqual(gotRec, wantRec) {
		t.Fatalf("recurring mismatch:\ngot:  %+v\nwant: %+v", gotRec, wantRec)
	}

	gotAcct := record(t, f, kernel.Accounts, "city-power")
	if !gotAcct.Archived {
		t.Fatal("legacy account was not archived")
	}
	gotTxn, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (domain.Transaction, error) {
		return kernel.Require(r, kernel.Transactions, "leg-1")
	})
	if err != nil || gotTxn.AccountID != "city-power" || gotTxn.Amount != usd(-120_00) {
		t.Fatalf("legacy transaction changed: %+v, %v", gotTxn, err)
	}

	// Undo restores both the unarchived account and removes the created recurring bill.
	if _, err := f.Undo(ctx, moved.Receipt); err != nil {
		t.Fatal(err)
	}
	if afterUndo := f.Store.Dump(); !reflect.DeepEqual(before, afterUndo) {
		t.Fatal("undo did not restore exact store state")
	}
}

func TestMoveToBillsValidationAndConflicts(t *testing.T) {
	f, api := legacyFixture(t)
	ctx := t.Context()
	form, err := api.BillMoveForm(ctx, "city-power")
	if err != nil {
		t.Fatal(err)
	}
	valid := form.Draft
	valid.RecurringID = "bill-1"
	valid.Amount = usd(120_00)
	valid.PaidFromID = "checking"
	valid.CategoryID = "util-home"

	// Viewer forbidden.
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.MoveToBills(ctx, valid); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatalf("viewer MoveToBills: got %v, want ErrForbidden", err)
	}
	f.Identity.Become(domain.RoleOwner)

	// Stale stamp rejected.
	stale := valid
	stale.Stamp = "stale-stamp"
	if _, err := api.MoveToBills(ctx, stale); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("stale stamp: got %v, want ErrConflict", err)
	}

	cases := []struct {
		name string
		edit func(*accounts.BillMove)
		code string
	}{
		{"non-bill account", func(m *accounts.BillMove) { m.AccountID = "checking" }, accounts.ProblemNotBill},
		{"blank id", func(m *accounts.BillMove) { m.RecurringID = "  " }, accounts.ProblemMissing},
		{"blank name", func(m *accounts.BillMove) { m.Label = "   " }, accounts.ProblemBillName},
		{"zero amount", func(m *accounts.BillMove) { m.Amount = usd(0) }, accounts.ProblemBillAmount},
		{"negative amount", func(m *accounts.BillMove) { m.Amount = usd(-10_00) }, accounts.ProblemBillAmount},
		{"wrong currency amount", func(m *accounts.BillMove) { m.Amount = money.New(10_00, "EUR") }, accounts.ProblemBillAmount},
		{"bad cadence", func(m *accounts.BillMove) { m.Cadence = "hourly" }, accounts.ProblemBillCadence},
		{"zero next due", func(m *accounts.BillMove) { m.NextDue = time.Time{} }, accounts.ProblemBillDue},
		{"archived funding account", func(m *accounts.BillMove) { m.PaidFromID = "old-chk" }, accounts.ProblemBillAccount},
		{"utilities funding account", func(m *accounts.BillMove) { m.PaidFromID = "metro-water" }, accounts.ProblemBillAccount},
		{"wrong currency funding account", func(m *accounts.BillMove) { m.PaidFromID = "euro-chk" }, accounts.ProblemBillAccount},
		{"income category", func(m *accounts.BillMove) { m.CategoryID = "salary" }, accounts.ProblemBillCategory},
		{"missing category", func(m *accounts.BillMove) { m.CategoryID = "no-such-cat" }, accounts.ProblemBillCategory},
	}
	before := f.Store.Dump()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := valid
			tc.edit(&m)
			_, err := api.MoveToBills(ctx, m)
			wantProblems(t, err, tc.code)
		})
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatal("failed MoveToBills calls mutated the store")
	}
}
