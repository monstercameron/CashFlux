// SPDX-License-Identifier: MIT

package smartengine

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/unusual"
)

// updateGolden rewrites the pinned outputs. Only run it on a commit whose
// detector behaviour is the one to pin; a performance change must never need it.
var updateGolden = flag.Bool("update-golden", false, "rewrite the smartengine performance golden files")

// perfGoldenNow is the fixed clock for the synthetic household.
var perfGoldenNow = time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

// syntheticHousehold builds a deterministic household with months of history.
// It deliberately reaches the branches the performance work touches: card and
// loan payments with matching liability credits (debt-payment exclusion),
// bill-account links, refunds, duplicate and double charges, spikes,
// first-time large merchants, price increases, recurring and seasonal
// expectations, grouped, legacy and one-sided transfers, a foreign-currency
// account and dates in a non-UTC zone.
func syntheticHousehold(months int, seed uint64) Input {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	eastern := time.FixedZone("UTC-5", -5*60*60)
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }

	accounts := []domain.Account{
		{ID: "acct-checking", Name: "Everyday Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", Institution: "First Bank", OpeningBalance: usd(250000)},
		{ID: "acct-savings", Name: "Rainy Day Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", Institution: "First Bank", OpeningBalance: usd(900000)},
		{ID: "acct-card", Name: "Sapphire Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", Institution: "Chase", OpeningBalance: usd(-120000), CreditLimit: usd(800000), DueDayOfMonth: 21, MinPayment: usd(3500)},
		{ID: "acct-card2", Name: "Travel Rewards", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", Institution: "Citi", OpeningBalance: usd(-40000), CreditLimit: usd(300000), DueDayOfMonth: 5},
		{ID: "acct-loan", Name: "Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", Institution: "Lender Bank", Lender: "Lender Bank", OpeningBalance: usd(-1800000), MinPayment: usd(42000), DueDayOfMonth: 12, TermMonths: 60},
		{ID: "acct-euro", Name: "Euro Account", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR", Institution: "Banque", OpeningBalance: money.New(150000, "EUR")},
		{ID: "acct-brokerage", Name: "Brokerage", Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: "USD", OpeningBalance: usd(4000000)},
		{ID: "acct-old", Name: "Old Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(1000), Archived: true},
	}
	categories := []domain.Category{
		{ID: "cat-salary", Name: "Salary", Kind: domain.KindIncome},
		{ID: "cat-groceries", Name: "Groceries", Kind: domain.KindExpense},
		{ID: "cat-dining", Name: "Dining", Kind: domain.KindExpense},
		{ID: "cat-fuel", Name: "Fuel", Kind: domain.KindExpense},
		{ID: "cat-shopping", Name: "Shopping", Kind: domain.KindExpense},
		{ID: "cat-subs", Name: "Subscriptions", Kind: domain.KindExpense},
		{ID: "cat-utilities", Name: "Utilities", Kind: domain.KindExpense},
		{ID: "cat-rent", Name: "Rent", Kind: domain.KindExpense},
		{ID: "cat-travel", Name: "Travel", Kind: domain.KindExpense},
		{ID: "cat-gifts", Name: "Gifts", Kind: domain.KindExpense},
		{ID: "cat-debt", Name: "Debt payments", Kind: domain.KindExpense},
		{ID: "cat-refunds", Name: "Refunds", Kind: domain.KindIncome},
	}
	members := []domain.Member{{ID: "m-1", Name: "Alex", IsDefault: true}, {ID: "m-2", Name: "Sam"}}

	start := perfGoldenNow.AddDate(0, -months, 0)
	var txns []domain.Transaction
	seq := 0
	add := func(t domain.Transaction) domain.Transaction {
		seq++
		if t.ID == "" {
			t.ID = fmt.Sprintf("tx-%05d", seq)
		}
		if t.Amount.Currency == "" {
			t.Amount.Currency = "USD"
		}
		txns = append(txns, t)
		return t
	}
	// zoneFor alternates between UTC midnight rows and local-evening rows so
	// calendar-day logic sees both representations.
	zoneFor := func(day time.Time, i int) time.Time {
		if i%3 == 0 {
			return time.Date(day.Year(), day.Month(), day.Day(), 19, 30, 0, 0, eastern)
		}
		return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	}

	type merchant struct {
		name, cat, account string
		typical            int64
		perMonth           int
	}
	merchants := []merchant{
		{"Fresh Market", "cat-groceries", "acct-card", 8500, 4},
		{"Corner Grocer", "cat-groceries", "acct-checking", 3200, 3},
		{"Bistro Uno", "cat-dining", "acct-card", 4600, 2},
		{"Taco Stand", "cat-dining", "acct-card2", 1400, 3},
		{"Quick Fuel", "cat-fuel", "acct-card", 5200, 3},
		{"Mega Store", "cat-shopping", "acct-card", 7400, 2},
		{"Book Nook", "cat-shopping", "acct-checking", 2300, 1},
		{"City Power", "cat-utilities", "acct-checking", 11800, 1},
		{"AMZN Mktp US*2K4RT0", "cat-shopping", "acct-card2", 3900, 2},
		{"Coffee Corner", "cat-dining", "acct-checking", 650, 6},
	}

	for m := 0; m <= months; m++ {
		month := start.AddDate(0, m, 0)
		first := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)

		// Biweekly salary.
		for _, d := range []int{1, 15} {
			day := first.AddDate(0, 0, d-1)
			add(domain.Transaction{AccountID: "acct-checking", Date: day, Payee: "Cohere Systems", Desc: "Paycheck", CategoryID: "cat-salary", Amount: usd(410000), MemberID: "m-1", Cleared: true})
		}
		// Rent, matched by a recurring entry.
		add(domain.Transaction{AccountID: "acct-checking", Date: first.AddDate(0, 0, 2), Payee: "Oak Street Rentals", Desc: "Rent", CategoryID: "cat-rent", Amount: usd(-185000)})

		// Subscriptions: one with two price increases, one stable, one with a
		// recurring label the expectation pass recognises.
		netflix := int64(1549)
		if m >= months-4 {
			netflix = 1799
		}
		if m >= months-2 {
			netflix = 2299
		}
		add(domain.Transaction{AccountID: "acct-card", Date: zoneFor(first.AddDate(0, 0, 7), m), Payee: "Netflix", Desc: "Netflix.com", CategoryID: "cat-subs", Amount: usd(-netflix), SubscriptionName: "Netflix"})
		add(domain.Transaction{AccountID: "acct-card2", Date: first.AddDate(0, 0, 11), Payee: "Spotify", Desc: "Spotify USA", CategoryID: "cat-subs", Amount: usd(-1199)})
		add(domain.Transaction{AccountID: "acct-checking", Date: first.AddDate(0, 0, 18), Payee: "Gym Club", Desc: "Membership", CategoryID: "cat-subs", Amount: usd(-4999)})

		// Everyday merchants with noise; a few spikes.
		for mi, mc := range merchants {
			for k := 0; k < mc.perMonth; k++ {
				day := first.AddDate(0, 0, rng.IntN(27))
				amt := mc.typical + int64(rng.IntN(int(mc.typical/5)+1)) - mc.typical/10
				if rng.IntN(60) == 0 {
					amt *= 6 // spike
				}
				member := "m-1"
				if (mi+k)%2 == 1 {
					member = "m-2"
				}
				add(domain.Transaction{AccountID: mc.account, Date: zoneFor(day, k+mi), Payee: mc.name, Desc: mc.name + " purchase", CategoryID: mc.cat, Amount: usd(-amt), MemberID: member})
			}
		}

		// Card payment from checking, with the matching liability credit two
		// days later (the debt-payment exclusion path).
		cardPay := int64(150000 + rng.IntN(90000))
		add(domain.Transaction{AccountID: "acct-checking", Date: first.AddDate(0, 0, 20), Payee: "Chase", Desc: "Chase card payment", CategoryID: "cat-debt", Amount: usd(-cardPay)})
		add(domain.Transaction{AccountID: "acct-card", Date: first.AddDate(0, 0, 22), Payee: "Payment received", Desc: "Thank you", Amount: usd(cardPay)})
		// Second card paid with a bill-account link instead of a counterpart.
		// The card is credited the same amount, keeping its balance near its
		// opening level so a late charge crosses a utilization band.
		card2Pay := int64(11000 + rng.IntN(3000))
		add(domain.Transaction{AccountID: "acct-checking", Date: first.AddDate(0, 0, 4), Payee: "Citi Autopay", Desc: "Citi", CategoryID: "cat-debt", Amount: usd(-card2Pay), BillAccountID: "acct-card2"})
		add(domain.Transaction{AccountID: "acct-card2", Date: first.AddDate(0, 0, 5), Payee: "Autopay", Desc: "Payment", Amount: usd(card2Pay)})
		// Loan payment with a counterpart credit and a recurring entry.
		add(domain.Transaction{AccountID: "acct-checking", Date: first.AddDate(0, 0, 11), Payee: "Lender Bank", Desc: "Car loan", CategoryID: "cat-debt", Amount: usd(-42000)})
		add(domain.Transaction{AccountID: "acct-loan", Date: first.AddDate(0, 0, 12), Payee: "Payment", Desc: "Loan payment", Amount: usd(42000)})

		// Declared transfer pair to savings (grouped), in both zones.
		group := fmt.Sprintf("tg-%03d", m)
		add(domain.Transaction{AccountID: "acct-checking", Date: zoneFor(first.AddDate(0, 0, 16), m), Desc: "To savings", Amount: usd(-50000), TransferAccountID: "acct-savings", TransferGroupID: group})
		add(domain.Transaction{AccountID: "acct-savings", Date: zoneFor(first.AddDate(0, 0, 16), m), Desc: "From checking", Amount: usd(50000), TransferAccountID: "acct-checking", TransferGroupID: group})
		// Legacy ungrouped pair to brokerage every other month.
		if m%2 == 0 {
			add(domain.Transaction{AccountID: "acct-checking", Date: first.AddDate(0, 0, 25), Desc: "Invest", Amount: usd(-30000), TransferAccountID: "acct-brokerage"})
			add(domain.Transaction{AccountID: "acct-brokerage", Date: first.AddDate(0, 0, 26), Desc: "Deposit", Amount: usd(30000), TransferAccountID: "acct-checking"})
		}
		// A one-sided transfer now and then, and a pair whose legs disagree.
		if m%5 == 1 {
			add(domain.Transaction{AccountID: "acct-savings", Date: first.AddDate(0, 0, 9), Desc: "Move", Amount: usd(-20000), TransferAccountID: "acct-checking"})
		}
		if m%7 == 3 {
			g := fmt.Sprintf("tg-bad-%03d", m)
			add(domain.Transaction{AccountID: "acct-checking", Date: first.AddDate(0, 0, 13), Desc: "To savings", Amount: usd(-10000), TransferAccountID: "acct-savings", TransferGroupID: g})
			add(domain.Transaction{AccountID: "acct-savings", Date: first.AddDate(0, 0, 13), Desc: "From checking", Amount: usd(9000), TransferAccountID: "acct-checking", TransferGroupID: g})
		}

		// Euro spending on the foreign account.
		add(domain.Transaction{AccountID: "acct-euro", Date: zoneFor(first.AddDate(0, 0, 14), m+1), Payee: "Boulangerie", Desc: "Bread", CategoryID: "cat-groceries", Amount: money.New(-int64(900+rng.IntN(400)), "EUR")})

		// Seasonal gift shopping each December.
		if month.Month() == time.December {
			add(domain.Transaction{AccountID: "acct-card", Date: first.AddDate(0, 0, 10), Payee: "Holiday Shop", Desc: "Gifts", CategoryID: "cat-gifts", Amount: usd(-int64(45000 + rng.IntN(20000)))})
		}

		// A refund of an earlier charge, a double charge and a duplicate row.
		if m%3 == 0 {
			add(domain.Transaction{AccountID: "acct-card", Date: first.AddDate(0, 0, 5), Payee: "Mega Store", Desc: "Mega Store purchase", CategoryID: "cat-shopping", Amount: usd(-64000)})
			add(domain.Transaction{AccountID: "acct-card", Date: first.AddDate(0, 0, 9), Payee: "Mega Store", Desc: "Return", CategoryID: "cat-refunds", Amount: usd(64000)})
		}
		if m%4 == 2 {
			d := first.AddDate(0, 0, 17)
			add(domain.Transaction{AccountID: "acct-card2", Date: d, Payee: "Taco Stand", Desc: "Taco Stand purchase", CategoryID: "cat-dining", Amount: usd(-2750)})
			add(domain.Transaction{AccountID: "acct-card2", Date: d.AddDate(0, 0, 1), Payee: "Taco Stand", Desc: "Taco Stand purchase", CategoryID: "cat-dining", Amount: usd(-2750)})
		}
		if m%6 == 4 {
			d := first.AddDate(0, 0, 19)
			add(domain.Transaction{AccountID: "acct-checking", Date: d, Payee: "Book Nook", Desc: "Book Nook purchase", CategoryID: "cat-shopping", Amount: usd(-2300)})
			add(domain.Transaction{AccountID: "acct-checking", Date: d, Payee: "Book Nook", Desc: "Book Nook purchase", CategoryID: "cat-shopping", Amount: usd(-2300)})
		}
		// First-time merchants with large charges.
		if m%5 == 0 {
			add(domain.Transaction{AccountID: "acct-card", Date: first.AddDate(0, 0, 23), Payee: fmt.Sprintf("Furniture Barn %d", m), Desc: "Sofa", CategoryID: "cat-shopping", Amount: usd(-int64(60000 + rng.IntN(50000)))})
		}
		// A large recent charge pushes the second card across a utilization band.
		if m == months {
			add(domain.Transaction{AccountID: "acct-card2", Date: first.AddDate(0, 0, 2), Payee: "Electronics Hub", Desc: "Laptop", CategoryID: "cat-shopping", Amount: usd(-160000)})
		}
		// A goal-tagged purchase and a sinking-fund purchase.
		if m%4 == 1 {
			add(domain.Transaction{AccountID: "acct-card", Date: first.AddDate(0, 0, 8), Payee: "Air Lines", Desc: "Flights", CategoryID: "cat-travel", Amount: usd(-int64(70000 + rng.IntN(30000))), GoalID: "goal-trip"})
		}
	}
	// One budget note naming a purpose-made transaction.
	envelopeTxn := txns[len(txns)/2].ID

	recurring := []domain.Recurring{
		{ID: "rec-rent", Label: "Oak Street Rentals", Amount: usd(-185000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 7, 3, 0, 0, 0, 0, time.UTC), AccountID: "acct-checking", CategoryID: "cat-rent"},
		{ID: "rec-gym", Label: "Gym Club", Amount: usd(-4999), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 6, 18, 0, 0, 0, 0, time.UTC), AccountID: "acct-checking", CategoryID: "cat-subs"},
		{ID: "rec-loan", Label: "Lender Bank", Amount: usd(-42000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 6, 11, 0, 0, 0, 0, time.UTC), AccountID: "acct-checking"},
		{ID: "rec-power", Label: "City Power", Amount: usd(-11800), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC), AccountID: "acct-checking", CategoryID: "cat-utilities"},
		{ID: "rec-paused", Label: "Old Magazine", Amount: usd(-999), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC), Paused: true},
	}
	goals := []domain.Goal{
		{ID: "goal-trip", Name: "Summer trip", TargetAmount: usd(500000), CurrentAmount: usd(120000), TargetDate: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), AccountID: "acct-savings"},
		{ID: "goal-gifts", Name: "Gift fund", TargetAmount: usd(100000), CurrentAmount: usd(30000), IsSinkingFund: true, CategoryID: "cat-gifts"},
		{ID: "goal-ef", Name: "Emergency fund", TargetAmount: usd(2000000), CurrentAmount: usd(900000), AccountID: "acct-savings"},
	}
	budgets := []domain.Budget{
		{ID: "bud-groceries", Name: "Groceries", CategoryID: "cat-groceries", Period: domain.PeriodMonthly, Limit: usd(60000)},
		{ID: "bud-dining", Name: "Dining", CategoryID: "cat-dining", Period: domain.PeriodMonthly, Limit: usd(20000)},
		{ID: "bud-shopping", Name: "Shopping", CategoryID: "cat-shopping", Period: domain.PeriodMonthly, Limit: usd(30000), Notes: "Made for " + envelopeTxn},
		{ID: "bud-fuel", Name: "Fuel", CategoryID: "cat-fuel", Period: domain.PeriodWeekly, Limit: usd(5000)},
	}
	return Input{
		Now:          perfGoldenNow,
		Base:         "USD",
		Rates:        currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.08}}),
		Accounts:     accounts,
		Transactions: txns,
		Categories:   categories,
		Budgets:      budgets,
		Goals:        goals,
		Recurring:    recurring,
		Members:      members,
	}
}

