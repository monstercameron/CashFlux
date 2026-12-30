// SPDX-License-Identifier: MIT

package debt_test

import (
	"math/rand/v2"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func readInBase(t *testing.T, f *kerneltest.Fixture) ([]payoff.Debt, error) {
	t.Helper()
	return kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]payoff.Debt, error) {
		debts, err := kernelread.ReadDebts(r, f.Now())
		if err != nil {
			return nil, err
		}
		all, err := debts.PlannedDebts()
		if err != nil {
			return nil, err
		}
		var out []payoff.Debt
		for _, d := range all {
			if d.Outside == kernelread.InPlan {
				out = append(out, d.InBase)
			}
		}
		return out, nil
	})
}

func TestMortgageEscrowPaidAhead(t *testing.T) {
	yes := true
	// Exact numbers from R7-specialist-16-1: mortgage $180,000 at 6%, $1,500/mo of which $400
	// is taxes and insurance, due on the 1st, included in the debt plan; Visa $6,000 at 22%,
	// minimum $150, due on the 5th; $500 extra/mo, avalanche; transfer on June 18.
	runMortgage := func(paid int64) debt.Page {
		t.Helper()
		home := with(owes("home", 180000_00, 6, 1500_00, 1), func(a *domain.Account) {
			a.Type, a.PaymentIncludes, a.IncludeInPayoff = domain.TypeMortgage, ptr(usd(400_00)), &yes
		})
		v := owes("visa", 6000_00, 22, 150_00, 5)
		chk := domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(5000_00)}
		f, api := household(t, home, v, chk)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "p-out", AccountID: "checking", Date: on(2026, 6, 18), Amount: usd(-paid), TransferAccountID: "home", TransferGroupID: "p"},
			domain.Transaction{ID: "p-in", AccountID: "home", Date: on(2026, 6, 18), Amount: usd(paid), TransferAccountID: "checking", TransferGroupID: "p"})
		save(t, f, `{"defaultStrategy":"avalanche","defaultExtraMinor":50000}`)
		return page(t, api, debt.View{})
	}
	almost := runMortgage(1499_99)
	full := runMortgage(1500_00)
	if almost.Answer.Next.Amount != usd(650_00) {
		t.Fatalf("after $1,499.99: Visa next payment is %v, want $650.00", almost.Answer.Next.Amount)
	}
	if full.Answer.Next.Amount != almost.Answer.Next.Amount {
		t.Fatalf("after $1,500.00: Visa next payment is %v, want %v (same as after $1,499.99)", full.Answer.Next.Amount, almost.Answer.Next.Amount)
	}

	// Second example from R7-specialist-16-1: $5,000 loan ($150/mo, $50 taxes & insurance) + Visa ($1,000, 24%, $50 min), $75 extra.
	runLoan := func(paid int64) debt.Page {
		t.Helper()
		car := with(owes("car", 5000_00, 6, 150_00, 5), func(a *domain.Account) {
			a.Type, a.PaymentIncludes = domain.TypeLoan, ptr(usd(50_00))
		})
		chk := domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(5000_00)}
		f, api := household(t, car, visa(), chk)
		if paid > 0 {
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "p-out", AccountID: "checking", Date: on(2026, 6, 18), Amount: usd(-paid), TransferAccountID: "car", TransferGroupID: "p"},
				domain.Transaction{ID: "p-in", AccountID: "car", Date: on(2026, 6, 18), Amount: usd(paid), TransferAccountID: "checking", TransferGroupID: "p"})
			if paid >= 150_00 { // the app books the taxes and insurance with the payment that covers them
				kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: repay.IncludedPrefix + "car-2026-06", AccountID: "car", Date: on(2026, 6, 18), Amount: usd(-50_00)})
			}
		}
		save(t, f, `{"defaultStrategy":"avalanche","defaultExtraMinor":7500}`)
		return page(t, api, debt.View{})
	}
	loanZero := runLoan(0)
	loanAlmost := runLoan(149_99)
	loanFull := runLoan(150_00)
	for _, tc := range []struct {
		name string
		got  debt.Page
	}{{"$0", loanZero}, {"$149.99", loanAlmost}, {"$150.00", loanFull}} {
		if tc.got.Answer.Next.Amount != usd(125_00) {
			t.Errorf("loan %s paid: Visa next payment is %v, want $125.00", tc.name, tc.got.Answer.Next.Amount)
		}
	}
	if !loanFull.Answer.Done.Equal(loanAlmost.Answer.Done) {
		t.Errorf("loan full done %v != almost done %v", loanFull.Answer.Done, loanAlmost.Answer.Done)
	}
}

