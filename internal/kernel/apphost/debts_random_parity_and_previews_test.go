// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/carduse"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestRandomHouseholdsDebtParityAcrossDueWindowAndCommandPreviews(t *testing.T) {
	t.Parallel()
	seeds := []uint64{20261227, 42, 1337, 9001, 77777, 314159}
	for _, seed := range seeds {
		t.Run(fmt.Sprintf("seed_%d", seed), func(t *testing.T) {
			t.Logf("seed=%d", seed)
			rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
			runRandomDebtHousehold(t, seed, rng)
		})
	}
}

func runRandomDebtHousehold(t *testing.T, seed uint64, rng *rand.Rand) {
	t.Helper()

	// Pick a due day in mid-month (12..18) so dueDay-10..dueDay+10 stays mostly inside March
	// (and sometimes crosses into April if dueDay is later, testing both within-month and month boundaries).
	dueDay := 12 + rng.IntN(7)
	dueDate := time.Date(2026, 3, dueDay, 0, 0, 0, 0, time.UTC)
	now := dueDate.AddDate(0, 0, -10).Add(12 * time.Hour)

	eurRateStr := []string{"1.08", "1.10", "1.15", "1.20"}[rng.IntN(4)]
	eurRate, err := money.ParseRate(eurRateStr)
	if err != nil {
		t.Fatal(err)
	}
	aprHome := float64(4 + rng.IntN(5))
	aprEUR := float64(5 + rng.IntN(5))
	aprCard := float64(18 + rng.IntN(7))
	aprLOC := float64(9 + rng.IntN(6))
	escrowAmt := int64((200 + rng.IntN(3)*50) * 100)
	escrow := money.New(escrowAmt, "USD")
	homeMin := money.New(escrowAmt+int64((900+rng.IntN(4)*100)*100), "USD")
	eurMinAmt := int64((300 + rng.IntN(3)*100) * 100)
	eurMin := money.New(eurMinAmt, "EUR")
	eurBill, err := (currency.Rates{Base: "USD", Rates: map[string]money.Rate{"EUR": eurRate}}).Convert(eurMin, "USD")
	if err != nil {
		t.Fatal(err)
	}
	eurBillUSD := eurBill.Amount
	cashAmt := int64((15_000 + rng.IntN(10_000)) * 100)
	cardLimit := int64((1_000 + rng.IntN(3)*500) * 100)
	// Always put card over its limit (by $0.01 .. $250.00) to exercise carduse.Percent > 100%.
	cardOwed := cardLimit + int64(1+rng.IntN(250_00))
	locLimit := int64((5_000 + rng.IntN(3)*1_000) * 100)
	locOwed := int64((1_500 + rng.IntN(2_000)) * 100)
	// Include an unrated CHF account in half of seeds to test both rated and unrated households.
	withUnrated := rng.IntN(2) == 1

	accts := []domain.Account{
		{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
			OpeningBalance: money.New(cashAmt, "USD")},
		{ID: "sav", Name: "Savings", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD",
			OpeningBalance: money.New(5_000_00, "USD"), APY: 4.0},
		{ID: "home", Name: "Mortgage", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD",
			OpeningBalance: money.New(-180_000_00, "USD"), InterestRateAPR: &aprHome, MinPayment: homeMin, PaymentIncludes: &escrow, DueDayOfMonth: dueDay},
		{ID: "eur-loan", Name: "Euro Loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "EUR",
			OpeningBalance: money.New(-6_000_00, "EUR"), InterestRateAPR: &aprEUR, MinPayment: eurMin, DueDayOfMonth: dueDay},
		{ID: "card-over", Name: "Over Limit Visa", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
			OpeningBalance: money.New(-cardOwed, "USD"), CreditLimit: money.New(cardLimit, "USD"), InterestRateAPR: &aprCard, MinPayment: money.New(100_00, "USD"), DueDayOfMonth: dueDay},
		{ID: "loc", Name: "Credit Line", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeLineOfCredit, Currency: "USD",
			OpeningBalance: money.New(-locOwed, "USD"), CreditLimit: money.New(locLimit, "USD"), InterestRateAPR: &aprLOC, MinPayment: money.New(150_00, "USD"), DueDayOfMonth: dueDay},
		{ID: "arch-loan", Name: "Archived Loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
			OpeningBalance: money.New(-4_000_00, "USD"), InterestRateAPR: &aprHome, MinPayment: money.New(400_00, "USD"), DueDayOfMonth: dueDay, Archived: true},
	}
	if withUnrated {
		accts = append(accts, domain.Account{
			ID: "chf-loan", Name: "Swiss Loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "CHF",
			OpeningBalance: money.New(-2_000_00, "CHF"), InterestRateAPR: &aprEUR, MinPayment: money.New(200_00, "CHF"), DueDayOfMonth: dueDay,
		})
	}

	recs := []domain.Recurring{
		{ID: "bill-home", Label: "Mortgage Bill", Amount: money.New(-homeMin.Amount, "USD"), Cadence: domain.CadenceMonthly,
			NextDue: dueDate, AccountID: "chk", PaysAccountID: "home", CreatedAt: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)},
		{ID: "bill-eur", Label: "Euro Loan Bill", Amount: money.New(-eurBillUSD, "USD"), Cadence: domain.CadenceMonthly,
			NextDue: dueDate, AccountID: "chk", PaysAccountID: "eur-loan", CreatedAt: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)},
		{ID: "bill-arch", Label: "Archived Loan Bill", Amount: money.New(-400_00, "USD"), Cadence: domain.CadenceMonthly,
			NextDue: dueDate, AccountID: "chk", PaysAccountID: "arch-loan", Autopost: true, CreatedAt: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)},
	}

	cats := []domain.Category{
		{ID: "cat-food", Name: "Food", Kind: domain.KindExpense},
		{ID: "cat-fun", Name: "Fun", Kind: domain.KindExpense},
	}
	bdgs := []domain.Budget{
		{ID: "b-food", Name: "Food", CategoryIDs: []string{"cat-food"}, Period: domain.PeriodMonthly, Limit: money.New(500_00, "USD")},
		{ID: "b-fun", Name: "Fun", CategoryIDs: []string{"cat-fun"}, Period: domain.PeriodMonthly, Limit: money.New(400_00, "USD")},
	}
	txns := []domain.Transaction{
		{ID: "t-food-over", AccountID: "chk", CategoryID: "cat-food", Amount: money.New(-650_00, "USD"), Date: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), Desc: "Groceries"},
		// Prior-month payments on standalone debts (card-over, loc) so repay.Behind tracks their overdue minimums.
		{ID: "t-feb-card-out", AccountID: "chk", TransferAccountID: "card-over", TransferGroupID: "g-feb-card", Amount: money.New(-100_00, "USD"), Date: time.Date(2026, 2, dueDay, 0, 0, 0, 0, time.UTC), Desc: "Card payment"},
		{ID: "t-feb-card-in", AccountID: "card-over", TransferAccountID: "chk", TransferGroupID: "g-feb-card", Amount: money.New(100_00, "USD"), Date: time.Date(2026, 2, dueDay, 0, 0, 0, 0, time.UTC), Desc: "Card payment"},
		{ID: "t-feb-loc-out", AccountID: "chk", TransferAccountID: "loc", TransferGroupID: "g-feb-loc", Amount: money.New(-150_00, "USD"), Date: time.Date(2026, 2, dueDay, 0, 0, 0, 0, time.UTC), Desc: "LOC payment"},
		{ID: "t-feb-loc-in", AccountID: "loc", TransferAccountID: "chk", TransferGroupID: "g-feb-loc", Amount: money.New(150_00, "USD"), Date: time.Date(2026, 2, dueDay, 0, 0, 0, 0, time.UTC), Desc: "LOC payment"},
	}
	// Adjust opening balances of chk, card-over, loc so stated balances on Mar 1 equal cashAmt, -cardOwed, -locOwed.
	accts[0].OpeningBalance.Amount += 250_00
	accts[4].OpeningBalance.Amount -= 100_00
	accts[5].OpeningBalance.Amount -= 150_00
	if withUnrated {
		recs = append(recs, domain.Recurring{
			ID: "bill-chf", Label: "Swiss Loan Bill", Amount: money.New(-200_00, "CHF"), Cadence: domain.CadenceMonthly,
			NextDue: dueDate, AccountID: "chk", PaysAccountID: "chf-loan", CreatedAt: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
		})
	}

	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app.SetClock(func() time.Time { return now })
	if err := app.Store().Load(store.Dataset{
		Settings: store.Settings{
			BaseCurrency: "USD",
			FXRates:      map[string]money.Rate{"EUR": eurRate},
		},
		Accounts:     accts,
		Transactions: txns,
		Recurring:    recs,
		Categories:   cats,
		Budgets:      bdgs,
	}); err != nil {
		t.Fatal(err)
	}
	h, err := New(app, Options{})
	if err != nil {
		t.Fatal(err)
	}

	// Add debt-payoff goals for the active USD mortgage, EUR loan, and archived loan.
	tgtHome := money.New(15_000_00, "USD")
	if _, err := h.Goals.Add(t.Context(), goals.Draft{
		ID: "g-home", Name: "Pay down Mortgage", Measure: goals.Money, Currency: "USD", Target: &tgtHome,
		Day: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), AccountID: "home",
	}); err != nil {
		t.Fatal(err)
	}
	tgtEUR := money.New(6_000_00, "USD")
	if _, err := h.Goals.Add(t.Context(), goals.Draft{
		ID: "g-eur", Name: "Pay off Euro Loan", Measure: goals.Money, Currency: "USD", Target: &tgtEUR,
		Day: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), AccountID: "eur-loan",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.archGoalAndEarmarks", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Goals, domain.Goal{
			ID: "g-arch", Name: "Pay off Archived Loan", AccountID: "arch-loan", TargetAmount: money.New(4_000_00, "USD"),
			TargetDate: time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC), CreatedAt: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
		}); err != nil {
			return err
		}
		arrHome := homeMin
		if err := kernel.Put(tx, kernel.Earmarks, domain.Earmark{
			ID: "em-home", DestinationKind: domain.EarmarkKindDebt, DestinationID: "home",
			FromID: "chk", Currency: "USD", Amount: homeMin, Arrives: &arrHome, CreatedAt: now,
		}); err != nil {
			return err
		}
		arrEUR := eurMin
		if err := kernel.Put(tx, kernel.Earmarks, domain.Earmark{
			ID: "em-eur", DestinationKind: domain.EarmarkKindDebt, DestinationID: "eur-loan",
			FromID: "chk", Currency: "USD", Amount: money.New(eurBillUSD, "USD"), Arrives: &arrEUR, CreatedAt: now,
		}); err != nil {
			return err
		}
		arrArch := money.New(400_00, "USD")
		return kernel.Put(tx, kernel.Earmarks, domain.Earmark{
			ID: "em-arch", DestinationKind: domain.EarmarkKindDebt, DestinationID: "arch-loan",
			FromID: "chk", Currency: "USD", Amount: money.New(400_00, "USD"), Arrives: &arrArch, CreatedAt: now,
		})
	}}); err != nil {
		t.Fatal(err)
	}

	// =========================================================================
	// PART 1: Walk every day from dueDay-10 to dueDay+10 with NO saved changes.
	// =========================================================================
	var marchLeft *money.Money
	var marchDebtSum int64
	for offset := -10; offset <= 10; offset++ {
		now = dueDate.AddDate(0, 0, offset).Add(12 * time.Hour)

		home, err := h.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatalf("seed=%d offset=%d Dashboard.Page: %v", seed, offset, err)
		}
		alloc, err := h.Allocation.Plan(t.Context(), allocation.Ask{})
		if err != nil {
			t.Fatalf("seed=%d offset=%d Allocation.Plan: %v", seed, offset, err)
		}
		plan, err := h.Planning.Purchase(t.Context(), planning.PurchaseTry{})
		if err != nil {
			t.Fatalf("seed=%d offset=%d Planning.Purchase: %v", seed, offset, err)
		}
		said, err := h.Assistant.Answer(t.Context(), "what can we spend")
		if err != nil {
			t.Fatalf("seed=%d offset=%d Assistant.Answer: %v", seed, offset, err)
		}

		spend := home.Spendable
		// Planning.Purchase.Free must equal Home.Spendable.Left (amount and missing currencies).
		if plan.Free.Amount != spend.Left.Amount || !slices.Equal(plan.Free.Missing, spend.Left.Missing) {
			t.Errorf("seed=%d offset=%d (%s): Home.Left=%+v != Planning.Free=%+v",
				seed, offset, now.Format(time.DateOnly), spend.Left, plan.Free)
		}
		// Allocate must agree with Home.Spendable.
		if kind, short := missingFor[spend.State]; short {
			if alloc.Short == nil || *alloc.Short != (allocation.Short{Kind: kind, Amount: spend.Lacking}) || !alloc.Spendable.IsZero() {
				t.Errorf("seed=%d offset=%d: Home short (%s, %v), Allocate=(Short=%v, Spendable=%v)",
					seed, offset, spend.State, spend.Lacking, alloc.Short, alloc.Spendable)
			}
		} else if alloc.Short != nil || alloc.Spendable != spend.Left.Amount {
			t.Errorf("seed=%d offset=%d: Home.Left=%v, Allocate=(Spendable=%v, Short=%v)",
				seed, offset, spend.Left.Amount, alloc.Spendable, alloc.Short)
		}
		// Assistant must agree with Home.Spendable.
		if len(said) == 0 {
			t.Fatalf("seed=%d offset=%d: Assistant returned no facts", seed, offset)
		}
		says := said[0]
		if says.Kind == assistant.SaySpendable && says.Amount != spend.Left.Amount ||
			says.Kind == assistant.SayShort && says.Amount != spend.Lacking ||
			(says.Kind == assistant.SaySpendable) != slices.Contains([]dashboard.SpendState{dashboard.Fine, dashboard.Spent, dashboard.KeepShort}, spend.State) {
			t.Errorf("seed=%d offset=%d: Home=(%s, left=%v, lacking=%v), Assistant=%+v",
				seed, offset, spend.State, spend.Left.Amount, spend.Lacking, says)
		}
		// Waiting transfers equal to the bills (both USD mortgage and cross-currency EUR loan)
		// and the archived loan's waiting transfer must leave Planned == 0 on every day (before and after due).
		if spend.Planned.Amount.Amount != 0 {
			t.Errorf("seed=%d offset=%d: waiting transfers double-counted with debt bills: Planned=%v (Late=%v Bills=%v)",
				seed, offset, spend.Planned.Amount, spend.Late.Amount, spend.Bills.Amount)
		}
		// Missing currencies must include CHF iff withUnrated is true (never from archived accounts).
		if withUnrated && !slices.Contains(spend.Left.Missing, "CHF") {
			t.Errorf("seed=%d offset=%d: expected CHF in Left.Missing, got %v", seed, offset, spend.Left.Missing)
		}
		if !withUnrated && len(spend.Left.Missing) != 0 {
			t.Errorf("seed=%d offset=%d: unexpected missing rates %v", seed, offset, spend.Left.Missing)
		}
		// Within March (same calendar month, no saved change), crossing dueDate from upcoming to overdue
		// must NOT change Left or Late+Bills+Goals+Planned (every debt payment counted exactly once).
		if now.Month() == time.March {
			debtSum := spend.Late.Amount.Amount + spend.Bills.Amount.Amount + spend.Goals.Amount.Amount + spend.Planned.Amount.Amount
			if marchLeft == nil {
				v := spend.Left.Amount
				marchLeft = &v
				marchDebtSum = debtSum
			} else if spend.Left.Amount != *marchLeft || debtSum != marchDebtSum {
				t.Errorf("seed=%d offset=%d (%s): Spendable shifted across due date with no saved change: day-10=(Left=%v sum=%d) vs now=(Left=%v sum=%d Late=%v Bills=%v Goals=%v Planned=%v)",
					seed, offset, now.Format(time.DateOnly), *marchLeft, marchDebtSum, spend.Left.Amount, debtSum,
					spend.Late.Amount, spend.Bills.Amount, spend.Goals.Amount, spend.Planned.Amount)
			}
		}
	}

	// Verify card utilization agrees across Credit, Accounts, and carduse.Percent (including >100% card and credit line).
	cp, err := h.Credit.Page(t.Context(), credit.View{})
	if err != nil {
		t.Fatal(err)
	}
	adCard, err := h.Accounts.Details(t.Context(), "card-over", 30)
	if err != nil {
		t.Fatal(err)
	}
	wantCardPct, _, err := carduse.Percent(cardOwed, cardLimit)
	if err != nil {
		t.Fatal(err)
	}
	if adCard.LimitUsed == nil || *adCard.LimitUsed != wantCardPct || cp.Cards[0].Percent != wantCardPct || wantCardPct <= 100 {
		t.Errorf("seed=%d over-limit card util mismatch: Credit=%d%% Accounts=%v carduse=%d%%", seed, cp.Cards[0].Percent, adCard.LimitUsed, wantCardPct)
	}
	adLOC, err := h.Accounts.Details(t.Context(), "loc", 30)
	if err != nil {
		t.Fatal(err)
	}
	wantLOCPct, _, err := carduse.Percent(locOwed, locLimit)
	if err != nil {
		t.Fatal(err)
	}
	if adLOC.LimitUsed == nil || *adLOC.LimitUsed != wantLOCPct {
		t.Errorf("seed=%d credit line util mismatch: Accounts=%v carduse=%d%%", seed, adLOC.LimitUsed, wantLOCPct)
	}

	// =========================================================================
	// PART 2: Every command preview equals what the command then does.
	// =========================================================================
	now = time.Date(2026, 4, 2, 12, 0, 0, 0, time.UTC)

	// (a) PreviewTransfer == Transfer (on mortgage with interest & escrow, and cross-currency EUR loan).
	for _, tr := range []accounts.Transfer{
		{ID: "tr-home-mar", FromAccountID: "chk", ToAccountID: "home", Amount: homeMin, Day: time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)},
		{ID: "tr-home-apr", FromAccountID: "chk", ToAccountID: "home", Amount: homeMin, Day: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)},
		{ID: "tr-eur", FromAccountID: "chk", ToAccountID: "eur-loan", Amount: money.New(eurBillUSD, "USD"), Day: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)},
	} {
		prev, err := h.Accounts.PreviewTransfer(t.Context(), tr)
		if err != nil {
			t.Fatalf("seed=%d PreviewTransfer(%s): %v", seed, tr.ID, err)
		}
		if _, err := h.Accounts.Transfer(t.Context(), tr); err != nil {
			t.Fatalf("seed=%d Transfer(%s): %v", seed, tr.ID, err)
		}
		fromBal, err := h.Accounts.Balance(t.Context(), tr.FromAccountID)
		if err != nil {
			t.Fatal(err)
		}
		toBal, err := h.Accounts.Balance(t.Context(), tr.ToAccountID)
		if err != nil {
			t.Fatal(err)
		}
		if prev.From.After != fromBal.Now || prev.To.After != toBal.Now {
			t.Errorf("seed=%d PreviewTransfer(%s) != actual: From preview=%v actual=%v, To preview=%v actual=%v",
				seed, tr.ID, prev.From.After, fromBal.Now, prev.To.After, toBal.Now)
		}
	}

	// (b) Duplicates.Compare == Duplicates.Merge on the two mortgage payments (Mar 31 & Apr 1).
	dp, err := h.Duplicates.Page(t.Context(), duplicates.View{})
	if err != nil {
		t.Fatal(err)
	}
	var dupGroup duplicates.Group
	for _, g := range append(dp.Likely, dp.Unclear...) {
		if g.Account == "Mortgage" || g.Account == "Checking" {
			dupGroup = g
			break
		}
	}
	if len(dupGroup.Entries) < 2 {
		t.Fatalf("seed=%d expected duplicate mortgage transfer group", seed)
	}
	cmpRes, err := h.Duplicates.Compare(t.Context(), dupGroup.Entries[0].TransactionID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Duplicates.Merge(t.Context(), duplicates.Merge{Group: cmpRes.Entries, TickedIDs: cmpRes.Ticked}); err != nil {
		t.Fatal(err)
	}
	for _, ef := range cmpRes.Effects {
		bal, err := h.Accounts.Balance(t.Context(), ef.AccountID)
		if err != nil {
			t.Fatal(err)
		}
		actual := bal.Now
		if ef.Case == duplicates.Owes {
			actual, err = actual.NegChecked()
			if err != nil {
				t.Fatal(err)
			}
		}
		if ef.After != actual {
			t.Errorf("seed=%d Duplicates.Compare(%s) After=%v != actual=%v", seed, ef.AccountID, ef.After, actual)
		}
	}

	// (c) Loans.PreviewTerms == Loans.SetTerms (rate correction on mortgage with booked March interest).
	loanBefore, err := h.Loans.Page(t.Context(), loans.View{AccountID: "home"})
	if err != nil {
		t.Fatal(err)
	}
	lForm, err := h.Loans.Form(t.Context(), "home")
	if err != nil {
		t.Fatal(err)
	}
	newRate, err := money.Percent(aprHome + 1)
	if err != nil {
		t.Fatal(err)
	}
	terms := loans.Terms{
		AccountID: "home", Rate: &newRate, RateKind: loans.RateWasWrong,
		Payment: lForm.Payment, Includes: lForm.Includes, DueDay: lForm.DueDay,
	}
	tPrev, err := h.Loans.PreviewTerms(t.Context(), terms)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Loans.SetTerms(t.Context(), loans.Edit{Terms: terms, Stamp: lForm.Stamp}); err != nil {
		t.Fatal(err)
	}
	loanAfter, err := h.Loans.Page(t.Context(), loans.View{AccountID: "home"})
	if err != nil {
		t.Fatal(err)
	}
	actualOwedDiff := loanAfter.Loan.Owed.Amount - loanBefore.Loan.Owed.Amount
	if tPrev.OwedChange.Amount != actualOwedDiff {
		t.Errorf("seed=%d Loans.PreviewTerms OwedChange=%v != actual diff=%d (before=%v after=%v)",
			seed, tPrev.OwedChange, actualOwedDiff, *loanBefore.Loan.Owed, *loanAfter.Loan.Owed)
	}

	// (d) Allocation.Plan preview == Allocation.Share result.
	// Use Savings (which holds USD cash without the unrated CHF bill) when Checking has an unrated bill;
	// also verify Checking with an unrated bill refuses Share just as Plan.CanShare predicts.
	shareAmt := money.New(500_00, "USD")
	if withUnrated {
		chkPlan, err := h.Allocation.Plan(t.Context(), allocation.Ask{FromAccountID: "chk", Amount: &shareAmt})
		if err != nil {
			t.Fatal(err)
		}
		if chkPlan.CanShare {
			t.Errorf("seed=%d expected Checking with unrated CHF bill to report CanShare=false", seed)
		}
		if _, err := h.Allocation.Share(t.Context(), allocation.Share{
			ID: fmt.Sprintf("share-chk-%d", seed), Ask: allocation.Ask{FromAccountID: "chk", Amount: &shareAmt}, Stamp: chkPlan.Stamp,
		}); err == nil {
			t.Errorf("seed=%d Allocation.Share succeeded despite Plan.CanShare=false", seed)
		}
	}
	sourceID := "chk"
	if withUnrated {
		sourceID = "sav"
	}
	shareAsk := allocation.Ask{FromAccountID: sourceID, Amount: &shareAmt}
	aPlan, err := h.Allocation.Plan(t.Context(), shareAsk)
	if err != nil {
		t.Fatal(err)
	}
	if !aPlan.CanShare {
		t.Fatalf("seed=%d expected CanShare=true on %s, got plan=%+v", seed, sourceID, aPlan)
	}
	if _, err := h.Allocation.Share(t.Context(), allocation.Share{
		ID: fmt.Sprintf("share-%d", seed), Ask: shareAsk, Stamp: aPlan.Stamp,
	}); err != nil {
		t.Fatal(err)
	}
	afterShare, err := h.Allocation.Plan(t.Context(), allocation.Ask{})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range aPlan.Places {
		if p.Gets == nil || !p.Gets.IsPositive() || p.Does != allocation.Transfer {
			continue
		}
		found := false
		for _, w := range afterShare.Waiting {
			if w.AccountID == p.RecordID && w.Amount == *p.Gets {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("seed=%d Allocation.Share did not record previewed waiting transfer for %s (%v): waiting=%+v",
				seed, p.RecordID, *p.Gets, afterShare.Waiting)
		}
	}

	// (e) Budgets.CoverOffer preview == Budgets.Cover result.
	marchStart := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	marchEnd := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
	marchDay := time.Date(2026, 3, 20, 0, 0, 0, 0, time.UTC)
	bpBefore, err := h.Budgets.Page(t.Context(), budgets.View{From: marchStart, To: marchEnd})
	if err != nil {
		t.Fatal(err)
	}
	beforeByID := map[string]budgets.Line{}
	for _, b := range bpBefore.Budgets {
		beforeByID[b.ID] = b
	}
	offer, err := h.Budgets.CoverOffer(t.Context(), budgets.CoverAsk{Day: marchDay})
	if err != nil {
		t.Fatal(err)
	}
	if len(offer.Moves) == 0 {
		t.Fatalf("seed=%d expected CoverOffer moves for overspent Food budget", seed)
	}
	if _, err := h.Budgets.Cover(t.Context(), budgets.Cover{Day: marchDay, Moves: offer.Moves}); err != nil {
		t.Fatal(err)
	}
	bpAfter, err := h.Budgets.Page(t.Context(), budgets.View{From: marchStart, To: marchEnd})
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range offer.Sources {
		if !src.Chosen {
			continue
		}
		for _, b := range bpAfter.Budgets {
			if b.ID == src.ID {
				gave := beforeByID[src.ID].Limit.Amount - b.Limit.Amount
				freeDrop := beforeByID[src.ID].Free.Amount - b.Free.Amount
				if gave != src.Gives.Amount || freeDrop != src.Gives.Amount {
					t.Errorf("seed=%d Budgets.CoverOffer source %s previewed Gives=%v, actual limit drop=%d free drop=%d",
						seed, src.ID, src.Gives, gave, freeDrop)
				}
			}
		}
	}
	for _, b := range bpAfter.Budgets {
		if b.ID == "b-food" {
			got := b.Limit.Amount - beforeByID["b-food"].Limit.Amount
			if got != offer.Total.Amount.Amount {
				t.Errorf("seed=%d Budgets.CoverOffer Total=%v != Food limit gain=%d", seed, offer.Total.Amount, got)
			}
			if offer.Short.Amount.Amount == 0 && b.Left.IsNegative() {
				t.Errorf("seed=%d Budgets.CoverOffer had Short=0 but Food still negative Left=%v", seed, b.Left)
			}
		}
	}
}
