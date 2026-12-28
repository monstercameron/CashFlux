// SPDX-License-Identifier: MIT

package debt_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

var dpCurrencies = []string{"BHD", "CLP", "COP", "EUR", "GBP", "JPY", "KWD", "USD", "ZZZ"}

var dpFX = map[string]float64{
	"CLP": 0.001,
	"COP": 0.00001,
	"EUR": 1.13,
	"JPY": 0.0067,
	"KWD": 3.25,
}

func dpHousehold(t *testing.T, accounts ...domain.Account) (*kerneltest.Fixture, debt.API) {
	t.Helper()
	f := kerneltest.New(t, func(cfg *kernel.Config) { cfg.Reactions, cfg.Invariants = debt.Reactions(), debt.Invariants() })
	f.Clock.Set(time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Accounts, accounts...)
	do(t, f, func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(dpFX)})
	})
	return f, debt.New(f.Kernel)
}

func dpParse(t *testing.T, file string, lineNo int, line string, want int) []int64 {
	t.Helper()
	parts := strings.Split(strings.TrimSpace(line), "\t")
	if len(parts) != want {
		t.Fatalf("%s line %d: got %d fields, want %d", file, lineNo, len(parts), want)
	}
	v := make([]int64, want)
	for j, s := range parts {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatalf("%s line %d col %d: %v", file, lineNo, j+1, err)
		}
		v[j] = n
	}
	return v
}

func dpDueDate(dueDay int) time.Time {
	if dueDay > 20 {
		return bills.NextDue(dueDay, on(2026, 6, 20))
	}
	return bills.NextDue(dueDay, on(2026, 7, 1))
}

func dpSeedPayment(t *testing.T, f *kerneltest.Fixture, loanID, chkID, cur string, due time.Time, least, found int64, done bool) {
	t.Helper()
	if found > 0 {
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "p-out", AccountID: chkID, Date: on(2026, 6, 18), Amount: money.New(-found, cur), TransferAccountID: loanID, TransferGroupID: "p"},
			domain.Transaction{ID: "p-in", AccountID: loanID, Date: on(2026, 6, 18), Amount: money.New(found, cur), TransferAccountID: chkID, TransferGroupID: "p"})
	}
	if done && found < least {
		paidMap, err := json.Marshal(map[string]int64{domain.OccurrenceKey(loanID, due): least})
		if err != nil {
			t.Fatal(err)
		}
		f.Store.Write(t, "appkv", bills.PaidKey, string(paidMap))
	}
	if !done && found >= least {
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "auto", Label: "Loan payment", AccountID: chkID, Amount: money.New(-least, cur),
			Cadence: domain.CadenceMonthly, NextDue: due, Autopost: true,
		})
	}
}

