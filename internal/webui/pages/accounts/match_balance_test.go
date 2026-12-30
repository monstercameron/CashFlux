// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/repay"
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

	// Untick Employer (+$1,000): Step 2 shows what is still to explain without claiming a balance
	// that only holds if the person chooses Add correction on Step 3.
	s.User.Click(s.QueryAll(`#ticks [role="option"]`)[0])
	s.WaitFor("difference on step 2", has(s, "$1,000 still to explain. The statement has more than you ticked."))
	if has(s, "After this")() {
		t.Errorf("step 2 claimed a resulting balance before a Step 3 choice was made: %s", s.Text())
	}

	// Step 3 states the resulting balance under Add correction only, not under Finish anyway.
	s.Press("button", "It does not add up")
	s.WaitFor("step 3 correction warning", has(s,
		"Adds a correction of $1,000, so that it matches. After this the account holds $1,500, because 1 transaction is not on this statement.",
		"Keep a note that $1,000 is unexplained.",
	))
	if has(s, "Keep a note that $1,000 is unexplained. After this")() {
		t.Errorf("Finish anyway claimed a balance change when balance stays $500: %s", s.Text())
	}

	// Go back, re-tick Employer, go to Step 3, and finish: balance stays $500.
	s.Press("button", "Back")
	s.WaitFor("back on step 2", has(s, "$1,000 still to explain."))
	for _, opt := range s.QueryAll(`#ticks [role="option"]`) {
		if has := opt.Text(); len(has) >= 8 && has[:8] == "Employer" {
			s.User.Click(opt)
			break
		}
	}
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
	s.WaitFor("open-payments warning on step 2", has(s, "After this the account holds $800, because 2 transactions are not on this statement."))
	s.Press("button", "Next")
	s.WaitFor("open-payments warning before Finish", has(s, "After this the account holds $800, because 2 transactions are not on this statement."))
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
		s.WaitFor("step 3", has(s, "Adds a correction of $10, so that it matches."))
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
		if has(s, "After this the account holds $1,060, because 1 transaction is not on this statement.")() {
			t.Errorf("Finish anyway blamed the unticked payment for replacing a balance correction: %s", s.Text())
		}
	})
}

// When booking a statement correction on an earlier day of a loan recalculates later booked
// interest, Step 3 warns how many later months change and what you owe today before Add correction
// is pressed.
func TestMatchAddCorrectionWarnsWhenLoanInterestChanges(t *testing.T) {
	jan1 := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	feb10 := time.Date(2026, time.February, 10, 0, 0, 0, 0, time.UTC)
	mar10 := time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC)
	apr15 := time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC)

	app, api := household(t, checking())
	ctx := t.Context()
	app.Clock.Set(jan1)
	form, err := api.Form(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	rate6 := 6.0
	ld := form.Draft
	ld.ID, ld.Name, ld.Type, ld.Currency = "loan", "Car Loan", domain.TypeLoan, "USD"
	ld.Start = &accounts.Start{Amount: usd(10_000_00), Owed: true}
	ld.APR, ld.MinPayment, ld.DueDay = &rate6, usd(400_00), 10
	if _, err := api.Add(ctx, ld); err != nil {
		t.Fatal(err)
	}
	app.Clock.Set(apr15)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "pmt-feb-from", AccountID: "checking", Date: feb10, Payee: "Car Loan", Amount: usd(-400_00), Cleared: true, TransferAccountID: "loan", TransferGroupID: "g-feb"},
		domain.Transaction{ID: "pmt-feb", AccountID: "loan", Date: feb10, Payee: "Payment", Amount: usd(400_00), Cleared: true, TransferAccountID: "checking", TransferGroupID: "g-feb"},
		domain.Transaction{ID: repay.ShareID(repay.InterestPrefix, "loan", feb10), AccountID: "loan", Date: feb10, Desc: "Interest", Amount: usd(-100_00), Cleared: true},
		domain.Transaction{ID: "pmt-mar-from", AccountID: "checking", Date: mar10, Payee: "Car Loan", Amount: usd(-400_00), TransferAccountID: "loan", TransferGroupID: "g-mar"},
		domain.Transaction{ID: "pmt-mar", AccountID: "loan", Date: mar10, Payee: "Payment", Amount: usd(400_00), TransferAccountID: "checking", TransferGroupID: "g-mar"},
		domain.Transaction{ID: repay.ShareID(repay.InterestPrefix, "loan", mar10), AccountID: "loan", Date: mar10, Desc: "Interest", Amount: usd(-48_50)},
	)

	s := open(t, app, api, "/accounts?match=loan")
	enter(s, "Last day", "2026-02-25")
	enter(s, "Balance on that day", "9500")
	s.Press("button", "Next")
	s.WaitFor("step 2", has(s, "On the statement you owe $200 less than in CashFlux."))
	s.Press("button", "It does not add up")
	s.WaitFor("step 3 interest warning", has(s,
		"Adds a correction: you owe $200 less. The interest of 1 later month changes too, so today you owe $9,147.50.",
	))
}

