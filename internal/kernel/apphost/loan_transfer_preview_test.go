// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func openLoanPreviewApp(t *testing.T, today time.Time, accts []domain.Account, txns []domain.Transaction, fx map[string]float64) (*Host, accounts.API, transactions.API) {
	t.Helper()
	return openLoanApp(t, func() time.Time { return today }, accts, txns, fx)
}

// openLoanApp is openLoanPreviewApp with a clock that can go on.
func openLoanApp(t *testing.T, clock func() time.Time, accts []domain.Account, txns []domain.Transaction, fx map[string]float64) (*Host, accounts.API, transactions.API) {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app.SetClock(clock)
	// The entries go straight to the store, so that nothing is booked for them.
	if err := app.Store().PutTransactionsAtomic(txns); err != nil {
		t.Fatal(err)
	}
	h, err := New(app, Options{Settings: device.New(app, device.Options{})})
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.Kernel.Do(t.Context(), kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if len(fx) > 0 {
			if err := kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(fx)}); err != nil {
				return err
			}
		}
		for _, a := range accts {
			if err := kernel.Put(tx, kernel.Accounts, a); err != nil {
				return err
			}
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	return h, h.Accounts, h.Transactions
}

func actualStatedBalance(t *testing.T, h *Host, accountID string, through time.Time) money.Money {
	t.Helper()
	got, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (money.Money, error) {
		a, err := kernel.Require(r, kernel.Accounts, accountID)
		if err != nil {
			return money.Money{}, err
		}
		all, err := kernel.List(r, kernel.Transactions)
		if err != nil {
			return money.Money{}, err
		}
		bal, err := ledger.BalanceThrough(a, all, dateutil.CalendarDayUTC(through))
		if err != nil {
			return money.Money{}, err
		}
		return money.New(reconcile.Stated(bal.Amount, reconcile.ConventionFor(a)), a.Currency), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func assertPreviewMatchesTransfer(t *testing.T, h *Host, api accounts.API, ask accounts.Transfer, today time.Time) accounts.TransferPreview {
	t.Helper()
	preview, err := api.PreviewTransfer(t.Context(), ask)
	if err != nil {
		t.Fatalf("PreviewTransfer: %v", err)
	}
	ask.Shown = &preview
	if _, err := api.Transfer(t.Context(), ask); err != nil {
		t.Fatalf("Transfer(with Shown): %v", err)
	}
	through := dateutil.CalendarDayUTC(today)
	if !ask.Day.IsZero() && dateutil.CalendarDayUTC(ask.Day).After(through) {
		through = dateutil.CalendarDayUTC(ask.Day)
	}
	if got := actualStatedBalance(t, h, ask.FromAccountID, through); got != preview.From.After {
		t.Fatalf("From %s after Transfer = %v, preview promised %v", ask.FromAccountID, got, preview.From.After)
	}
	if got := actualStatedBalance(t, h, ask.ToAccountID, through); got != preview.To.After {
		t.Fatalf("To %s after Transfer = %v, preview promised %v", ask.ToAccountID, got, preview.To.After)
	}
	return preview
}

func TestPreviewTransferToLoanMatchesSavedOutcome(t *testing.T) {
	today := time.Date(2026, time.March, 18, 12, 0, 0, 0, time.UTC)
	apr := 7.4
	escrow := money.New(100_00, "USD")
	checking := domain.Account{
		ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
		OpeningBalance: money.New(50000_00, "USD"),
	}
	carLoan := func(sign domain.LiabilitySign, rate *float64, inc *money.Money) domain.Account {
		a := domain.Account{
			ID: "car", Name: "Car loan", OwnerID: domain.GroupOwnerID,
			Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
			LiabilitySign: sign, InterestRateAPR: rate, MinPayment: money.New(620_00, "USD"),
			PaymentIncludes: inc, DueDayOfMonth: 18,
		}
		a.OpeningBalance = money.New(reconcile.Stored(-16200_00, reconcile.ConventionFor(a)), "USD")
		return a
	}

	t.Run("first payment books interest (negative-owed and positive-owed)", func(t *testing.T) {
		for _, sign := range []domain.LiabilitySign{domain.LiabilityNegativeOwed, domain.LiabilityPositiveOwed} {
			h, api, _ := openLoanPreviewApp(t, today, []domain.Account{checking, carLoan(sign, &apr, nil)}, nil, nil)
			preview := assertPreviewMatchesTransfer(t, h, api, accounts.Transfer{
				ID: "pay-1", FromAccountID: "checking", ToAccountID: "car",
				Amount: money.New(620_00, "USD"), Day: today, Description: "Car payment",
			}, today)
			// $16,200 at 7.4% = $99.90 interest; -$16,200 + $620 - $99.90 = -$15,679.90.
			if want := money.New(-15679_90, "USD"); preview.To.After != want {
				t.Fatalf("sign=%s: To.After = %v, want %v", sign, preview.To.After, want)
			}
			if want := money.New(520_10, "USD"); preview.To.Change != want {
				t.Fatalf("sign=%s: To.Change = %v, want %v", sign, preview.To.Change, want)
			}
			if want := money.New(620_00, "USD"); preview.Arrives != want {
				t.Fatalf("sign=%s: Arrives = %v, want %v", sign, preview.Arrives, want)
			}
		}
	})

	t.Run("first payment with escrow includes both escrow and interest", func(t *testing.T) {
		h, api, _ := openLoanPreviewApp(t, today, []domain.Account{checking, carLoan(domain.LiabilityNegativeOwed, &apr, &escrow)}, nil, nil)
		preview := assertPreviewMatchesTransfer(t, h, api, accounts.Transfer{
			ID: "pay-esc", FromAccountID: "checking", ToAccountID: "car",
			Amount: money.New(620_00, "USD"), Day: today, Description: "Car payment",
		}, today)
		// -$16,200 + $620 - $100 (escrow) - $99.90 (interest) = -$15,779.90.
		if want := money.New(-15779_90, "USD"); preview.To.After != want {
			t.Fatalf("To.After = %v, want %v", preview.To.After, want)
		}
	})

	t.Run("several transfers in one month: later second transfer books no extra interest", func(t *testing.T) {
		h, api, _ := openLoanPreviewApp(t, today, []domain.Account{checking, carLoan(domain.LiabilityNegativeOwed, &apr, nil)}, nil, nil)
		assertPreviewMatchesTransfer(t, h, api, accounts.Transfer{
			ID: "pay-mar-10", FromAccountID: "checking", ToAccountID: "car",
			Amount: money.New(620_00, "USD"), Day: time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC),
		}, today)
		preview2 := assertPreviewMatchesTransfer(t, h, api, accounts.Transfer{
			ID: "pay-mar-18", FromAccountID: "checking", ToAccountID: "car",
			Amount: money.New(200_00, "USD"), Day: today,
		}, today)
		if want := money.New(200_00, "USD"); preview2.To.Change != want {
			t.Fatalf("second same-month transfer Change = %v, want %v (no duplicate interest)", preview2.To.Change, want)
		}
	})

	t.Run("several transfers in one month: earlier second transfer restates month anchor", func(t *testing.T) {
		h, api, _ := openLoanPreviewApp(t, today, []domain.Account{checking, carLoan(domain.LiabilityNegativeOwed, &apr, nil)}, nil, nil)
		// First make a March 15 payment (books interest on $16,200). Also seed an extra charge on March 12 so March 10 vs March 15 have different pre-payment balances.
		assertPreviewMatchesTransfer(t, h, api, accounts.Transfer{
			ID: "pay-mar-15", FromAccountID: "checking", ToAccountID: "car",
			Amount: money.New(620_00, "USD"), Day: time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC),
		}, today)
		// Now add an earlier payment on March 5; March's anchor moves from March 15 to March 5.
		assertPreviewMatchesTransfer(t, h, api, accounts.Transfer{
			ID: "pay-mar-05", FromAccountID: "checking", ToAccountID: "car",
			Amount: money.New(200_00, "USD"), Day: time.Date(2026, time.March, 5, 0, 0, 0, 0, time.UTC),
		}, today)
	})

	t.Run("corrected share (ShareByPerson) is preserved in preview and save", func(t *testing.T) {
		mar15 := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)
		existing := []domain.Transaction{
			{ID: "p-mar-out", AccountID: "checking", Date: mar15, Amount: money.New(-620_00, "USD"), TransferAccountID: "car", TransferGroupID: "g-mar"},
			{ID: "p-mar-in", AccountID: "car", Date: mar15, Amount: money.New(620_00, "USD"), TransferAccountID: "checking", TransferGroupID: "g-mar"},
			{ID: repay.ShareID(repay.InterestPrefix, "car", mar15), AccountID: "car", Date: mar15, Amount: money.New(-85_00, "USD"), Desc: "Interest, estimated", ShareSource: domain.ShareByPerson},
		}
		h, api, _ := openLoanPreviewApp(t, today, []domain.Account{checking, carLoan(domain.LiabilityNegativeOwed, &apr, nil)}, existing, nil)
		// An earlier February transfer books February interest ($99.90) without overwriting March's person-corrected -$85.00.
		feb15 := time.Date(2026, time.February, 15, 0, 0, 0, 0, time.UTC)
		preview := assertPreviewMatchesTransfer(t, h, api, accounts.Transfer{
			ID: "pay-feb-15", FromAccountID: "checking", ToAccountID: "car",
			Amount: money.New(620_00, "USD"), Day: feb15,
		}, today)
		// Before = -$16,200 + $620 - $85 = -$15,665.00. Adding Feb $620 books Feb interest -$99.90; March -$85 stays untouched.
		if want := money.New(-15665_00+620_00-99_90, "USD"); preview.To.After != want {
			t.Fatalf("To.After with corrected March share = %v, want %v", preview.To.After, want)
		}
	})

	t.Run("loan without a rate books zero interest", func(t *testing.T) {
		h, api, _ := openLoanPreviewApp(t, today, []domain.Account{checking, carLoan(domain.LiabilityNegativeOwed, nil, nil)}, nil, nil)
		preview := assertPreviewMatchesTransfer(t, h, api, accounts.Transfer{
			ID: "pay-norate", FromAccountID: "checking", ToAccountID: "car",
			Amount: money.New(620_00, "USD"), Day: today,
		}, today)
		if want := money.New(-15580_00, "USD"); preview.To.After != want {
			t.Fatalf("no-rate To.After = %v, want %v", preview.To.After, want)
		}
	})

	t.Run("another currency converts via saved rate and books interest in loan currency", func(t *testing.T) {
		eurLoan := domain.Account{
			ID: "eur-loan", Name: "Euro loan", OwnerID: domain.GroupOwnerID,
			Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "EUR",
			OpeningBalance: money.New(-16200_00, "EUR"), InterestRateAPR: &apr,
			MinPayment: money.New(620_00, "EUR"), DueDayOfMonth: 18,
		}
		// 1 EUR = $2 USD, so $1,240 USD converts to €620 EUR arriving; €16,200 at 7.4% = €99.90 interest.
		h, api, _ := openLoanPreviewApp(t, today, []domain.Account{checking, eurLoan}, nil, map[string]float64{"EUR": 2})
		preview := assertPreviewMatchesTransfer(t, h, api, accounts.Transfer{
			ID: "pay-fx", FromAccountID: "checking", ToAccountID: "eur-loan",
			Amount: money.New(1240_00, "USD"), Day: today,
		}, today)
		if !preview.Converted {
			t.Fatal("expected Converted=true")
		}
		if want := money.New(620_00, "EUR"); preview.Arrives != want {
			t.Fatalf("Arrives = %v, want %v", preview.Arrives, want)
		}
		if want := money.New(-15679_90, "EUR"); preview.To.After != want {
			t.Fatalf("FX To.After = %v, want %v", preview.To.After, want)
		}
		if want := money.New(520_10, "EUR"); preview.To.Change != want {
			t.Fatalf("FX To.Change = %v, want %v", preview.To.Change, want)
		}
	})

	t.Run("payment dated earlier books its month and restates later booked interest", func(t *testing.T) {
		h, api, _ := openLoanPreviewApp(t, today, []domain.Account{checking, carLoan(domain.LiabilityNegativeOwed, &apr, nil)}, nil, nil)
		// First pay in March (interest on $16,200 = $99.90 -> balance -$15,679.90).
		assertPreviewMatchesTransfer(t, h, api, accounts.Transfer{
			ID: "pay-mar", FromAccountID: "checking", ToAccountID: "car",
			Amount: money.New(620_00, "USD"), Day: time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC),
		}, today)
		// Now back-date a February payment: books Feb interest ($99.90 on $16,200) AND restates March interest down from $99.90 to $96.69 (on $15,679.90)!
		preview := assertPreviewMatchesTransfer(t, h, api, accounts.Transfer{
			ID: "pay-feb", FromAccountID: "checking", ToAccountID: "car",
			Amount: money.New(620_00, "USD"), Day: time.Date(2026, time.February, 15, 0, 0, 0, 0, time.UTC),
		}, today)
		// -$16,200 + $620 (Feb) - $99.90 (Feb int) + $620 (Mar) - $96.69 (restated Mar int) = -$15,156.59.
		if want := money.New(-15156_59, "USD"); preview.To.After != want {
			t.Fatalf("earlier-dated payment To.After = %v, want %v", preview.To.After, want)
		}
	})

	t.Run("Shown refuses transfer when loan rate changes between preview and save", func(t *testing.T) {
		h, api, _ := openLoanPreviewApp(t, today, []domain.Account{checking, carLoan(domain.LiabilityNegativeOwed, &apr, nil)}, nil, nil)
		ask := accounts.Transfer{
			ID: "pay-stale", FromAccountID: "checking", ToAccountID: "car",
			Amount: money.New(620_00, "USD"), Day: today,
		}
		preview, err := api.PreviewTransfer(t.Context(), ask)
		if err != nil {
			t.Fatal(err)
		}
		// Change the loan's APR before saving.
		newAPR := 9.0
		if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.rate", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			a, err := kernel.Require(tx, kernel.Accounts, "car")
			if err != nil {
				return err
			}
			a = a.WithCorrectedRate(&newAPR)
			return kernel.Put(tx, kernel.Accounts, a)
		}}); err != nil {
			t.Fatal(err)
		}
		ask.Shown = &preview
		if _, err := api.Transfer(t.Context(), ask); !errors.Is(err, kernel.ErrConflict) {
			t.Fatalf("Transfer after APR changed = %v, want ErrConflict", err)
		}
	})
}

