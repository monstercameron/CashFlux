// SPDX-License-Identifier: MIT

package accounts_test

import (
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
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

func TestMoveToBillsSetsPaysNoDebt(t *testing.T) {
	f, api := legacyFixture(t)
	ctx := t.Context()

	// Seed a credit card whose name, due day, and minimum payment match the migrated bill.
	matchingCard := in("USD", debt("city-power-card", "City Power Card", domain.TypeCreditCard, domain.LiabilityPositiveOwed), 120_00)
	matchingCard.DueDayOfMonth = 10
	matchingCard.MinPayment = usd(120_00)
	kerneltest.Seed(t, f, kernel.Accounts, matchingCard)

	form, err := api.BillMoveForm(ctx, "city-power")
	if err != nil {
		t.Fatal(err)
	}
	move := form.Draft
	move.RecurringID = "bill-city-power"
	move.Label = "City Power"
	move.Amount = usd(120_00)
	move.Cadence = domain.CadenceMonthly
	move.NextDue = time.Date(2027, time.January, 10, 0, 0, 0, 0, time.UTC)
	move.PaidFromID = "checking"
	move.CategoryID = "util-home"

	if _, err := api.MoveToBills(ctx, move); err != nil {
		t.Fatal(err)
	}
	gotRec := record(t, f, kernel.Recurring, "bill-city-power")
	if !gotRec.PaysNoDebt {
		t.Fatal("migrated recurring bill must set PaysNoDebt=true")
	}
	allAccounts, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) ([]domain.Account, error) {
		return kernel.List(r, kernel.Accounts)
	})
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := txnclassify.DebtPaidBy(gotRec, allAccounts); ok {
		t.Fatalf("migrated utility bill was absorbed by debt %q", d.ID)
	}
}

func TestMoveToBillsClearsLegacyCancellationAndPausesSibling(t *testing.T) {
	f, api := legacyFixture(t)
	ctx := t.Context()
	cancelledOn := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)

	kerneltest.Seed(t, f, kernel.Cancellations,
		domain.SubscriptionCancellation{ID: "can-legacy", SubName: "  city power  ", CancelledOn: cancelledOn},
		domain.SubscriptionCancellation{ID: "can-scoped", ItemID: "other-bill", SubName: "City Power", CancelledOn: cancelledOn},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "sib-live", Label: "City Power", Amount: usd(-90_00), Cadence: domain.CadenceMonthly, NextDue: cancelledOn},
		domain.Recurring{ID: "sib-removed", Label: "City Power", Amount: usd(-80_00), Cadence: domain.CadenceMonthly, NextDue: cancelledOn, RemovedOn: cancelledOn},
	)

	form, err := api.BillMoveForm(ctx, "city-power")
	if err != nil {
		t.Fatal(err)
	}
	move := form.Draft
	move.RecurringID = "bill-city-power"
	move.Label = "City Power"
	move.Amount = usd(120_00)
	move.PaidFromID = "checking"
	move.CategoryID = "util-home"
	move.NextDue = time.Date(2027, time.January, 10, 0, 0, 0, 0, time.UTC)

	before := f.Store.Dump()
	moved, err := api.MoveToBills(ctx, move)
	if err != nil {
		t.Fatal(err)
	}

	cancellations, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) ([]domain.SubscriptionCancellation, error) {
		return kernel.List(r, kernel.Cancellations)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(cancellations) != 1 || cancellations[0].ID != "can-scoped" {
		t.Fatalf("cancellations after move: got %+v, want only can-scoped", cancellations)
	}
	if got := record(t, f, kernel.Recurring, "sib-live"); !got.Paused {
		t.Fatal("live same-name sibling should be paused when legacy cancellation is cleared")
	}
	if got := record(t, f, kernel.Recurring, "sib-removed"); got.Paused {
		t.Fatal("removed same-name sibling should stay untouched")
	}
	if got := record(t, f, kernel.Recurring, "bill-city-power"); got.Paused {
		t.Fatal("migrated recurring bill should be active")
	}

	if _, err := f.Undo(ctx, moved.Receipt); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatal("undo did not restore legacy cancellation, sibling pause state, and unarchived account")
	}
}