// goldenCase is one pinned configuration of the synthetic household.
type goldenCase struct {
	name string
	in   Input
}

func goldenCases() []goldenCase {
	withRates := syntheticHousehold(30, 7)
	noRates := syntheticHousehold(30, 7)
	noRates.Rates = currency.Rates{}
	return []goldenCase{{"rates", withRates}, {"norates", noRates}}
}

// checkGolden compares got (as indented JSON) with testdata/name, or rewrites
// it under -update-golden.
func checkGolden(t *testing.T, name string, got any) {
	t.Helper()
	data, err := json.MarshalIndent(got, "", " ")
	if err != nil {
		t.Fatalf("marshal %s: %v", name, err)
	}
	path := filepath.Join("testdata", name)
	if *updateGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v (run with -update-golden on a trusted commit)", path, err)
	}
	if string(append(data, '\n')) != string(want) {
		t.Fatalf("%s differs from the pinned output; a performance change must not alter results", path)
	}
}

// TestRunGoldenEquivalence pins the full default Run over the synthetic
// household, so detector speedups are proven output-identical.
func TestRunGoldenEquivalence(t *testing.T) {
	for _, tc := range goldenCases() {
		t.Run(tc.name, func(t *testing.T) {
			out := Run(tc.in, smart.Settings{})
			if len(out) < 50 {
				t.Fatalf("synthetic household produced only %d insights; the golden would not cover the engines", len(out))
			}
			checkGolden(t, "run_"+tc.name+".golden.json", out)
		})
	}
}