func TestMakeTransferPairingExistingLoanRowBooksInterest(t *testing.T) {
	today := time.Date(2026, time.March, 18, 12, 0, 0, 0, time.UTC)
	apr := 7.4
	checking := domain.Account{
		ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
		OpeningBalance: money.New(50000_00, "USD"),
	}
	car := domain.Account{
		ID: "car", Name: "Car loan", OwnerID: domain.GroupOwnerID,
		Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		OpeningBalance: money.New(-16200_00, "USD"), InterestRateAPR: &apr,
		MinPayment: money.New(620_00, "USD"),
	}
	// Two imported non-transfer transactions: outgoing -$620 on Checking, incoming +$620 on Car loan.
	imported := []domain.Transaction{
		{ID: "imp-out", AccountID: "checking", Date: today, Desc: "Auto loan", Amount: money.New(-620_00, "USD")},
		{ID: "imp-in", AccountID: "car", Date: today, Desc: "Payment received", Amount: money.New(620_00, "USD")},
	}
	h, _, txns := openLoanPreviewApp(t, today, []domain.Account{checking, car}, imported, nil)

	outDetails, err := txns.Transaction(t.Context(), "imp-out")
	if err != nil {
		t.Fatal(err)
	}
	inDetails, err := txns.Transaction(t.Context(), "imp-in")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := txns.MakeTransfer(t.Context(), transactions.Pairing{
		Transaction: outDetails.Ref,
		Other:       &inDetails.Ref,
	}); err != nil {
		t.Fatalf("MakeTransfer(Other != nil): %v", err)
	}
	// Pairing the existing loan row must book March's $99.90 interest, leaving -$15,679.90.
	if got, want := actualStatedBalance(t, h, "car", today), money.New(-15679_90, "USD"); got != want {
		t.Fatalf("car balance after MakeTransfer(Other != nil) = %v, want %v", got, want)
	}
}