// TestForeignCurrencyPlanMatchesTheProvedModel compares debt.API.Detail and debt.API.Page for
// foreign-currency debts (EUR, JPY, KWD, weak COP/CLP, day 31, zero APR, large amounts, multi-debt)
// against CashFlux.DebtPages.traceOwn and groupYears via debt-pages-own.tsv.
func TestForeignCurrencyPlanMatchesTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "debt-pages-own.tsv")
	if len(lines) < 50 {
		t.Fatalf("debt-pages-own.tsv has only %d lines, want >= 50", len(lines))
	}
	yes := true
	for i, line := range lines {
		v := dpParse(t, "debt-pages-own.tsv", i+1, line, 17)
		cur := dpCurrencies[v[0]]
		dueDay, owed, aprBps, minPay, extra := int(v[1]), v[2], v[3], v[4], v[5]
		usdOwed, usdAprBps, usdMin := v[6], v[7], v[8]
		wantMonths, wantPaid, wantInt, wantLastLeft := int(v[9]), v[10], v[11], v[12]
		wantFirstPaid, wantFirstInt, wantYears, wantLastYrLeft := v[13], v[14], int(v[15]), v[16]

		apr := float64(aprBps) / 100
		foreign := domain.Account{
			ID: "a-foreign", Name: "Foreign", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
			Currency: cur, OpeningBalance: money.New(-owed, cur), InterestRateAPR: &apr,
			MinPayment: money.New(minPay, cur), DueDayOfMonth: dueDay, IncludeInPayoff: &yes, BalanceAsOf: on(2026, 6, 20),
		}
		accounts := []domain.Account{foreign}
		if usdOwed > 0 { // due on the same day, because the model begins all debts with one month (PayoffStart has the others)
			uApr := float64(usdAprBps) / 100
			accounts = append(accounts, domain.Account{
				ID: "b-usd", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
				Currency: "USD", OpeningBalance: usd(-usdOwed), InterestRateAPR: &uApr,
				MinPayment: usd(usdMin), DueDayOfMonth: dueDay, BalanceAsOf: on(2026, 6, 20),
			})
		}
		f, api := dpHousehold(t, accounts...)
		save(t, f, fmt.Sprintf(`{"defaultStrategy":"avalanche","defaultExtraMinor":%d}`, extra))
		got := detail(t, api, "a-foreign", debt.View{})
		if got.State != debt.InPlan {
			t.Fatalf("line %d (%s owed=%d): State = %q, want inPlan", i+1, cur, owed, got.State)
		}
		if got.Interest != money.New(wantInt, cur) {
			t.Errorf("line %d (%s): Interest = %v, want %v", i+1, cur, got.Interest, money.New(wantInt, cur))
		}
		if got.Next.Amount != money.New(wantFirstPaid, cur) {
			t.Errorf("line %d (%s): Next.Amount = %v, want %v", i+1, cur, got.Next.Amount, money.New(wantFirstPaid, cur))
		}
		wantNextInt := min(wantFirstInt, wantFirstPaid)
		if got.NextInterest != money.New(wantNextInt, cur) {
			t.Errorf("line %d (%s): NextInterest = %v, want %v", i+1, cur, got.NextInterest, money.New(wantNextInt, cur))
		}
		if len(got.Years) != wantYears {
			t.Fatalf("line %d (%s): %d years, want %d", i+1, cur, len(got.Years), wantYears)
		}
		var sumPaid, sumInt int64
		totalMonths := 0
		for _, yr := range got.Years {
			sumPaid += yr.Paid.Amount
			sumInt += yr.Interest.Amount
			totalMonths += len(yr.Months)
		}
		lastLeft := got.Years[len(got.Years)-1].Left.Amount
		if totalMonths != wantMonths || sumPaid != wantPaid || sumInt != wantInt || lastLeft != wantLastLeft || lastLeft != wantLastYrLeft {
			t.Errorf("line %d (%s): years=(months=%d paid=%d int=%d left=%d), want (%d %d %d %d)",
				i+1, cur, totalMonths, sumPaid, sumInt, lastLeft, wantMonths, wantPaid, wantInt, wantLastLeft)
		}
		if lastLeft != 0 || sumPaid != owed+sumInt {
			t.Errorf("line %d (%s): foreign debt did not end at 0 or tie out: left=%d paid=%d owed+int=%d",
				i+1, cur, lastLeft, sumPaid, owed+sumInt)
		}
	}
}

