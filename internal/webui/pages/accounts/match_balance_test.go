// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Somebody adds an account with $500 (what the bank shows today), then imports older payments (+$1,000 and -$700).
// Matching with a statement of $500 offers both entries ticked, keeps the -$300 correction as a statement adjustment,
// and leaves the balance at $500. Unticking a payment immediately shows what that changes before anything is booked.
func TestMatchOnStartNowOffersTicksKeepsBalanceAndWarnsOnUntick(t *testing.T) {
	app, api := household(t, checking())
	ctx := t.Context()
	today := app.Today()
	form, err := api.Form(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	draft := form.Draft
	draft.ID, draft.Name, draft.Type, draft.Currency = "bank", "Bank", domain.TypeChecking, "USD"
	draft.Start = &accounts.Start{Amount: usd(500_00), Now: true}
	if _, err := api.Add(ctx, draft); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Kernel.Do(ctx, kernel.Command{Name: "test.import", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "pay", AccountID: "bank", Date: today.AddDate(0, 0, -8), Payee: "Employer", Amount: usd(1_000_00), Source: domain.TxnSourceImported,
		}); err != nil {
			return err
		}
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "rent", AccountID: "bank", Date: today.AddDate(0, 0, -5), Payee: "Landlord", Amount: usd(-700_00), Source: domain.TxnSourceImported,
		})
	}}); err != nil {
		t.Fatal(err)
	}
	// webuitest does not wire accounts.Reactions(), so apply the -$300 balance correction for today's $500 balance.
	if _, err := api.SetBalance(ctx, "bank", accounts.BalanceUpdate{EntryID: "said500", Target: usd(500_00), Description: "Balance correction"}); err != nil {
		t.Fatal(err)
	}

	s := open(t, app, api, "/accounts?match=bank")
	enter(s, "Balance on that day", "500")
	s.Press("button", "Next")
	// Lands on Step 2 with both entries offered ticked and matching.
	s.WaitFor("both offered ticked", has(s, "Bank matches the statement of", "Employer", "Landlord"))
	if has(s, "After this")() {
		t.Errorf("unexpected balance-change warning when balance stays $500: %s", s.Text())
	}

	// Untick Employer (+$1,000): the form immediately says what is left and what today's balance becomes.
	s.User.Click(s.QueryAll(`#ticks [role="option"]`)[0])
	s.WaitFor("difference and balance change", has(s,
		"$1,000 still to explain. The statement has more than you ticked.",
		"After this the account holds $1,500, because 1 payment is not on this statement.",
	))

	// Re-tick Employer, go to Step 3, and finish: balance stays $500.
	s.User.Click(s.QueryAll(`#ticks [role="option"]`)[0])
	s.WaitFor("matches again", has(s, "Bank matches the statement of"))
	s.Press("button", "Next")
	s.Press("button", "Finish")
	s.WaitFor("drawer closed", closed(s))
	bal, err := api.Balance(ctx, "bank")
	if err != nil || bal.Now != usd(500_00) {
		t.Fatalf("balance after finish = %v (%v), want $500", bal.Now, err)
	}
}