// TestEveryWayToPayALoanLeavesWhatThePreviewSays pays the same loan with each command that can, and
// compares what is owed with the preview of the transfer: the interest of the month is part of both.
func TestEveryWayToPayALoanLeavesWhatThePreviewSays(t *testing.T) {
	today := time.Date(2026, time.March, 18, 12, 0, 0, 0, time.UTC)
	day := dateutil.CalendarDayUTC(today)
	apr, paid := 7.4, money.New(620_00, "USD")
	seed := []domain.Account{
		{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(50000_00, "USD")},
		{ID: "car", Name: "Car loan", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeLoan,
			Currency: "USD", OpeningBalance: money.New(-16200_00, "USD"), InterestRateAPR: &apr, MinPayment: paid},
	}
	bill := domain.Recurring{ID: "bill", Label: "Car loan payment", Amount: money.New(-620_00, "USD"), AccountID: "checking",
		Cadence: domain.CadenceMonthly, NextDue: day}
	imported := domain.Transaction{ID: "row", AccountID: "checking", Date: day, Desc: "Auto loan", Amount: money.New(-620_00, "USD")}

	for name, pay := range map[string]func(*Host) error{
		"a transfer": func(h *Host) error {
			_, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: "t", FromAccountID: "checking", ToAccountID: "car", Amount: paid, Day: day})
			return err
		},
		"a bill that is marked paid": func(h *Host) error {
			_, err := h.Recurring.Pay(t.Context(), recurring.Payment{ID: "bill", Due: day, On: day})
			return err
		},
		"a payment that is made a transfer": func(h *Host) error {
			row, err := h.Transactions.Transaction(t.Context(), "row")
			if err != nil {
				return err
			}
			_, err = h.Transactions.MakeTransfer(t.Context(), transactions.Pairing{Transaction: row.Ref, NewID: "other", AccountID: "car"})
			return err
		},
		"a workflow": func(h *Host) error {
			_, err := h.OldWorkflows.Run(t.Context(), "run", "flow")
			return err
		},
		"the assistant": func(h *Host) error {
			return change(h.Kernel)(t.Context(), assistant.Planned{ID: "asked", Kind: assistant.ChangeTransfer, AccountID: "checking", ToAccountID: "car", Amount: paid, Day: day})
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, api, _ := openLoanPreviewApp(t, today, seed, []domain.Transaction{imported}, nil)
			flow := automation("flow", workflow.TriggerManual, workflow.ActionTransfer)
			flow.Actions[0].TransferFromAccountID, flow.Actions[0].TransferToAccountID, flow.Actions[0].TransferAmount = "checking", "car", paid.Amount
			if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.more", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return errors.Join(kernel.Put(tx, kernel.Recurring, bill), kernel.Put(tx, kernel.Workflows, flow))
			}}); err != nil {
				t.Fatal(err)
			}
			said, err := api.PreviewTransfer(t.Context(), accounts.Transfer{FromAccountID: "checking", ToAccountID: "car", Amount: paid, Day: day})
			if err != nil {
				t.Fatal(err)
			}
			if err := pay(h); err != nil {
				t.Fatal(err)
			}
			if got := actualStatedBalance(t, h, "car", today); got != said.To.After || got.Amount != -15679_90 {
				t.Errorf("the loan is at %v, the preview said %v", got, said.To.After)
			}
		})
	}
}

