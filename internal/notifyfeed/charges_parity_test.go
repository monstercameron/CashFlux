// SPDX-License-Identifier: MIT

package notifyfeed

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
)

// R7-specialist-11-3: comparing the low-copy alert scan (BalancesThrough + non-escaping amount copy)
// against the previous per-account BalanceThrough scan across random households, including archived
// accounts, liabilities, foreign and unrated currencies, future transactions, overdrawn accounts,
// mixed-currency corrupted accounts, paychecks and large/unusual charges.
func TestLowCopyAlertScanMatchesOldWayOnRandomHouseholds(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 3))
	now := time.Date(2026, time.March, 18, 12, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}
	currencies := []string{"USD", "EUR", "CHF"}
	merchants := []string{"Cafe", "Grocer", "Power", "Employer", ""}

	for trial := range 200 {
		nAccts := 1 + rng.IntN(6)
		accounts := make([]domain.Account, nAccts)
		for i := range nAccts {
			code := currencies[rng.IntN(len(currencies))]
			class, kind := domain.ClassAsset, domain.TypeChecking
			switch rng.IntN(4) {
			case 1:
				kind = domain.TypeSavings
			case 2:
				class, kind = domain.ClassLiability, domain.TypeCreditCard
			}
			accounts[i] = domain.Account{
				ID:             fmt.Sprintf("a%d", i),
				Name:           fmt.Sprintf("Account %d", i),
				Class:          class,
				Type:           kind,
				Currency:       code,
				Archived:       rng.IntN(5) == 0,
				OpeningBalance: money.New(rng.Int64N(80000)-20000, code),
			}
		}

		nTxns := rng.IntN(40)
		txns := make([]domain.Transaction, nTxns)
		for i := range nTxns {
			acct := accounts[rng.IntN(len(accounts))]
			code := acct.Currency
			// Occasionally inject a mismatched currency on an account so BalancesThrough skips it
			// just like per-account BalanceThrough did.
			if rng.IntN(30) == 0 {
				code = currencies[(rng.IntN(len(currencies)-1)+1)%len(currencies)]
			}
			amt := rng.Int64N(140000) - 70000
			if rng.IntN(10) == 0 {
				amt = -300000 // spike for large/unusual
			}
			txns[i] = domain.Transaction{
				ID:        fmt.Sprintf("t%d", i),
				AccountID: acct.ID,
				Date:      now.AddDate(0, 0, rng.IntN(45)-35), // includes past, recent, and future
				Payee:     merchants[rng.IntN(len(merchants))],
				Amount:    money.New(amt, code),
			}
		}

		cfg := notify.DefaultRuleConfig()
		if rng.IntN(6) == 0 {
			cfg.Thresholds = map[string]int64{notify.RuleLowBalance: 0, notify.RulePaycheck: 0, notify.RuleLarge: 0}
		}
		in := Input{
			Accounts:     accounts,
			Transactions: txns,
			Rates:        rates,
			Config:       cfg,
			Now:          now,
		}

		got := Find(in)
		want := oldLowBalancesAndPaychecks(in)
		gotSubset := filterRules(got.Candidates, notify.RuleLowBalance, notify.RulePaycheck)
		if !reflect.DeepEqual(gotSubset, want) {
			t.Fatalf("trial %d mismatch:\ngot:  %+v\nwant: %+v", trial, gotSubset, want)
		}
	}
}

func filterRules(list []notify.Candidate, rules ...string) []notify.Candidate {
	want := map[string]bool{}
	for _, r := range rules {
		want[r] = true
	}
	var out []notify.Candidate
	for _, c := range list {
		if want[c.RuleID] {
			out = append(out, c)
		}
	}
	return out
}