// When finishing a match changes today's balance because a prior correction is replaced while payments remain open,
// the form says the resulting balance and the reason before Finish is pressed.
func TestMatchFinishSaysResultingBalanceAndReasonBeforeFinish(t *testing.T) {
	app, api := household(t, checking())
	ctx := t.Context()
	today := app.Today()
	form, err := api.Form(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	draft := form.Draft
	draft.ID, draft.Name, draft.Type, draft.Currency = "bank", "Bank", domain.TypeChecking, "USD"
	draft.Start = &accounts.Start{Amount: usd(500_00), Now: true}
	if _, err := api.Add(ctx, draft); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Kernel.Do(ctx, kernel.Command{Name: "test.import", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "pay", AccountID: "bank", Date: today.AddDate(0, 0, -8), Payee: "Employer", Amount: usd(1_000_00), Source: domain.TxnSourceImported,
		}); err != nil {
			return err
		}
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "rent", AccountID: "bank", Date: today.AddDate(0, 0, -5), Payee: "Landlord", Amount: usd(-700_00), Source: domain.TxnSourceImported,
		})
	}}); err != nil {
		t.Fatal(err)
	}
	// webuitest does not wire accounts.Reactions(), so apply the -$300 balance correction for today's $500 balance.
	if _, err := api.SetBalance(ctx, "bank", accounts.BalanceUpdate{EntryID: "said500", Target: usd(500_00), Description: "Balance correction"}); err != nil {
		t.Fatal(err)
	}
	// User had said $600 (so -$200 correction); statement says $500 (disagrees with $600, matches Opening $500 with 2 open payments).
	if _, err := api.SetBalance(ctx, "bank", accounts.BalanceUpdate{EntryID: "bal600", Target: usd(600_00), Description: "Balance correction"}); err != nil {
		t.Fatal(err)
	}

	s := open(t, app, api, "/accounts?match=bank")
	enter(s, "Balance on that day", "500")
	s.Press("button", "Next")
	s.WaitFor("open-payments warning on step 2", has(s, "After this the account holds $800, because 2 payments are not on this statement."))
	s.Press("button", "Next")
	s.WaitFor("open-payments warning before Finish", has(s, "After this the account holds $800, because 2 payments are not on this statement."))
	s.Press("button", "Finish")
	s.WaitFor("drawer closed", closed(s))
	bal, err := api.Balance(ctx, "bank")
	if err != nil || bal.Now != usd(800_00) {
		t.Fatalf("balance after finish = %v (%v), want $800", bal.Now, err)
	}
	_ = kerneltest.All(t, app.Fixture, kernel.Transactions)
}

// Adding a statement correction without any earlier balance correction does not claim that the
// statement replaces one, and Finish anyway with an unticked payment attributes a replaced
// balance correction to the correction rather than to the unticked payment.
func TestMatchStepThreeGivesTrueReasonForBalanceChange(t *testing.T) {
	t.Run("no earlier correction on Add correction", func(t *testing.T) {
		app, api := household(t, checking())
		s := open(t, app, api, "/accounts?match=checking")
		// Everyday Checking starts at $2,431.18 with no balance corrections.
		enter(s, "Balance on that day", "2441.18")
		s.Press("button", "Next")
		s.WaitFor("step 2", has(s, "The statement has $10 more than CashFlux."))
		s.Press("button", "It does not add up")
		s.WaitFor("step 3", has(s, "Book $10 so that it matches."))
		if has(s, "replaces an earlier balance correction")() {
			t.Errorf("falsely claimed an earlier balance correction is replaced: %s", s.Text())
		}
	})

	t.Run("Finish anyway with unticked payment and earlier correction", func(t *testing.T) {
		app, api := household(t, checking())
		ctx := t.Context()
		today := app.Today()
		form, err := api.Form(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		draft := form.Draft
		draft.ID, draft.Name, draft.Type, draft.Currency = "bank", "Bank", domain.TypeChecking, "USD"
		draft.Start = &accounts.Start{Amount: usd(1_000_00), Now: true}
		if _, err := api.Add(ctx, draft); err != nil {
			t.Fatal(err)
		}
		if _, err := app.Kernel.Do(ctx, kernel.Command{Name: "test.import", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{
				ID: "in", AccountID: "bank", Date: today.AddDate(0, 0, -5), Payee: "Employer", Amount: usd(100_00), Cleared: true, Source: domain.TxnSourceImported,
			}); err != nil {
				return err
			}
			return kernel.Create(tx, kernel.Transactions, domain.Transaction{
				ID: "out", AccountID: "bank", Date: today.AddDate(0, 0, -2), Payee: "Hardware Store", Amount: usd(-40_00), Source: domain.TxnSourceImported,
			})
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := api.SetBalance(ctx, "bank", accounts.BalanceUpdate{EntryID: "said1000", Target: usd(1_000_00), Description: "Balance correction"}); err != nil {
			t.Fatal(err)
		}
		// Statement $1,040 disagrees with $1,000, so the -$60 correction is replaced. Hardware Store (-$40) is unticked.
		s := open(t, app, api, "/accounts?match=bank")
		enter(s, "Balance on that day", "1040")
		s.Press("button", "Next")
		s.WaitFor("step 2", has(s, "$60 still to explain."))
		s.Press("button", "It does not add up")
		s.WaitFor("step 3", has(s,
			"Keep a note that $60 is unexplained. After this the account holds $1,060, because this statement replaces an earlier balance correction.",
		))
		if has(s, "After this the account holds $1,060, because 1 payment is not on this statement.")() {
			t.Errorf("Finish anyway blamed the unticked payment for replacing a balance correction: %s", s.Text())
		}
	})
}