func TestMoveToBillsWithoutLegacyCancellationKeepsSiblingActive(t *testing.T) {
	f, api := legacyFixture(t)
	ctx := t.Context()
	due := time.Date(2027, time.January, 10, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "sib-live", Label: "City Power", Amount: usd(-90_00), Cadence: domain.CadenceMonthly, NextDue: due},
	)
	form, err := api.BillMoveForm(ctx, "city-power")
	if err != nil {
		t.Fatal(err)
	}
	move := form.Draft
	move.RecurringID = "bill-city-power"
	move.Label = "City Power"
	move.Amount = usd(120_00)
	move.PaidFromID = "checking"
	move.CategoryID = "util-home"
	move.NextDue = due

	if _, err := api.MoveToBills(ctx, move); err != nil {
		t.Fatal(err)
	}
	if got := record(t, f, kernel.Recurring, "sib-live"); got.Paused {
		t.Fatal("sibling should not be paused when no legacy cancellation existed")
	}
}

func TestBillMoveFormStrictFilteringAndEvidence(t *testing.T) {
	t.Run("ignores foreign currency, negative transfer, money back, and linked refund", func(t *testing.T) {
		f, api := legacyFixture(t)
		f.Broken("synthetic foreign currency, transfer leg, and linked refund fixtures",
			integrity.CheckCurrencyMismatch, integrity.CheckTransferExtras, integrity.CheckTransferOrphan)
		now := f.Clock.Now()
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{
				ID: "leg-valid", AccountID: "city-power", Date: time.Date(2026, time.October, 10, 0, 0, 0, 0, time.UTC),
				CategoryID: "util-home", Amount: usd(-110_00), Payee: "City Power",
			},
			domain.Transaction{
				ID: "leg-eur", AccountID: "city-power", Date: time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC),
				CategoryID: "util-auto", Amount: money.New(-555_00, "EUR"), Payee: "City Power",
			},
			domain.Transaction{
				ID: "leg-xfer", AccountID: "city-power", Date: time.Date(2026, time.December, 11, 0, 0, 0, 0, time.UTC),
				CategoryID: "util-auto", Amount: usd(-666_00), TransferAccountID: "checking",
			},
			domain.Transaction{
				ID: "leg-mb", AccountID: "city-power", Date: time.Date(2026, time.December, 12, 0, 0, 0, 0, time.UTC),
				CategoryID: "util-auto", Amount: usd(25_00), MoneyBack: true,
			},
			domain.Transaction{
				ID: "leg-refund", AccountID: "city-power", Date: time.Date(2026, time.December, 13, 0, 0, 0, 0, time.UTC),
				CategoryID: "util-auto", Amount: usd(-777_00), Payee: "City Power",
			},
		)
		kerneltest.Seed(t, f, kernel.TxnLinks, domain.RefundLink("leg-valid", "leg-refund", now))

		form, err := api.BillMoveForm(t.Context(), "city-power")
		if err != nil {
			t.Fatal(err)
		}
		wantDue := time.Date(2027, time.January, 10, 0, 0, 0, 0, time.UTC)
		if form.Draft.CategoryID != "util-home" || form.Draft.Amount != usd(110_00) || !form.Draft.NextDue.Equal(wantDue) {
			t.Fatalf("unexpected draft after filtering: %+v", form.Draft)
		}
	})

	t.Run("shared multi-merchant category does not hijack", func(t *testing.T) {
		f, api := legacyFixture(t)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{
				ID: "leg-1", AccountID: "city-power", Date: time.Date(2026, time.October, 10, 0, 0, 0, 0, time.UTC),
				CategoryID: "util-home", Amount: usd(-110_00), Desc: "Power bill",
			},
			domain.Transaction{
				ID: "other-1", AccountID: "rewards-card", Date: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC),
				CategoryID: "util-home", Amount: usd(-300_00), Payee: "Metro Water",
			},
			domain.Transaction{
				ID: "other-2", AccountID: "rewards-card", Date: time.Date(2026, time.November, 25, 0, 0, 0, 0, time.UTC),
				CategoryID: "util-home", Amount: usd(-200_00), Payee: "Gas Service",
			},
		)
		form, err := api.BillMoveForm(t.Context(), "city-power")
		if err != nil {
			t.Fatal(err)
		}
		wantDue := time.Date(2027, time.January, 10, 0, 0, 0, 0, time.UTC)
		if form.Draft.Amount != usd(110_00) || form.Draft.PaidFromID != "checking" || !form.Draft.NextDue.Equal(wantDue) {
			t.Fatalf("shared category hijacked draft: %+v", form.Draft)
		}
	})

	t.Run("dedicated single-merchant category updates amount and funding account", func(t *testing.T) {
		f, api := legacyFixture(t)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{
				ID: "leg-1", AccountID: "city-power", Date: time.Date(2026, time.October, 10, 0, 0, 0, 0, time.UTC),
				CategoryID: "util-home", Amount: usd(-110_00),
			},
			domain.Transaction{
				ID: "fund-1", AccountID: "rewards-card", Date: time.Date(2026, time.November, 14, 0, 0, 0, 0, time.UTC),
				CategoryID: "util-home", Amount: usd(-135_00), Payee: "Solar Grid",
			},
			domain.Transaction{
				ID: "fund-2", AccountID: "rewards-card", Date: time.Date(2026, time.October, 14, 0, 0, 0, 0, time.UTC),
				CategoryID: "util-home", Amount: usd(-125_00), Payee: "solar grid",
			},
		)
		form, err := api.BillMoveForm(t.Context(), "city-power")
		if err != nil {
			t.Fatal(err)
		}
		wantDue := time.Date(2027, time.January, 14, 0, 0, 0, 0, time.UTC)
		if form.Draft.Amount != usd(135_00) || form.Draft.PaidFromID != "rewards-card" || !form.Draft.NextDue.Equal(wantDue) {
			t.Fatalf("dedicated single-merchant category did not update draft: %+v", form.Draft)
		}
	})

	t.Run("category shared with another legacy utility account is not treated as dedicated", func(t *testing.T) {
		f, api := legacyFixture(t)
		kerneltest.Seed(t, f, kernel.Accounts,
			debt("metro-water", "Metro Water", domain.TypeUtilities, domain.LiabilityPositiveOwed),
		)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{
				ID: "leg-power", AccountID: "city-power", Date: time.Date(2026, time.October, 10, 0, 0, 0, 0, time.UTC),
				CategoryID: "util-home", Amount: usd(-110_00),
			},
			domain.Transaction{
				ID: "leg-water", AccountID: "metro-water", Date: time.Date(2026, time.October, 12, 0, 0, 0, 0, time.UTC),
				CategoryID: "util-home", Amount: usd(-65_00),
			},
			domain.Transaction{
				ID: "fund-water", AccountID: "rewards-card", Date: time.Date(2026, time.November, 14, 0, 0, 0, 0, time.UTC),
				CategoryID: "util-home", Amount: usd(-70_00), Payee: "Metro Water",
			},
		)
		form, err := api.BillMoveForm(t.Context(), "city-power")
		if err != nil {
			t.Fatal(err)
		}
		wantDue := time.Date(2027, time.January, 10, 0, 0, 0, 0, time.UTC)
		if form.Draft.Amount != usd(110_00) || form.Draft.PaidFromID != "checking" || !form.Draft.NextDue.Equal(wantDue) {
			t.Fatalf("shared legacy category hijacked draft: %+v", form.Draft)
		}
	})

	t.Run("historical merchant label matches even inside shared category", func(t *testing.T) {
		f, api := legacyFixture(t)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{
				ID: "leg-1", AccountID: "city-power", Date: time.Date(2026, time.October, 10, 0, 0, 0, 0, time.UTC),
				CategoryID: "util-home", Amount: usd(-110_00), Payee: "NorthGrid",
			},
			domain.Transaction{
				ID: "fund-match", AccountID: "rewards-card", Date: time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC),
				CategoryID: "util-home", Amount: usd(-125_00), Payee: "NorthGrid Autopay",
			},
			domain.Transaction{
				ID: "fund-other", AccountID: "checking", Date: time.Date(2026, time.December, 5, 0, 0, 0, 0, time.UTC),
				CategoryID: "util-home", Amount: usd(-400_00), Payee: "Metro Water",
			},
		)
		form, err := api.BillMoveForm(t.Context(), "city-power")
		if err != nil {
			t.Fatal(err)
		}
		wantDue := time.Date(2027, time.January, 15, 0, 0, 0, 0, time.UTC)
		if form.Draft.Amount != usd(125_00) || form.Draft.PaidFromID != "rewards-card" || !form.Draft.NextDue.Equal(wantDue) {
			t.Fatalf("historical merchant match failed: %+v", form.Draft)
		}
	})
}