// TestDebtPagePaidAheadMatchesTheProvedModel verifies through debt.API.Page that month-1 payment
// directed to another debt matches CashFlux.DebtPages.otherDebtMonth1Pay (including Finding 1's
// two examples and missing-exchange-rate handling for BHD).
func TestDebtPagePaidAheadMatchesTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "debt-pages-ahead.tsv")
	yes := true
	for i, line := range lines {
		v := dpParse(t, "debt-pages-ahead.tsv", i+1, line, 18)
		cur := dpCurrencies[v[0]]
		dueDay, owed, aprBps, payment, includes, found, done := int(v[1]), v[2], v[3], v[4], v[5], v[6], v[7] == 1
		extra, otherOwed, otherAprBps, otherMin := v[8], v[9], v[10], v[11]
		wantOutCode, wantOtherPay := v[12], v[17]

		apr := float64(aprBps) / 100
		otherApr := float64(otherAprBps) / 100
		least := payment + includes
		loan := domain.Account{
			ID: "a-loan", Name: "Loan", Class: domain.ClassLiability, Type: domain.TypeMortgage,
			Currency: cur, OpeningBalance: money.New(-(owed + found), cur), InterestRateAPR: &apr,
			MinPayment: money.New(least, cur), DueDayOfMonth: dueDay, IncludeInPayoff: &yes, BalanceAsOf: on(2026, 6, 20),
		}
		if includes > 0 {
			inc := money.New(includes, cur)
			loan.PaymentIncludes = &inc
		}
		visaAcc := domain.Account{
			ID: "b-visa", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
			Currency: "USD", OpeningBalance: usd(-otherOwed), InterestRateAPR: &otherApr,
			MinPayment: usd(otherMin), DueDayOfMonth: dueDay, BalanceAsOf: on(2026, 6, 20),
		}
		chk := domain.Account{
			ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: cur, OpeningBalance: money.New(owed+found+least, cur),
		}
		f, api := dpHousehold(t, loan, visaAcc, chk)
		dpSeedPayment(t, f, "a-loan", "chk", cur, dpDueDate(dueDay), least, found, done)
		save(t, f, fmt.Sprintf(`{"defaultStrategy":"avalanche","defaultExtraMinor":%d}`, extra))
		got := page(t, api, debt.View{})

		if wantOutCode == 9 {
			if !slices.Contains(got.Outside.Total.Missing, cur) {
				t.Errorf("line %d (%s): Outside.Total.Missing = %v, want %q named", i+1, cur, got.Outside.Total.Missing, cur)
			}
			foundRow := false
			for _, r := range got.Outside.Rows {
				if r.AccountID == "a-loan" && r.Reason == debt.ExchangeMissing && r.Currency == cur {
					foundRow = true
				}
			}
			if !foundRow {
				t.Errorf("line %d (%s): missing ExchangeMissing row in Outside %+v", i+1, cur, got.Outside.Rows)
			}
			continue
		}
		var visaNext int64
		for _, r := range got.Planned.Rows {
			if r.AccountID == "b-visa" {
				visaNext = r.Next.Amount.Amount
			}
		}
		if visaNext != wantOtherPay {
			t.Errorf("line %d (%s pay=%d inc=%d found=%d done=%v extra=%d): Visa next = %d, want %d",
				i+1, cur, payment, includes, found, done, extra, visaNext, wantOtherPay)
		}
	}
}