// TestALoanBillPaidWithAnotherAmountLowersTheLoan pays a bill of $620.00 for a loan with more and with
// less than that. It was booked as spending then, and the loan stayed as it was.
func TestALoanBillPaidWithAnotherAmountLowersTheLoan(t *testing.T) {
	today := time.Date(2026, time.March, 18, 12, 0, 0, 0, time.UTC)
	day, apr := dateutil.CalendarDayUTC(today), 7.4
	seed := []domain.Account{
		{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(50000_00, "USD")},
		{ID: "euro", Name: "Euro account", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "EUR", OpeningBalance: money.New(50000_00, "EUR")},
		{ID: "car", Name: "Car loan", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeLoan,
			Currency: "USD", OpeningBalance: money.New(-16200_00, "USD"), InterestRateAPR: &apr, MinPayment: money.New(620_00, "USD")},
	}
	for _, c := range []struct {
		from string
		paid money.Money
		owed int64
	}{
		{"checking", money.New(620_00, "USD"), -15679_90},
		{"checking", money.New(700_00, "USD"), -15599_90},
		{"checking", money.New(300_00, "USD"), -15999_90},
		{"euro", money.New(310_00, "EUR"), -15679_90},
	} {
		h, api, _ := openLoanPreviewApp(t, today, seed, nil, map[string]float64{"EUR": 2})
		if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.bill", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "bill", Label: "Car loan payment", Amount: money.New(-620_00, "USD"),
				AccountID: "checking", Cadence: domain.CadenceMonthly, NextDue: day})
		}}); err != nil {
			t.Fatal(err)
		}
		said, err := api.PreviewTransfer(t.Context(), accounts.Transfer{FromAccountID: c.from, ToAccountID: "car", Amount: c.paid, Day: day})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.Recurring.Pay(t.Context(), recurring.Payment{ID: "bill", Due: day, On: day, Amount: c.paid, AccountID: c.from}); err != nil {
			t.Fatal(err)
		}
		if got := actualStatedBalance(t, h, "car", today); got.Amount != c.owed || got != said.To.After {
			t.Errorf("after a payment of %v the loan is at %v, not %d; a transfer says %v", c.paid, got, c.owed, said.To.After)
		}
	}
}