func TestMoveToBillsAnchoredDueDay(t *testing.T) {
	t.Run("jan 31 clamps to feb 28 and restores mar 31", func(t *testing.T) {
		f, api := legacyFixture(t)
		f.Clock.Set(time.Date(2027, time.February, 10, 12, 0, 0, 0, time.UTC))
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
			ID: "leg-jan31", AccountID: "city-power", Date: time.Date(2027, time.January, 31, 0, 0, 0, 0, time.UTC),
			CategoryID: "util-home", Amount: usd(-120_00), Payee: "City Power",
		})
		form, err := api.BillMoveForm(t.Context(), "city-power")
		if err != nil {
			t.Fatal(err)
		}
		wantFeb := time.Date(2027, time.February, 28, 0, 0, 0, 0, time.UTC)
		if !form.Draft.NextDue.Equal(wantFeb) || form.Draft.DueDay != 31 {
			t.Fatalf("draft: got NextDue=%s DueDay=%d, want 2027-02-28 DueDay=31", form.Draft.NextDue.Format(time.DateOnly), form.Draft.DueDay)
		}
		move := form.Draft
		move.RecurringID = "bill-jan31"
		move.PaidFromID = "checking"
		if _, err := api.MoveToBills(t.Context(), move); err != nil {
			t.Fatal(err)
		}
		gotRec := record(t, f, kernel.Recurring, "bill-jan31")
		if !gotRec.NextDue.Equal(wantFeb) || gotRec.DueDay != 31 {
			t.Fatalf("stored bill: got NextDue=%s DueDay=%d, want 2027-02-28 DueDay=31", gotRec.NextDue.Format(time.DateOnly), gotRec.DueDay)
		}
		mar := gotRec.Advance()
		if wantMar := time.Date(2027, time.March, 31, 0, 0, 0, 0, time.UTC); !mar.NextDue.Equal(wantMar) {
			t.Fatalf("advance after Feb 28: got %s, want %s", mar.NextDue.Format(time.DateOnly), wantMar.Format(time.DateOnly))
		}
		apr := mar.Advance()
		if wantApr := time.Date(2027, time.April, 30, 0, 0, 0, 0, time.UTC); !apr.NextDue.Equal(wantApr) {
			t.Fatalf("advance after Mar 31: got %s, want %s", apr.NextDue.Format(time.DateOnly), wantApr.Format(time.DateOnly))
		}
		may := apr.Advance()
		if wantMay := time.Date(2027, time.May, 31, 0, 0, 0, 0, time.UTC); !may.NextDue.Equal(wantMay) {
			t.Fatalf("advance after Apr 30: got %s, want %s", may.NextDue.Format(time.DateOnly), wantMay.Format(time.DateOnly))
		}
	})

	t.Run("multi-month advance from jan 31 to march does not drift to 28", func(t *testing.T) {
		f, api := legacyFixture(t)
		f.Clock.Set(time.Date(2027, time.March, 10, 12, 0, 0, 0, time.UTC))
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
			ID: "leg-jan31", AccountID: "city-power", Date: time.Date(2027, time.January, 31, 0, 0, 0, 0, time.UTC),
			CategoryID: "util-home", Amount: usd(-120_00), Payee: "City Power",
		})
		form, err := api.BillMoveForm(t.Context(), "city-power")
		if err != nil {
			t.Fatal(err)
		}
		wantMar := time.Date(2027, time.March, 31, 0, 0, 0, 0, time.UTC)
		if !form.Draft.NextDue.Equal(wantMar) || form.Draft.DueDay != 0 {
			t.Fatalf("draft: got NextDue=%s DueDay=%d, want 2027-03-31 DueDay=0", form.Draft.NextDue.Format(time.DateOnly), form.Draft.DueDay)
		}
	})

	t.Run("non-clamped date or weekly cadence clears due day", func(t *testing.T) {
		f, api := legacyFixture(t)
		form, err := api.BillMoveForm(t.Context(), "city-power")
		if err != nil {
			t.Fatal(err)
		}
		move := form.Draft
		move.RecurringID = "bill-mid"
		move.Amount = usd(120_00)
		move.NextDue = time.Date(2027, time.February, 15, 0, 0, 0, 0, time.UTC)
		move.DueDay = 31
		move.PaidFromID = "checking"
		if _, err := api.MoveToBills(t.Context(), move); err != nil {
			t.Fatal(err)
		}
		if got := record(t, f, kernel.Recurring, "bill-mid"); got.DueDay != 0 {
			t.Fatalf("non-clamped NextDue should clear DueDay, got %d", got.DueDay)
		}
		form2, err := api.BillMoveForm(t.Context(), "metro-water")
		if err != nil {
			t.Fatal(err)
		}
		move2 := form2.Draft
		move2.RecurringID = "bill-weekly"
		move2.Amount = usd(65_00)
		move2.Cadence = domain.CadenceWeekly
		move2.NextDue = time.Date(2027, time.February, 28, 0, 0, 0, 0, time.UTC)
		move2.DueDay = 31
		move2.PaidFromID = "checking"
		if _, err := api.MoveToBills(t.Context(), move2); err != nil {
			t.Fatal(err)
		}
		if got := record(t, f, kernel.Recurring, "bill-weekly"); got.DueDay != 0 {
			t.Fatalf("weekly cadence should clear DueDay, got %d", got.DueDay)
		}
	})
}