// TestDebtPageMissingRatesRoadNeededCombineMatchTheProvedModel compares debt.API.Page (total with
// missing rates, Answer.Needed, Road/Trend points) and debt.API.Combine against CashFlux.DebtPages
// via formal/lean/vectors/debt-pages-misc.tsv (kinds 0, 1, 2, 3).
func TestDebtPageMissingRatesRoadNeededCombineMatchTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "debt-pages-misc.tsv")
	counts := map[string]int{}
	no := false
	for i, line := range lines {
		parts := strings.Split(strings.TrimSpace(line), "\t")
		if len(parts) == 0 {
			continue
		}
		switch parts[0] {
		case "0":
			v := dpParse(t, "debt-pages-misc.tsv", i+1, line, 18)
			var accounts []domain.Account
			apr := 12.0
			for k := range 3 {
				outCode, owed, curIdx := v[1+4*k], v[3+4*k], v[4+4*k]
				cur := dpCurrencies[curIdx]
				a := domain.Account{
					ID: fmt.Sprintf("d%d", k), Name: fmt.Sprintf("Debt %d", k),
					Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: cur,
					OpeningBalance: money.New(-owed, cur), InterestRateAPR: &apr,
					MinPayment: money.New(max(int64(1), owed/10), cur), DueDayOfMonth: 15, BalanceAsOf: on(2026, 6, 20),
				}
				switch outCode {
				case 1:
					a.ExcludeFromNetWorth = true
				case 4:
					a.IncludeInPayoff = &no
				}
				accounts = append(accounts, a)
			}
			_, api := dpHousehold(t, accounts...)
			got := page(t, api, debt.View{})
			wantAmt, wantMissCount := v[13], int(v[14])
			var wantMissing []string
			for k := range wantMissCount {
				wantMissing = append(wantMissing, dpCurrencies[v[15+k]])
			}
			if got.Outside.Total.Amount.Amount != wantAmt || !slices.Equal(got.Outside.Total.Missing, wantMissing) {
				t.Errorf("kind 0 line %d: Outside.Total = (%d, %v), want (%d, %v)",
					i+1, got.Outside.Total.Amount.Amount, got.Outside.Total.Missing, wantAmt, wantMissing)
			}
			counts["0"]++

		case "1":
			v := dpParse(t, "debt-pages-misc.tsv", i+1, line, 5)
			owed, aprBps, minPay, wantNeeded := v[1], v[2], v[3], v[4]
			_, api := dpHousehold(t, owes("d0", owed, float64(aprBps)/100, minPay, 15))
			got := page(t, api, debt.View{})
			if got.Answer.Case != debt.Never || got.Answer.Needed.Amount != wantNeeded {
				t.Errorf("kind 1 line %d: Answer = (%q, needed=%d), want (never, %d)",
					i+1, got.Answer.Case, got.Answer.Needed.Amount, wantNeeded)
			}
			atNeeded := page(t, api, debt.View{Extra: fmt.Sprintf("%.2f", float64(wantNeeded-minPay)/100)})
			aboveNeeded := page(t, api, debt.View{Extra: fmt.Sprintf("%.2f", float64(wantNeeded-minPay+1)/100)})
			if atNeeded.Plan.Chosen.Effect != debt.Still || aboveNeeded.Plan.Chosen.Effect == debt.Still {
				t.Errorf("kind 1 line %d: threshold failed: at=%q above=%q",
					i+1, atNeeded.Plan.Chosen.Effect, aboveNeeded.Plan.Chosen.Effect)
			}
			counts["1"]++

		case "2":
			v := dpParse(t, "debt-pages-misc.tsv", i+1, line, 6)
			months, most, wantLen := int(v[1]), int(v[2]), int(v[3])
			if most != 59 && most != 60 {
				continue
			}
			_, api := dpHousehold(t, owes("d0", int64(months)*100_00, 0, 100_00, 15))
			got := page(t, api, debt.View{})
			if most == 59 {
				if gotLen := len(got.Plan.Chosen.Road.Days) - 1; gotLen != wantLen {
					t.Errorf("kind 2 line %d (months=%d most=59): Road points = %d, want %d", i+1, months, gotLen, wantLen)
				}
				if last := got.Plan.Chosen.Road.Left[len(got.Plan.Chosen.Road.Left)-1].Amount; last != 0 {
					t.Errorf("kind 2 line %d: Road does not end at 0, got %d", i+1, last)
				}
			} else {
				if gotLen := len(got.Trend.Ahead); gotLen != wantLen {
					t.Errorf("kind 2 line %d (months=%d most=60): Trend.Ahead points = %d, want %d", i+1, months, gotLen, wantLen)
				}
				if last := got.Trend.Ahead[len(got.Trend.Ahead)-1].Amount.Amount; last != 0 {
					t.Errorf("kind 2 line %d: Trend.Ahead does not end at 0, got %d", i+1, last)
				}
			}
			counts["2"]++

		case "3":
			v := dpParse(t, "debt-pages-misc.tsv", i+1, line, 20)
			f, api := dpHousehold(t,
				owes("a-kept", v[1], float64(v[2])/100, v[3], 10),
				owes("b-r1", v[4], float64(v[5])/100, v[6], 15),
				owes("c-r2", v[7], float64(v[8])/100, v[9], 18),
			)
			save(t, f, fmt.Sprintf(`{"defaultStrategy":"avalanche","defaultExtraMinor":%d}`, v[10]))
			fee := usd(v[11])
			term := int(v[13])
			got, err := api.Combine(t.Context(), debt.Offer{
				AccountIDs: []string{"b-r1", "c-r2"},
				Rate:       percent(t, float64(v[12])/100),
				Count:      &term,
				Fee:        &fee,
			})
			if err != nil {
				t.Fatalf("kind 3 line %d: Combine: %v", i+1, err)
			}
			wantWay := []debt.Way{debt.Less, debt.Equal, debt.More}[v[18]]
			if !got.Ready || got.Borrowed.Amount != v[14] || got.Payment.Amount != v[15] ||
				got.Now.Amount != v[16] || got.Above.Amount != v[17] ||
				got.Cost != wantWay || got.Difference.Amount != v[19] {
				t.Errorf("kind 3 line %d: got %+v, want (borrowed=%d pay=%d now=%d above=%d way=%q diff=%d)",
					i+1, got, v[14], v[15], v[16], v[17], wantWay, v[19])
			}
			counts["3"]++
		}
	}
	if counts["0"] < 40 || counts["1"] < 8 || counts["2"] < 20 || counts["3"] < 5 {
		t.Fatalf("insufficient vector coverage: %+v", counts)
	}
}