// oldLowBalancesAndPaychecks preserves the pre-R7-specialist-11-3 algorithm (per-account
// byAccount slice map + ledger.BalanceThrough and loop-variable paychecks) as an oracle for parity.
func oldLowBalancesAndPaychecks(in Input) []notify.Candidate {
	f := &finder{Input: in, today: dateutil.DayStart(in.Now)}
	// Old lowBalances:
	floor := f.threshold(notify.RuleLowBalance)
	if floor > 0 {
		byAccount := make(map[string][]domain.Transaction)
		for _, txn := range f.Transactions {
			byAccount[txn.AccountID] = append(byAccount[txn.AccountID], txn)
		}
		for _, a := range f.Accounts {
			if a.Archived || a.IsLiability() {
				continue
			}
			balance, err := ledger.BalanceThrough(a, byAccount[a.ID], f.Now)
			if err != nil {
				continue
			}
			inBase, ok := f.base(balance)
			if !balance.IsNegative() && (!ok || inBase.Amount >= floor) {
				continue
			}
			limit := f.amount(money.New(floor, f.Rates.Base))
			severity, title, body := notify.SeverityWarning, say("notify.lowTitle", a.Name), say("notify.lowBody", limit)
			if balance.IsNegative() {
				severity, title, body = notify.SeverityCritical, say("notify.overdrawnBy", a.Name, f.amount(balance.Abs())), say("notify.overdrawnBody")
			}
			f.add(notify.Candidate{
				RuleID: notify.RuleLowBalance, Severity: severity, MemberID: a.SoloOwner(), Amount: &balance,
				Occurrence: "lowbal:" + a.ID + "@" + notify.WeekKey(f.Now), Subject: a.ID,
				Title: title, Body: body,
				Reason: notify.Reason{
					Trigger:     say("why.lowBalance"),
					Threshold:   say("why.lowFloorAmount", limit),
					Observed:    say("why.lowNowAmount", f.amount(balance)),
					EntityLabel: copytext.Plain(a.Name), EntityHref: "/accounts",
				},
			})
		}
	}
	// Old paychecks:
	least := f.threshold(notify.RulePaycheck)
	for _, txn := range f.Transactions {
		if least <= 0 || !txn.IsIncome() || !f.recent(&txn, paycheckDays) {
			continue
		}
		pay, ok := f.base(txn.Amount)
		if !ok || pay.Amount < least {
			continue
		}
		var from copytext.Text
		if name := described(txn.Payee, txn.Desc); name != "" {
			from = say("notify.arrivedFrom", name)
		}
		f.add(notify.Candidate{
			RuleID: notify.RulePaycheck, Severity: notify.SeverityInfo, Occurrence: "paycheck:" + txn.ID, At: txn.Date,
			Title: say("notify.arrivedTitle"), Body: from, Amount: &txn.Amount,
		})
	}
	return f.found.Candidates
}

// TestPaychecksAndLowBalancesStayLowAlloc verifies that scanning 1,000 non-matching transactions
// does not allocate per transaction (catching regressions of loop-variable escape or per-account
// transaction copies).
func TestPaychecksAndLowBalancesStayLowAlloc(t *testing.T) {
	now := time.Date(2026, time.March, 18, 12, 0, 0, 0, time.UTC)
	txns := make([]domain.Transaction, 1000)
	for i := range txns {
		txns[i] = domain.Transaction{
			ID:        fmt.Sprintf("t%d", i),
			AccountID: "chk",
			Date:      now.AddDate(0, 0, -(i%365)-15),
			Payee:     "Coffee",
			Amount:    money.New(-500, "USD"),
		}
	}
	in := Input{
		Accounts:     []domain.Account{{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1_000_000, "USD")}},
		Transactions: txns,
		Rates:        currency.Rates{Base: "USD"},
		Config:       notify.DefaultRuleConfig(),
		Now:          now,
	}
	allocs := testing.AllocsPerRun(20, func() {
		f := &finder{Input: in, today: dateutil.DayStart(in.Now)}
		f.paychecks()
		f.lowBalances()
	})
	// Previously paychecks alone escaped 1,000 Transaction structs + lowBalances copied 1,000 into byAccount.
	if allocs > 25 {
		t.Fatalf("paychecks+lowBalances allocated %.0f times for 1,000 txns (want <= 25)", allocs)
	}
}