func TestMoveToBillsRejectsInvalidCurrency(t *testing.T) {
	for _, tc := range []struct {
		name    string
		acctCur string
		moveCur string
	}{
		{"empty account currency", "", ""},
		{"empty account currency with USD move", "", "USD"},
		{"unregistered ZZZ currency", "ZZZ", "ZZZ"},
		{"unregistered ZZZ account with USD move", "ZZZ", "USD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := kerneltest.New(t)
			f.Clock.Set(time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC))
			f.Broken("damaged legacy utilities account has invalid currency")
			bad := debt("bad-bill", "City Power", domain.TypeUtilities, domain.LiabilityPositiveOwed)
			bad.Currency = tc.acctCur
			bad.OpeningBalance = money.Zero(tc.acctCur)
			kerneltest.Seed(t, f, kernel.Accounts, bad)
			api := accounts.New(f.Kernel)
			form, err := api.BillMoveForm(t.Context(), "bad-bill")
			if err != nil {
				t.Fatal(err)
			}
			move := form.Draft
			move.RecurringID = "bill-bad"
			move.Amount = money.New(120_00, tc.moveCur)
			move.NextDue = time.Date(2027, time.January, 10, 0, 0, 0, 0, time.UTC)
			before := f.Store.Dump()
			_, err = api.MoveToBills(t.Context(), move)
			wantProblems(t, err, accounts.ProblemBillAmount)
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Fatal("failed MoveToBills mutated the store")
			}
		})
	}
}