// TestLoanPaymentsMatchTheProvedModel runs formal/lean/vectors/loan-pages-transfer.tsv through the
// preview and the command of the accounts page: both have to say what the model says, down to each
// booked entry of interest and escrow.
func TestLoanPaymentsMatchTheProvedModel(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	for i, line := range leanvectors.Lines(t, "loan-pages-transfer.tsv") {
		var f []int64
		for _, text := range strings.Split(line, "\t") {
			n, err := strconv.ParseInt(text, 10, 64)
			if err != nil {
				t.Fatalf("line %d: %v", i+1, err)
			}
			f = append(f, n)
		}
		if len(f) != 31 {
			t.Fatalf("line %d has %d fields, not 31", i+1, len(f))
		}
		on := func(offset int64) time.Time { return start.AddDate(0, 0, int(offset)) }
		code := []string{"USD", "JPY", "KWD"}[f[0]]
		for _, sign := range []domain.LiabilitySign{domain.LiabilityNegativeOwed, domain.LiabilityPositiveOwed} {
			apr := float64(f[2]) / 100
			loan := domain.Account{ID: "loan", Name: "Loan", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeLoan,
				Currency: code, LiabilitySign: sign, InterestRateAPR: &apr, MinPayment: money.New(f[5], code)}
			convention := reconcile.ConventionFor(loan)
			loan.OpeningBalance = money.New(reconcile.Stored(-f[1], convention), code)
			if f[3] > 0 {
				loan = loan.WithRateChange(float64(f[4])/100, on(f[3]))
			}
			if f[6] > 0 {
				escrow := money.New(f[6], code)
				loan.PaymentIncludes = &escrow
			}
			if f[7] > 0 {
				loan.BalanceAsOf = on(f[7])
			}
			checking := domain.Account{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset,
				Type: domain.TypeChecking, Currency: code, OpeningBalance: money.New(90_000_000, code)}
			var rows []domain.Transaction
			for slot := range 3 {
				at := 11 + slot*4
				day, amount := on(f[at]), f[at+2]
				row := domain.Transaction{ID: fmt.Sprintf("row%d", slot), AccountID: "loan", Date: day, Cleared: f[at+3]%2 == 1,
					Amount: money.New(reconcile.Stored(-amount, convention), code)}
				switch f[at+1] {
				case 0:
					continue
				case 1:
					row.Amount.Amount = -row.Amount.Amount
					row.TransferAccountID, row.TransferGroupID = "checking", "group"+row.ID
					rows = append(rows, domain.Transaction{ID: row.ID + "-out", AccountID: "checking", Date: day,
						Amount: money.New(-amount, code), TransferAccountID: "loan", TransferGroupID: row.TransferGroupID})
				case 2:
					row.Desc = "Interest charged"
				case 3:
					row.ID = repay.ShareID(repay.InterestPrefix, "loan", day)
				case 4:
					row.ID = repay.ShareID(repay.IncludedPrefix, "loan", day)
				}
				if f[at+3]/2%2 == 1 {
					row.ShareSource = domain.ShareByPerson
				}
				rows = append(rows, row)
			}
			today := on(f[8]).Add(12 * time.Hour)
			h, api, _ := openLoanPreviewApp(t, today, []domain.Account{checking, loan}, rows, nil)
			said := assertPreviewMatchesTransfer(t, h, api, accounts.Transfer{ID: "pay", FromAccountID: "checking", ToAccountID: "loan",
				Amount: money.New(f[10], code), Day: on(f[9])}, today)
			if said.To.Before.Amount != f[23] || said.To.After.Amount != f[24] {
				t.Fatalf("line %d (%s): the preview goes from %d to %d, the model from %d to %d", i+1, sign, said.To.Before.Amount, said.To.After.Amount, f[23], f[24])
			}
			for part, prefix := range []string{repay.InterestPrefix, repay.IncludedPrefix} {
				for month := range 3 {
					id := repay.ShareID(prefix, "loan", time.Date(2026, time.February+time.Month(month), 1, 0, 0, 0, 0, time.UTC))
					entry, _, err := readTransaction(t, h, id)
					if err != nil {
						t.Fatal(err)
					}
					if got, want := reconcile.Stated(entry.Amount.Amount, convention), f[25+part*3+month]; got != want {
						t.Fatalf("line %d (%s): %s is %d, the model says %d", i+1, sign, id, got, want)
					}
				}
			}
		}
	}
}

func readTransaction(t *testing.T, h *Host, id string) (domain.Transaction, bool, error) {
	t.Helper()
	var found bool
	row, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (out domain.Transaction, err error) {
		out, found, err = kernel.Get(r, kernel.Transactions, id)
		return out, err
	})
	return row, found, err
}