// A card in credit (in your favor) never says "You owe less" or "You owe more" when nobody owes anything.
func TestCardInCreditSaysInYourFavorWhenMatchingAndUpdating(t *testing.T) {
	t.Run("matching with statement in your favor (more than ticked)", func(t *testing.T) {
		c := card("visa", "Visa", 0)
		app, api := household(t, c)
		spend(t, app, "Refund", "visa", 50_00, 10)
		s := open(t, app, api, "/accounts?match=visa")
		enter(s, "Balance on that day", "50")
		s.Find("radio", "In your favor").Click()
		s.Press("button", "Next")
		s.WaitFor("step 2 in favor", has(s, "$50 still to explain. You have more in your favor on the statement than you ticked."))
		if has(s, "You owe")() {
			t.Errorf("card in credit claimed user owes money: %s", s.Text())
		}
		s.Press("button", "It does not add up")
		s.WaitFor("step 3 in favor", has(s, "On the statement you have $50 more in your favor than you ticked."))
	})

	t.Run("matching with statement having less in your favor than ticked", func(t *testing.T) {
		c := card("visa", "Visa", -50_00)
		app, api := household(t, c)
		spend(t, app, "Purchase", "visa", -30_00, 10)
		s := open(t, app, api, "/accounts?match=visa")
		enter(s, "Balance on that day", "20")
		s.Find("radio", "In your favor").Click()
		s.Press("button", "Next")
		s.WaitFor("step 2 less in favor", has(s, "$30 still to explain. You have less in your favor on the statement than you ticked."))
		if has(s, "You owe")() {
			t.Errorf("card in credit claimed user owes money: %s", s.Text())
		}
		s.Press("button", "It does not add up")
		s.WaitFor("step 3 less in favor", has(s, "On the statement you have $30 less in your favor than you ticked."))
	})

	t.Run("matching bare with statement in your favor", func(t *testing.T) {
		c := card("visa", "Visa", 0)
		app, api := household(t, c)
		s := open(t, app, api, "/accounts?match=visa")
		enter(s, "Balance on that day", "50")
		s.Find("radio", "In your favor").Click()
		s.Press("button", "Next")
		s.WaitFor("bare in favor", has(s, "On the statement you have $50 more in your favor than in CashFlux."))
		if has(s, "you owe")() {
			t.Errorf("card in credit bare claimed user owes money: %s", s.Text())
		}
	})

	t.Run("updating balance of a card in credit", func(t *testing.T) {
		c := card("visa", "Visa", -50_00)
		app, api := household(t, c)
		s := open(t, app, api, "/accounts?confirm=visa")
		enter(s, "Balance of Visa", "80")
		s.WaitFor("preview more in favor", has(s, "You have $30 more in your favor than CashFlux had. It adds a correction."))
		enter(s, "Balance of Visa", "20")
		s.WaitFor("preview less in favor", has(s, "You have $30 less in your favor than CashFlux had. It adds a correction."))
	})
}

// Updating a card that stood in your favor on an earlier day says so instead of quoting a bare amount.
func TestCardInCreditUpdateOnEarlierDaySaysInYourFavor(t *testing.T) {
	c := card("visa", "Visa", -200_00)
	app, api := household(t, c)
	s := open(t, app, api, "/accounts?confirm=visa")
	s.Field("Day").Change("2026-03-10")
	enter(s, "Balance of Visa", "150")
	s.WaitFor("preview earlier in favor", has(s,
		"In CashFlux you had $200 in your favor on Mar 10.",
		"You have $50 less in your favor than CashFlux had. It adds a correction.",
	))
}

// A credit card paid in full ($0 opening to $0 statement) offers "Tick all" and warns when
// offsetting transactions on or before the statement day have not been ticked yet.
func TestMatchPaidInFullCardOffersTickAllAndNotesUntickedRows(t *testing.T) {
	c := card("paid", "Family Card", 0)
	app, api := household(t, c)
	spend(t, app, "Groceries", "paid", -240_00, 4)
	spend(t, app, "Gas", "paid", -60_00, 6)
	spend(t, app, "Payment", "paid", 300_00, 10)

	s := open(t, app, api, "/accounts?match=paid")
	enter(s, "Balance on that day", "0")
	s.Press("button", "Next")
	s.WaitFor("step 2 matches", has(s, "Family Card matches the statement of"))
	if !has(s, "Tick all 3: that makes it match")() {
		t.Errorf("Step 2 hid Tick all 3 on a $0-to-$0 paid-in-full card: %s", s.Text())
	}
	const reminder = "3 transactions up to this day are not ticked yet. If they are on the statement, tick them before you finish."
	if !has(s, reminder)() {
		t.Errorf("Step 2 did not remind about 3 unticked transactions: %s", s.Text())
	}

	s.Press("button", "Next")
	s.WaitFor("step 3", has(s, "Finish"))
	if !has(s, reminder)() {
		t.Errorf("Step 3 did not remind about 3 unticked transactions before Finish: %s", s.Text())
	}

	s.Press("button", "Back")
	s.WaitFor("back on step 2", has(s, "Tick all 3: that makes it match"))
	s.Press("button", "Tick all 3: that makes it match")
	s.WaitFor("unticked reminder gone", func() bool { return !has(s, reminder)() })
	s.Press("button", "Next")
	s.Press("button", "Finish")
	s.WaitFor("drawer closed", closed(s))
	for _, row := range kerneltest.All(t, app.Fixture, kernel.Transactions) {
		if row.AccountID == "paid" && !row.Cleared {
			t.Errorf("transaction %q stayed uncleared after Tick all + Finish", row.Payee)
		}
	}
}