func TestMoveToBillsAmountBounds(t *testing.T) {
	t.Run("MaxMinor accepted", func(t *testing.T) {
		f := kerneltest.New(t)
		f.Clock.Set(time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC))
		kerneltest.Seed(t, f, kernel.Accounts,
			asset("checking", "Checking", domain.TypeChecking),
			debt("power", "City Power", domain.TypeUtilities, domain.LiabilityPositiveOwed),
		)
		api := accounts.New(f.Kernel)
		form, err := api.BillMoveForm(t.Context(), "power")
		if err != nil {
			t.Fatal(err)
		}
		move := form.Draft
		move.RecurringID = "bill-max"
		move.Amount = usd(money.MaxMinor)
		move.NextDue = time.Date(2027, time.January, 10, 0, 0, 0, 0, time.UTC)
		if _, err := api.MoveToBills(t.Context(), move); err != nil {
			t.Fatalf("MaxMinor refused: %v", err)
		}
		if got := record(t, f, kernel.Recurring, "bill-max"); got.Amount != usd(-money.MaxMinor) {
			t.Fatalf("Amount = %v, want %v", got.Amount, usd(-money.MaxMinor))
		}
	})

	t.Run("MaxMinor+1 refused without mutating store", func(t *testing.T) {
		f := kerneltest.New(t)
		f.Clock.Set(time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC))
		kerneltest.Seed(t, f, kernel.Accounts,
			asset("checking", "Checking", domain.TypeChecking),
			debt("power", "City Power", domain.TypeUtilities, domain.LiabilityPositiveOwed),
		)
		api := accounts.New(f.Kernel)
		form, err := api.BillMoveForm(t.Context(), "power")
		if err != nil {
			t.Fatal(err)
		}
		move := form.Draft
		move.RecurringID = "bill-over-max"
		move.Amount = usd(money.MaxMinor + 1)
		move.NextDue = time.Date(2027, time.January, 10, 0, 0, 0, 0, time.UTC)
		before := f.Store.Dump()
		_, err = api.MoveToBills(t.Context(), move)
		wantProblems(t, err, accounts.ProblemBillAmount)
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Fatal("failed MoveToBills mutated the store")
		}
	})
}