// TestUnusualGoldenEquivalence pins the raw Unusual findings and requires every
// signal to be exercised, so the golden cannot pass on a near-empty result.
func TestUnusualGoldenEquivalence(t *testing.T) {
	for _, tc := range goldenCases() {
		t.Run(tc.name, func(t *testing.T) {
			findings := DetectUnusualFindings(tc.in)
			counts := map[unusual.Signal]int{}
			for _, f := range findings {
				counts[f.Signal]++
			}
			for _, s := range []unusual.Signal{unusual.Spike, unusual.PriceIncrease, unusual.PossibleDoubleCharge, unusual.FirstTimeMerchantLarge} {
				if counts[s] == 0 {
					t.Errorf("no %s findings; the synthetic household must exercise every signal (got %v)", s, counts)
				}
			}
			checkGolden(t, "unusual_"+tc.name+".golden.json", findings)
		})
	}
}

// TestUnusualJobStepBudgetsAgree proves the cooperative job's result does not
// depend on how finely a caller slices the work.
func TestUnusualJobStepBudgetsAgree(t *testing.T) {
	in := goldenCases()[0].in
	want, err := json.Marshal(u1Unusual(in))
	if err != nil {
		t.Fatal(err)
	}
	for _, budget := range []int{1, 8, 32, 256} {
		job := NewUnusualJob(in)
		for !job.Step(budget) {
		}
		got, err := json.Marshal(job.Insights())
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Fatalf("Step(%d) produced different insights from the registered engine", budget)
		}
	}
}

// benchHousehold is sized like a large real ledger (roughly 13k rows).
func benchHousehold(b *testing.B) Input {
	b.Helper()
	in := syntheticHousehold(170, 11)
	b.Logf("transactions: %d", len(in.Transactions))
	return in
}

func BenchmarkRun(b *testing.B) {
	in := benchHousehold(b)
	b.ReportAllocs()
	for b.Loop() {
		Run(in, smart.Settings{})
	}
}

func BenchmarkDetectUnusualFindings(b *testing.B) {
	in := benchHousehold(b)
	b.ReportAllocs()
	for b.Loop() {
		DetectUnusualFindings(in)
	}
}