func TestOneMoreCentPaidNeverLowersOtherDebts(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261227, 16))
	currencies := []struct {
		code string
		rate float64
	}{
		{"USD", 1},
		{"EUR", 1.13},
		{"GBP", 1.27},
		{"JPY", 0.0067},
		{"CAD", 0.73},
	}
	yes := true

	monthOneOther := func(t *testing.T, loan, other domain.Account, fx map[string]float64, extra, paid int64) int64 {
		t.Helper()
		f := kerneltest.New(t, func(cfg *kernel.Config) { cfg.Reactions, cfg.Invariants = debt.Reactions(), debt.Invariants() })
		f.Clock.Set(on(2026, 6, 20))
		chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: loan.Currency, OpeningBalance: money.New(1_000_000_00, loan.Currency)}
		kerneltest.Seed(t, f, kernel.Accounts, loan, other, chk)
		do(t, f, func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(fx)})
		})
		if paid > 0 {
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "p-out", AccountID: "chk", Date: on(2026, 6, 18), Amount: money.New(-paid, loan.Currency), TransferAccountID: loan.ID, TransferGroupID: "p"},
				domain.Transaction{ID: "p-in", AccountID: loan.ID, Date: on(2026, 6, 18), Amount: money.New(paid, loan.Currency), TransferAccountID: "chk", TransferGroupID: "p"})
		}
		var planned []payoff.Debt
		var err error
		planned, err = readInBase(t, f)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := payoff.Months(planned, extra, payoff.Avalanche, 1)
		if err != nil {
			t.Fatal(err)
		}
		var total int64
		for _, r := range rows {
			if r.ID != loan.ID && len(r.Rows) > 0 {
				total += r.Rows[0].Paid
			}
		}
		return total
	}

	for trial := range 60 {
		cur := currencies[rng.IntN(len(currencies))]
		otherCur := currencies[rng.IntN(len(currencies))]
		fx := map[string]float64{"EUR": 1.13, "GBP": 1.27, "JPY": 0.0067, "CAD": 0.73}

		payment := int64(50_00 + rng.IntN(2000_00))
		includes := int64(rng.IntN(800_00))
		if trial%5 == 0 {
			includes = 0
		}
		least := payment + includes
		balance := least*12 + int64(rng.IntN(50000_00))
		loanAPR := float64(100+rng.IntN(900)) / 100
		otherAPR := loanAPR + float64(500+rng.IntN(1500))/100
		extra := int64(10_00 + rng.IntN(1000_00))

		loan := domain.Account{
			ID: "loan", Name: "Loan", Class: domain.ClassLiability, Type: domain.TypeMortgage,
			Currency: cur.code, OpeningBalance: money.New(-balance, cur.code),
			InterestRateAPR: &loanAPR, MinPayment: money.New(least, cur.code),
			PaymentIncludes: ptr(money.New(includes, cur.code)), DueDayOfMonth: 1,
			IncludeInPayoff: &yes,
		}
		otherMin := int64(50_00 + rng.IntN(500_00))
		otherBal := otherMin*10 + int64(rng.IntN(20000_00))
		other := domain.Account{
			ID: "other", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
			Currency: otherCur.code, OpeningBalance: money.New(-otherBal, otherCur.code),
			InterestRateAPR: &otherAPR, MinPayment: money.New(otherMin, otherCur.code), DueDayOfMonth: 5,
		}

		// Probe the exact boundary (least-1 -> least), the escrow boundary, and a random point below least.
		probes := []int64{least - 1}
		if includes > 0 {
			probes = append(probes, includes-1, includes)
		}
		if least > 2 {
			probes = append(probes, int64(rng.IntN(int(least-1))))
		}
		for _, p := range probes {
			if p < 0 || p >= least {
				continue
			}
			before := monthOneOther(t, loan, other, fx, extra, p)
			after := monthOneOther(t, loan, other, fx, extra, p+1)
			if after < before {
				t.Fatalf("trial %d (%s/%s, payment=%d includes=%d extra=%d): paying %d -> %d lowered other debt from %d to %d",
					trial, cur.code, otherCur.code, payment, includes, extra, p, p+1, before, after)
			}
		}
	}
}

// All of the next payment has the taxes and insurance in it, in the currency of the debt.
func TestAllOfTheNextPayment(t *testing.T) {
	next := debt.Next{Amount: money.New(761_78, "EUR"), Includes: money.New(206_13, "EUR")}
	if got := next.ToPay(); got != money.New(967_91, "EUR") {
		t.Errorf("got %v, want 967.91 EUR", got)
	}
}
