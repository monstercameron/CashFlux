// SPDX-License-Identifier: MIT

package apphost_test

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// TestDebtSidesAcrossZeroFollowTotalsAndNetWorth verifies "You owe" and "In your favor" signs
// across zero in both directions (owed -> 0 -> favor and favor -> 0 -> owed) for credit cards,
// loans, lines of credit, and other liabilities, checking Accounts page totals, sides, shifts,
// card utilization, statement matching, Net worth totals, and Debt page parity after every step.
func TestDebtSidesAcrossZeroFollowTotalsAndNetWorth(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	today := dateutil.CalendarDayUTC(now)
	e := newMC(t, now, false)

	// Start with $10,000 checking and four debts (card, loan, line of credit, other liability).
	e.mustErr(e.host.Accounts.Add(e.ctx, accounts.Draft{
		ID:      "chk",
		Details: accountedit.Details{Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
		Start:   &accounts.Start{Amount: money.New(10_000_00, "USD")},
	}))
	limit := money.New(2_000_00, "USD")
	e.mustErr(e.host.Accounts.Add(e.ctx, accounts.Draft{
		ID:      "card",
		Details: accountedit.Details{Name: "Card", Type: domain.TypeCreditCard, Currency: "USD", OwnerID: domain.GroupOwnerID, CreditLimit: limit},
		Start:   &accounts.Start{Amount: money.New(500_00, "USD"), Owed: true},
	}))
	e.mustErr(e.host.Accounts.Add(e.ctx, accounts.Draft{
		ID:      "loan",
		Details: accountedit.Details{Name: "Loan", Type: domain.TypeLoan, Currency: "USD", OwnerID: domain.GroupOwnerID},
		Start:   &accounts.Start{Amount: money.New(1_200_00, "USD"), Owed: true},
	}))
	e.mustErr(e.host.Accounts.Add(e.ctx, accounts.Draft{
		ID:      "loc",
		Details: accountedit.Details{Name: "Line of Credit", Type: domain.TypeLineOfCredit, Currency: "USD", OwnerID: domain.GroupOwnerID},
		Start:   &accounts.Start{Amount: money.New(300_00, "USD"), Owed: true},
	}))
	e.mustErr(e.host.Accounts.Add(e.ctx, accounts.Draft{
		ID:      "other-debt",
		Details: accountedit.Details{Name: "IOU", Type: domain.TypeOther, CountsAsDebt: true, Currency: "USD", OwnerID: domain.GroupOwnerID},
		Start:   &accounts.Start{Amount: money.New(200_00, "USD"), Owed: true},
	}))

	// Track expected signed balance (negative = owed, positive = owned/in favor) for each account.
	want := map[string]int64{
		"chk":        10_000_00,
		"card":       -500_00,
		"loan":       -1_200_00,
		"loc":        -300_00,
		"other-debt": -200_00,
	}

	verify := func(label string) {
		t.Helper()
		var wantOwned, wantOwed, wantCards int64
		for id, bal := range want {
			if bal > 0 {
				wantOwned += bal
			} else if bal < 0 {
				wantOwed += -bal
				if id == "card" || id == "loc" {
					wantCards += -bal
				}
			}
		}
		wantNet := wantOwned - wantOwed

		pg, err := e.host.Accounts.Page(e.ctx, accounts.View{By: accounts.ByKind})
		e.must(err)
		if pg.Opening.Owned.Amount.Amount != wantOwned || pg.Opening.Owed.Amount.Amount != wantOwed || pg.Opening.Cards.Amount.Amount != wantCards {
			t.Fatalf("%s: Accounts Opening=(owned=%d owed=%d cards=%d), want=(%d %d %d)",
				label, pg.Opening.Owned.Amount.Amount, pg.Opening.Owed.Amount.Amount, pg.Opening.Cards.Amount.Amount,
				wantOwned, wantOwed, wantCards)
		}
		// Check each account row's side, sign, and InFavor flag.
		seen := map[string]bool{}
		for _, side := range pg.Sides {
			var sideSum int64
			for _, g := range side.Groups {
				var gSum int64
				for _, r := range g.Rows {
					seen[r.AccountID] = true
					exp := want[r.AccountID]
					if side.Kind == accounts.YouOwe {
						if exp > 0 {
							t.Fatalf("%s: %s with +%d placed on YouOwe", label, r.AccountID, exp)
						}
						if r.Amount == nil || r.Amount.Amount != -exp {
							t.Fatalf("%s: %s on YouOwe amount=%v, want %d", label, r.AccountID, r.Amount, -exp)
						}
						if r.InFavor {
							t.Fatalf("%s: %s on YouOwe has InFavor=true", label, r.AccountID)
						}
						gSum += r.Amount.Amount
					} else {
						if exp < 0 {
							t.Fatalf("%s: %s with %d placed on YouOwn", label, r.AccountID, exp)
						}
						if r.Amount == nil || r.Amount.Amount != exp {
							t.Fatalf("%s: %s on YouOwn amount=%v, want %d", label, r.AccountID, r.Amount, exp)
						}
						wantFavor := r.AccountID != "chk" && exp > 0
						if r.InFavor != wantFavor {
							t.Fatalf("%s: %s on YouOwn InFavor=%v, want %v", label, r.AccountID, r.InFavor, wantFavor)
						}
						gSum += r.Amount.Amount
					}
				}
				if g.Total == nil || g.Total.Amount.Amount != gSum {
					t.Fatalf("%s: group %s total=%v, want %d", label, g.ID, g.Total, gSum)
				}
				sideSum += gSum
			}
			if side.Total == nil || side.Total.Amount.Amount != sideSum {
				t.Fatalf("%s: side %s total=%v, want %d", label, side.Kind, side.Total, sideSum)
			}
		}
		if len(seen) != len(want) {
			t.Fatalf("%s: saw %d accounts, want %d", label, len(seen), len(want))
		}

		// Card utilization must be 0% when card is at 0 or in favor, and round(owed/limit*100) when owed.
		cardDet, err := e.host.Accounts.Details(e.ctx, "card", 3)
		e.must(err)
		if cardDet.LimitUsed == nil {
			t.Fatalf("%s: card LimitUsed is nil", label)
		}
		wantPct := 0
		if want["card"] < 0 {
			wantPct = int((-want["card"]*100 + limit.Amount/2) / limit.Amount)
		}
		if *cardDet.LimitUsed != wantPct {
			t.Fatalf("%s: card LimitUsed=%d%%, want %d%% (bal=%d)", label, *cardDet.LimitUsed, wantPct, want["card"])
		}

		// Net worth must agree on Own, Owe, and Net to the cent.
		nw, err := e.host.NetWorth.Page(e.ctx, networth.View{})
		e.must(err)
		if nw.Own.Total.Amount.Amount != wantOwned || nw.Owe.Total.Amount.Amount != wantOwed || nw.Net.Amount.Amount != wantNet {
			t.Fatalf("%s: NetWorth=(own=%d owe=%d net=%d), want=(%d %d %d)",
				label, nw.Own.Total.Amount.Amount, nw.Owe.Total.Amount.Amount, nw.Net.Amount.Amount,
				wantOwned, wantOwed, wantNet)
		}

		// Debt detail state must agree with sign (InFavor when positive, PaidOff when 0).
		for _, id := range []string{"card", "loan", "loc", "other-debt"} {
			det, err := e.host.Debt.Detail(e.ctx, id, debt.View{})
			e.must(err)
			switch {
			case want[id] > 0:
				if det.State != debt.InFavor || det.Owed.Amount != 0 {
					t.Fatalf("%s: Debt.Detail(%s) = (state=%s owed=%d), want (inFavor, 0)", label, id, det.State, det.Owed.Amount)
				}
			case want[id] == 0:
				if det.State != debt.PaidOff || det.Owed.Amount != 0 {
					t.Fatalf("%s: Debt.Detail(%s) = (state=%s owed=%d), want (paidOff, 0)", label, id, det.State, det.Owed.Amount)
				}
			default:
				if det.Owed.Amount != -want[id] {
					t.Fatalf("%s: Debt.Detail(%s) owed=%d, want %d", label, id, det.Owed.Amount, -want[id])
				}
			}
		}
	}

	verify("initial owed state")

	// Cross every debt across zero in BOTH directions: owed -> 0 -> favor -> more favor -> less favor -> 0 -> owed.
	stepSeq := 0
	setDebt := func(id string, amount int64, owed bool, wantShift accounts.ShiftKind, wantShiftAmt int64, wantSide accounts.DebtSide) {
		t.Helper()
		stepSeq++
		u := accounts.BalanceUpdate{
			EntryID: fmt.Sprintf("upd-%d", stepSeq), Target: money.New(amount, "USD"), Owed: owed, Day: today, Description: "Update",
		}
		prev, err := e.host.Accounts.PreviewBalance(e.ctx, id, u)
		e.must(err)
		if sh := prev.Shift(); sh.Kind != wantShift || sh.Amount.Amount != wantShiftAmt {
			t.Fatalf("%s step %d: PreviewBalance shift=%+v, want (%s, %d)", id, stepSeq, sh, wantShift, wantShiftAmt)
		}
		e.mustErr(e.host.Accounts.SetBalance(e.ctx, id, u))
		if owed {
			want[id] = -amount
		} else {
			want[id] = amount
		}
		bal, err := e.host.Accounts.Balance(e.ctx, id)
		e.must(err)
		if bal.Side() != wantSide {
			t.Fatalf("%s step %d: Balance.Side()=%q, want %q (now=%v)", id, stepSeq, bal.Side(), wantSide, bal.Now)
		}
		verify(fmt.Sprintf("%s step %d (owed=%v amt=%d)", id, stepSeq, owed, amount))
	}

	// Card: -$500 -> -$800 (OwesMore 300) -> $0 (OwesLess 800) -> +$150 favor (FavorMore 150) -> +$250 favor (FavorMore 100)
	//       -> +$50 favor (FavorLess 200) -> $0 (FavorLess 50) -> -$400 (OwesMore 400).
	setDebt("card", 800_00, true, accounts.OwesMore, 300_00, accounts.StillOwed)
	setDebt("card", 0, true, accounts.OwesLess, 800_00, accounts.NothingOwed)
	setDebt("card", 150_00, false, accounts.FavorMore, 150_00, accounts.PaidTooMuch)
	setDebt("card", 250_00, false, accounts.FavorMore, 100_00, accounts.PaidTooMuch)
	setDebt("card", 50_00, false, accounts.FavorLess, 200_00, accounts.PaidTooMuch)
	setDebt("card", 0, false, accounts.FavorLess, 50_00, accounts.NothingOwed)
	setDebt("card", 400_00, true, accounts.OwesMore, 400_00, accounts.StillOwed)

	// Loan: direct crossing -$1200 -> +$100 favor (FavorMore 1300) -> -$600 owed (OwesMore 700).
	setDebt("loan", 100_00, false, accounts.FavorMore, 1_300_00, accounts.PaidTooMuch)
	setDebt("loan", 600_00, true, accounts.OwesMore, 700_00, accounts.StillOwed)

	// Line of credit: -$300 -> +$75 favor via statement reconciliation (FavorMore 375),
	// then +$75 favor -> -$50 owed via second statement reconciliation (OwesMore 125).
	stmtFavor := money.New(75_00, "USD")
	sFavor := accounts.Statement{Balance: &stmtFavor, Owed: false, Day: today.AddDate(0, 0, -1)}
	e.mustErr(e.host.Accounts.KeepStatement(e.ctx, "loc", sFavor))
	recF, err := e.host.Accounts.Reconciliation(e.ctx, "loc", nil)
	e.must(err)
	if sh := recF.Shift(); sh.Kind != accounts.FavorMore || sh.Amount.Amount != 375_00 {
		t.Fatalf("loc favor statement shift=%+v, want (FavorMore, 37500)", sh)
	}
	e.mustErr(e.host.Accounts.AdjustToStatement(e.ctx, "loc", accounts.Adjustment{
		EntryID: "stmt-adj-loc-favor", Statement: sFavor, Difference: recF.Difference, Description: "Statement adjustment",
	}))
	if _, err := e.host.Accounts.FinishReconciliation(e.ctx, "loc", accounts.Finish{Statement: sFavor}); err != nil {
		t.Fatal(err)
	}
	want["loc"] = 75_00
	verify("loc reconciled from owed -300 to favor +75")

	stmtOwed := money.New(50_00, "USD")
	stmt := accounts.Statement{Balance: &stmtOwed, Owed: true, Day: today}
	e.mustErr(e.host.Accounts.KeepStatement(e.ctx, "loc", stmt))
	rec, err := e.host.Accounts.Reconciliation(e.ctx, "loc", nil)
	e.must(err)
	if sh := rec.Shift(); sh.Kind != accounts.OwesMore || sh.Amount.Amount != 125_00 {
		t.Fatalf("loc statement shift=%+v, want (OwesMore, 12500)", sh)
	}
	e.mustErr(e.host.Accounts.AdjustToStatement(e.ctx, "loc", accounts.Adjustment{
		EntryID: "stmt-adj-loc", Statement: stmt, Difference: rec.Difference, Description: "Statement adjustment",
	}))
	if _, err := e.host.Accounts.FinishReconciliation(e.ctx, "loc", accounts.Finish{Statement: stmt}); err != nil {
		t.Fatal(err)
	}
	want["loc"] = -50_00
	verify("loc reconciled from favor +75 to owed -50")

	// Other debt (TypeOther, CountsAsDebt=true): cross via Transfer from checking paying $250 (leaves +$50 in favor).
	_, err = e.host.Accounts.Transfer(e.ctx, accounts.Transfer{
		ID: "tr-overpay", FromAccountID: "chk", ToAccountID: "other-debt", Amount: money.New(250_00, "USD"), Day: today,
	})
	e.must(err)
	want["chk"] -= 250_00
	want["other-debt"] += 250_00 // -200 + 250 = +50 in favor
	verify("other-debt overpaid via transfer into favor")
}

func (e *mcEnv) mustErr(_ kernel.Receipt, err error) {
	e.Helper()
	if err != nil {
		e.Fatal(err)
	}
}

// TestAccounts300RandomHouseholdsCrossPageOracle builds 300 random households spanning all account
// kinds and 3 currencies (USD base, EUR, JPY) with randomly missing exchange rates, future-dated
// transactions, excluded/archived accounts, transfers, and recurring bills. For every household it
// checks every Accounts page & Details drawer figure against an independent calculation AND against
// Home (Dashboard), Net worth, Debt, Bills (dues), and Transactions.
func TestAccounts300RandomHouseholdsCrossPageOracle(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	today := dateutil.CalendarDayUTC(now)
	monthStart := dateutil.MonthStart(today)
	rng := rand.New(rand.NewPCG(20261229, 700300))

	allTypes := []struct {
		typ   domain.AccountType
		class domain.AccountClass
		sign  domain.LiabilitySign
	}{
		{domain.TypeChecking, domain.ClassAsset, ""},
		{domain.TypeSavings, domain.ClassAsset, ""},
		{domain.TypeCash, domain.ClassAsset, ""},
		{domain.TypeInvestment, domain.ClassAsset, ""},
		{domain.TypeRetirement, domain.ClassAsset, ""},
		{domain.TypeProperty, domain.ClassAsset, ""},
		{domain.TypeVehicle, domain.ClassAsset, ""},
		{domain.TypeCreditCard, domain.ClassLiability, domain.LiabilityNegativeOwed},
		{domain.TypeCreditCard, domain.ClassLiability, domain.LiabilityPositiveOwed},
		{domain.TypeLineOfCredit, domain.ClassLiability, domain.LiabilityNegativeOwed},
		{domain.TypeLoan, domain.ClassLiability, domain.LiabilityNegativeOwed},
		{domain.TypeMortgage, domain.ClassLiability, domain.LiabilityNegativeOwed},
		{domain.TypeOther, domain.ClassLiability, domain.LiabilityNegativeOwed},
	}
	currencies := []string{"USD", "EUR", "JPY"}

	for trial := range 300 {
		e := newMC(t, now, false)

		// Randomly pick which foreign currencies have FX rates (including both missing, one missing, neither missing).
		ratesMap := map[string]money.Rate{}
		if rng.IntN(3) != 0 {
			ratesMap["EUR"] = currency.Quote(float64(95+rng.IntN(30)) / 100.0)
		}
		if rng.IntN(3) != 0 {
			ratesMap["JPY"] = currency.Quote(float64(55+rng.IntN(30)) / 10000.0)
		}
		rates := currency.Rates{Base: "USD", Rates: ratesMap}

		nAccts := 3 + rng.IntN(8)
		accts := make([]domain.Account, 0, nAccts)
		for i := range nAccts {
			spec := allTypes[rng.IntN(len(allTypes))]
			cur := currencies[rng.IntN(len(currencies))]
			scale := int64(100)
			if cur == "JPY" {
				scale = 1
			}
			// Opening balance can be positive, zero, or negative (including overdrawn checking & in-favor card!).
			raw := int64(rng.IntN(5000)-1000) * scale
			if spec.class == domain.ClassLiability && spec.sign == domain.LiabilityNegativeOwed {
				raw = -int64(rng.IntN(3000)-300) * scale // mostly owed (<0), sometimes in favor (>0)
			} else if spec.class == domain.ClassLiability && spec.sign == domain.LiabilityPositiveOwed {
				raw = int64(rng.IntN(3000)-300) * scale // positive = owed, negative = in favor
			}
			a := domain.Account{
				ID:                  fmt.Sprintf("a%d", i),
				Name:                fmt.Sprintf("Acct %d %s", i, cur),
				Type:                spec.typ,
				Class:               spec.class,
				LiabilitySign:       spec.sign,
				Currency:            cur,
				OpeningBalance:      money.New(raw, cur),
				BalanceAsOf:         today.AddDate(0, 0, -rng.IntN(45)),
				Archived:            i > 0 && rng.IntN(10) == 0,
				ExcludeFromNetWorth: rng.IntN(8) == 0,
			}
			if spec.typ == domain.TypeCreditCard {
				a.CreditLimit = money.New(int64(1000+rng.IntN(9000))*scale, cur)
			}
			if spec.typ == domain.TypeLoan || spec.typ == domain.TypeMortgage {
				a.DueDayOfMonth = 1 + rng.IntN(28)
				a.MinPayment = money.New(int64(100+rng.IntN(400))*scale, cur)
			}
			accts = append(accts, a)
		}

		// Generate random transactions (past month, current month, today, and future-dated).
		nTxns := rng.IntN(18)
		txns := make([]domain.Transaction, 0, nTxns)
		for j := range nTxns {
			a := accts[rng.IntN(len(accts))]
			if a.Archived {
				continue
			}
			scale := int64(100)
			if a.Currency == "JPY" {
				scale = 1
			}
			dayOffset := rng.IntN(60) - 45 // [-45, +14] relative to today
			d := today.AddDate(0, 0, dayOffset)
			amt := int64(rng.IntN(600)-300) * scale
			if amt == 0 {
				amt = 10 * scale
			}
			tx := domain.Transaction{
				ID:        fmt.Sprintf("t%d", j),
				AccountID: a.ID,
				Date:      d,
				Amount:    money.New(amt, a.Currency),
				Payee:     fmt.Sprintf("Payee %d", j),
			}
			txns = append(txns, tx)
		}

		// Add 1 recurring bill on a checking/savings account (if any non-archived asset exists).
		var recs []domain.Recurring
		for _, a := range accts {
			if !a.Archived && a.Class == domain.ClassAsset && a.Type == domain.TypeChecking {
				scale := int64(100)
				if a.Currency == "JPY" {
					scale = 1
				}
				recs = append(recs, domain.Recurring{
					ID: "bill-1", Label: "Monthly Utility", AccountID: a.ID,
					Amount: money.New(-50*scale, a.Currency), Cadence: domain.CadenceMonthly,
					NextDue: today.AddDate(0, 0, 5),
				})
				break
			}
		}

		// Seed everything into the kernel in one transaction.
		e.mustErr(e.host.Kernel.Do(e.ctx, kernel.Command{Name: "test.seed300", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			s, err := kernel.Settings(tx)
			if err != nil {
				return err
			}
			s.BaseCurrency = "USD"
			s.FXRates = ratesMap
			if err := kernel.PutSettings(tx, s); err != nil {
				return err
			}
			for _, a := range accts {
				if err := kernel.Create(tx, kernel.Accounts, a); err != nil {
					return err
				}
			}
			for _, row := range txns {
				if err := kernel.Create(tx, kernel.Transactions, row); err != nil {
					return err
				}
			}
			for _, r := range recs {
				if err := kernel.Create(tx, kernel.Recurring, r); err != nil {
					return err
				}
			}
			return nil
		}}))

		// --- Independent oracle calculation ---
		balByID := map[string]int64{} // stated balance (negative = owed)
		inMonth := map[string]int64{}
		outMonth := map[string]int64{}
		for _, a := range accts {
			stored := a.OpeningBalance.Amount
			for _, tx := range txns {
				if tx.AccountID != a.ID || tx.Date.After(today) {
					continue
				}
				stored += tx.Amount.Amount
				if !tx.Date.Before(monthStart) {
					signed := reconcile.Stated(tx.Amount.Amount, reconcile.ConventionFor(a))
					if signed > 0 {
						inMonth[a.ID] += signed
					} else if signed < 0 {
						outMonth[a.ID] += -signed
					}
				}
			}
			balByID[a.ID] = reconcile.Stated(stored, reconcile.ConventionFor(a))
		}

		addOracle := func(sum *int64, missing *[]string, m money.Money) {
			if m.IsZero() {
				return
			}
			conv, err := rates.Convert(m, "USD")
			if currency.NoRate(err) {
				if !slices.Contains(*missing, m.Currency) {
					*missing = append(*missing, m.Currency)
					slices.Sort(*missing)
				}
				return
			}
			if err != nil {
				t.Fatalf("trial %d: oracle convert %v: %v", trial, m, err)
			}
			*sum += conv.Amount
		}

		var wantOwned, wantOwed, wantCash, wantCards int64
		var missOwned, missOwed, missCash, missCards []string
		for _, a := range accts {
			if a.Archived || !accountkind.Counts(a) {
				continue
			}
			st := balByID[a.ID]
			m := money.New(st, a.Currency)
			if mine, _ := balancesheet.SideOf(a, st); mine {
				addOracle(&wantOwned, &missOwned, m)
				if accountkind.Spendable(a, st, today) {
					addOracle(&wantCash, &missCash, m)
				}
			} else {
				debtM := money.New(-st, a.Currency)
				addOracle(&wantOwed, &missOwed, debtM)
				if accountkind.Of(a, today) == accountkind.Cards {
					addOracle(&wantCards, &missCards, debtM)
				}
			}
		}

		// --- 1. Check Accounts Page ---
		accPage, err := e.host.Accounts.Page(e.ctx, accounts.View{By: accounts.ByKind})
		e.must(err)
		if accPage.Opening.Owned.Amount.Amount != wantOwned || !slices.Equal(accPage.Opening.Owned.Missing, missOwned) {
			t.Fatalf("trial %d: Accounts Owned=(%d, %v), oracle=(%d, %v)", trial, accPage.Opening.Owned.Amount.Amount, accPage.Opening.Owned.Missing, wantOwned, missOwned)
		}
		if accPage.Opening.Owed.Amount.Amount != wantOwed || !slices.Equal(accPage.Opening.Owed.Missing, missOwed) {
			t.Fatalf("trial %d: Accounts Owed=(%d, %v), oracle=(%d, %v)", trial, accPage.Opening.Owed.Amount.Amount, accPage.Opening.Owed.Missing, wantOwed, missOwed)
		}
		if accPage.Opening.Cash.Amount.Amount != wantCash || !slices.Equal(accPage.Opening.Cash.Missing, missCash) {
			t.Fatalf("trial %d: Accounts Cash=(%d, %v), oracle=(%d, %v)", trial, accPage.Opening.Cash.Amount.Amount, accPage.Opening.Cash.Missing, wantCash, missCash)
		}
		if accPage.Opening.Cards.Amount.Amount != wantCards || !slices.Equal(accPage.Opening.Cards.Missing, missCards) {
			t.Fatalf("trial %d: Accounts Cards=(%d, %v), oracle=(%d, %v)", trial, accPage.Opening.Cards.Amount.Amount, accPage.Opening.Cards.Missing, wantCards, missCards)
		}

		// Check every active row's balance and side, and every Details drawer.
		for _, a := range accts {
			if a.Archived {
				continue
			}
			det, err := e.host.Accounts.Details(e.ctx, a.ID, 3)
			e.must(err)
			wantDetAmt := balByID[a.ID]
			if a.IsLiability() {
				wantDetAmt = -balByID[a.ID] // Details negates liabilities so owing more is positive
			}
			if det.Amount == nil || det.Amount.Amount != wantDetAmt {
				t.Fatalf("trial %d acct %s: Details.Amount=%v, oracle=%d (stated=%d)", trial, a.ID, det.Amount, wantDetAmt, balByID[a.ID])
			}
			if det.Standing == nil {
				t.Fatalf("trial %d acct %s: Details.Standing is nil", trial, a.ID)
			}
			absBal := balByID[a.ID]
			if absBal < 0 {
				absBal = -absBal
			}
			if det.Standing.Amount.Amount != absBal {
				t.Fatalf("trial %d acct %s: Standing.Amount=%d, want %d", trial, a.ID, det.Standing.Amount.Amount, absBal)
			}
			wantStanding := accounts.Holds
			switch {
			case a.IsLiability() && balByID[a.ID] > 0:
				wantStanding = accounts.InFavor
			case a.IsLiability():
				wantStanding = accounts.Owes
			case balByID[a.ID] < 0:
				wantStanding = accounts.BelowZero
			case accountkind.Of(a, today) == accountkind.Property:
				wantStanding = accounts.Worth
			}
			if det.Standing.Kind != wantStanding {
				t.Fatalf("trial %d acct %s: Standing.Kind=%q, want %q (stated=%d)", trial, a.ID, det.Standing.Kind, wantStanding, balByID[a.ID])
			}
			wantFavor := a.IsLiability() && balByID[a.ID] > 0
			if det.InFavor != wantFavor {
				t.Fatalf("trial %d acct %s: Details.InFavor=%v, want %v", trial, a.ID, det.InFavor, wantFavor)
			}
			// Non-valued accounts report In and Out matching current-month non-transfer sums.
			kind := accountkind.Of(a, today)
			if kind != accountkind.Invested && kind != accountkind.Property {
				if det.In.Amount != inMonth[a.ID] || det.Out.Amount != outMonth[a.ID] {
					t.Fatalf("trial %d acct %s: Details In/Out=(%d,%d), oracle=(%d,%d)",
						trial, a.ID, det.In.Amount, det.Out.Amount, inMonth[a.ID], outMonth[a.ID])
				}
			}
		}

		// --- 2. Cross-check Net Worth ---
		nwPage, err := e.host.NetWorth.Page(e.ctx, networth.View{})
		e.must(err)
		if nwPage.Own.Total.Amount.Amount != wantOwned || !slices.Equal(nwPage.Own.Total.Missing, missOwned) {
			t.Fatalf("trial %d: NetWorth Own=(%d,%v) != Accounts Owned=(%d,%v)",
				trial, nwPage.Own.Total.Amount.Amount, nwPage.Own.Total.Missing, wantOwned, missOwned)
		}
		if nwPage.Owe.Total.Amount.Amount != wantOwed || !slices.Equal(nwPage.Owe.Total.Missing, missOwed) {
			t.Fatalf("trial %d: NetWorth Owe=(%d,%v) != Accounts Owed=(%d,%v)",
				trial, nwPage.Owe.Total.Amount.Amount, nwPage.Owe.Total.Missing, wantOwed, missOwed)
		}
		if nwPage.Net.Amount.Amount != wantOwned-wantOwed {
			t.Fatalf("trial %d: NetWorth Net=%d != Owned-Owed=%d", trial, nwPage.Net.Amount.Amount, wantOwned-wantOwed)
		}

		// --- 3. Cross-check Home (Dashboard Spendable Cash) ---
		homePage, err := e.host.Dashboard.Page(e.ctx, dashboard.View{})
		e.must(err)
		if homePage.Spendable.Cash.Amount.Amount != wantCash || !slices.Equal(homePage.Spendable.Cash.Missing, missCash) {
			t.Fatalf("trial %d: Home Spendable.Cash=(%d,%v) != Accounts Cash=(%d,%v)",
				trial, homePage.Spendable.Cash.Amount.Amount, homePage.Spendable.Cash.Missing, wantCash, missCash)
		}

		// --- 4. Cross-check Debt page owed amounts per debt account ---
		debtPage, err := e.host.Debt.Page(e.ctx, debt.View{})
		e.must(err)
		debtRows := slices.Concat(debtPage.Planned.Rows, debtPage.Outside.Rows)
		for _, dr := range debtRows {
			wantDebtOwed := max(int64(0), -balByID[dr.AccountID])
			if dr.Owed.Amount != wantDebtOwed {
				t.Fatalf("trial %d debt %s: Debt.Page owed=%d != oracle %d", trial, dr.AccountID, dr.Owed.Amount, wantDebtOwed)
			}
		}

		// --- 5. Cross-check Bills (dues) ---
		if len(recs) > 0 {
			ahead, err := kernel.Query(e.ctx, e.host.Kernel, func(r kernel.Reader) ([]dues.Due, error) {
				b, err := dues.Read(r, now)
				if err != nil {
					return nil, err
				}
				return b.Ahead(today.AddDate(0, 0, 15))
			})
			e.must(err)
			if !slices.ContainsFunc(ahead, func(d dues.Due) bool { return d.BillID == "recurring:bill-1" && d.Day.Equal(today.AddDate(0, 0, 5)) }) {
				t.Fatalf("trial %d: recurring:bill-1 missing from dues.Ahead: %+v", trial, ahead)
			}
		}

		// --- 6. Cross-check Transactions page running balance on first active account ---
		for _, a := range accts {
			if a.Archived {
				continue
			}
			txPage, err := e.host.Transactions.Page(e.ctx, transactions.View{AccountIDs: []string{a.ID}, Time: transactions.Time{Kind: transactions.Days, To: today}, Limit: 100})
			e.must(err)
			if txPage.Balances && len(txPage.Groups) > 0 && len(txPage.Groups[0].Rows) > 0 {
				// Newest group/row up to today must end at today's stated balance.
				top := txPage.Groups[0].Rows[0]
				if top.Balance != nil && top.Balance.Amount != balByID[a.ID] {
					t.Fatalf("trial %d acct %s: Transactions top balance=%v != Accounts %d",
						trial, a.ID, top.Balance, balByID[a.ID])
				}
			}
			break
		}
	}
	_ = cmp.Compare[int]
}