func TestBillMoveFormRejectsSingleUnrelatedFundingMerchant(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Accounts,
		asset("checking", "Checking", domain.TypeChecking),
		debt("card", "Rewards Card", domain.TypeCreditCard, domain.LiabilityNegativeOwed),
		debt("power", "City Power", domain.TypeUtilities, domain.LiabilityPositiveOwed),
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "util", Name: "Utilities", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{
			ID: "legacy-power", AccountID: "power", CategoryID: "util",
			Date:  time.Date(2026, time.July, 10, 0, 0, 0, 0, time.UTC),
			Payee: "City Power", Amount: usd(-145_00),
		},
		// Only one funding merchant exists in Utilities, but it is a different merchant than City Power.
		domain.Transaction{
			ID: "card-water", AccountID: "card", CategoryID: "util",
			Date:  time.Date(2026, time.November, 22, 0, 0, 0, 0, time.UTC),
			Payee: "Metro Water", Amount: usd(-62_00),
		},
	)
	api := accounts.New(f.Kernel)
	form, err := api.BillMoveForm(t.Context(), "power")
	if err != nil {
		t.Fatal(err)
	}
	if form.Draft.Amount != usd(145_00) {
		t.Errorf("Amount = %v, want legacy $145.00 (unrelated single funding merchant must not override)", form.Draft.Amount)
	}
	if form.Draft.PaidFromID != "checking" {
		t.Errorf("PaidFromID = %q, want default checking (not card from unrelated merchant)", form.Draft.PaidFromID)
	}
	if !form.Draft.NextDue.Equal(time.Date(2027, time.January, 10, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("NextDue = %v, want 2027-01-10 from legacy history", form.Draft.NextDue)
	}
}

func TestBillMoveFormCategoryOnlyLabelDoesNotMatchSubstringMerchant(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Accounts,
		asset("checking", "Checking", domain.TypeChecking),
		debt("card", "Rewards Card", domain.TypeCreditCard, domain.LiabilityNegativeOwed),
		debt("power", "City Power", domain.TypeUtilities, domain.LiabilityPositiveOwed),
		debt("water", "Metro Water", domain.TypeUtilities, domain.LiabilityPositiveOwed),
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "util", Name: "Utilities", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		// Legacy description equals the shared category name "Utilities".
		domain.Transaction{
			ID: "legacy-power", AccountID: "power", CategoryID: "util",
			Date: time.Date(2026, time.July, 10, 0, 0, 0, 0, time.UTC),
			Desc: "Utilities", Amount: usd(-145_00),
		},
		domain.Transaction{
			ID: "legacy-water", AccountID: "water", CategoryID: "util",
			Date: time.Date(2026, time.July, 12, 0, 0, 0, 0, time.UTC),
			Desc: "Utilities", Amount: usd(-62_00),
		},
		// Funding merchant contains "Utilities" as a substring, but is unrelated to City Power.
		domain.Transaction{
			ID: "card-water", AccountID: "card", CategoryID: "util",
			Date:  time.Date(2026, time.November, 22, 0, 0, 0, 0, time.UTC),
			Payee: "Metro Water Utilities", Amount: usd(-68_00),
		},
	)
	api := accounts.New(f.Kernel)
	form, err := api.BillMoveForm(t.Context(), "power")
	if err != nil {
		t.Fatal(err)
	}
	if form.Draft.Amount != usd(145_00) {
		t.Errorf("Amount = %v, want legacy $145.00 (category-only label must not substring-match unrelated merchant)", form.Draft.Amount)
	}
	if form.Draft.PaidFromID != "checking" {
		t.Errorf("PaidFromID = %q, want default checking", form.Draft.PaidFromID)
	}
}

func TestBillCadences(t *testing.T) {
	var _ accounts.BillCadence = domain.CadenceMonthly
	got := accounts.BillCadences()
	want := []accounts.BillCadence{
		domain.CadenceMonthly,
		domain.CadenceWeekly,
		domain.CadenceBiweekly,
		domain.CadenceSemimonthly,
		domain.CadenceFourWeeks,
		domain.CadenceQuarterly,
		domain.CadenceTwiceAYear,
		domain.CadenceYearly,
		domain.CadenceDaily,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("BillCadences: got %v, want %v", got, want)
	}
	if len(got) != len(domain.Cadences()) {
		t.Fatalf("BillCadences len=%d, domain.Cadences len=%d", len(got), len(domain.Cadences()))
	}
	for _, c := range got {
		if !c.Known() {
			t.Fatalf("cadence %q is not known", c)
		}
	}
}