// Match with a statement starts on the side the debt stands on now ("In your favor" when in credit,
// "You owe" when owing or at zero), matching Update balance.
func TestMatchStartsOnCurrentSideOfDebt(t *testing.T) {
	for _, tc := range []struct {
		name string
		owed int64
		want string
	}{
		{"owed", 500_00, "You owe"},
		{"zero", 0, "You owe"},
		{"in credit", -200_00, "In your favor"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, api := household(t, card("visa", "Visa", tc.owed))
			s := open(t, app, api, "/accounts?match=visa")
			s.WaitFor("statement form", has(s, "Balance on that day"))
			if !s.Find("radio", tc.want).Checked() {
				t.Errorf("with owed=%d, %q was not selected initially", tc.owed, tc.want)
			}
		})
	}
}

// "How the balance adds up" in Match with a statement words Before and After on a debt instead of
// showing a raw minus sign or an unqualified in-credit balance.
func TestStatementSumsSayDebtBalancesInWords(t *testing.T) {
	for _, tc := range []struct {
		name       string
		owed       int64
		txn        int64
		wantBefore string
		wantAfter  string
	}{
		{"owed to owed", 500_00, -100_00, "You owe $500.00", "You owe $600.00"},
		{"owed to credit", 100_00, 300_00, "You owe $100.00", "$200.00 in your favor"},
		{"credit to owed", -200_00, -350_00, "$200.00 in your favor", "You owe $150.00"},
		{"credit to zero", -100_00, -100_00, "$100.00 in your favor", "$0.00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, api := household(t, card("visa", "Visa", tc.owed))
			spend(t, app, "entry", "visa", tc.txn, 10)
			s := open(t, app, api, "/accounts?match=visa")
			enter(s, "Balance on that day", "0")
			s.Press("button", "Next")
			s.WaitFor("sums", has(s, "How the balance adds up"))
			s.User.Click(s.QueryAll(`#sums summary`)[0])
			sums := s.QueryAll(`[id="sums"]`)[0].Text()
			if !strings.Contains(sums, "Before"+tc.wantBefore) || !strings.Contains(sums, "After"+tc.wantAfter) {
				t.Errorf("sums = %q, want Before=%q and After=%q", sums, tc.wantBefore, tc.wantAfter)
			}
		})
	}
}

// Step 3 "Add correction" on a debt explains which way the correction moves the debt in words
// rather than saying "Adds a correction of −$200, so that it matches.".
func TestMatchStepThreeDebtCorrectionSaysWordsNotMinus(t *testing.T) {
	for _, tc := range []struct {
		name      string
		owed      int64
		statement string
		way       string
		want      string
	}{
		{"owe more", 500_00, "700", "You owe", "Adds a correction: you owe $200 more."},
		{"owe less", 500_00, "300", "You owe", "Adds a correction: you owe $200 less."},
		{"more in favor", -100_00, "250", "In your favor", "Adds a correction: $150 more in your favor."},
		{"less in favor", -250_00, "100", "In your favor", "Adds a correction: $150 less in your favor."},
		{"owed to credit", 100_00, "50", "In your favor", "Adds a correction: $150 more in your favor."},
		{"credit to owed", -50_00, "100", "You owe", "Adds a correction: you owe $150 more."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, api := household(t, card("visa", "Visa", tc.owed))
			s := open(t, app, api, "/accounts?match=visa")
			enter(s, "Balance on that day", tc.statement)
			s.Find("radio", tc.way).Click()
			s.Press("button", "Next")
			s.WaitFor("step 2", has(s, "It does not add up"))
			s.Press("button", "It does not add up")
			s.WaitFor("step 3", has(s, "Add correction"))
			if !has(s, tc.want)() {
				t.Errorf("step 3 = %q, want %q", s.Text(), tc.want)
			}
			if has(s, "Book −")() {
				t.Errorf("step 3 showed a minus sign: %q", s.Text())
			}
		})
	}
}
