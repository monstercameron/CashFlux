// SPDX-License-Identifier: MIT

package attribution

import (
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// liabilityAcct builds a liability account with an explicit opening balance, so
// a test can pick the "stored negative" or "stored positive" debt convention.
func liabilityAcct(id, name string, t domain.AccountType, openingMinor int64) domain.Account {
	return domain.Account{
		ID: id, Name: name, Class: domain.ClassLiability, Type: t,
		Currency: "USD", OpeningBalance: usd(openingMinor),
	}
}

func assetOfType(id, name string, t domain.AccountType, openingMinor int64) domain.Account {
	return domain.Account{
		ID: id, Name: name, Class: domain.ClassAsset, Type: t,
		Currency: "USD", OpeningBalance: usd(openingMinor),
	}
}

// adj marks a transaction as a balance-update adjustment row, matching the
// isAdjDesc predicate the suite uses.
func adj(t domain.Transaction) domain.Transaction {
	t.Desc = "Balance adjustment"
	return t
}

func TestBuildBridgeLegs(t *testing.T) {
	tests := []struct {
		name     string
		accounts []domain.Account
		txns     []domain.Transaction
		want     map[LegKind]int64
		start    int64
		end      int64
	}{
		{
			name:     "cash flow through an asset account is money kept",
			accounts: []domain.Account{assetOfType("a1", "Checking", domain.TypeChecking, 100000)},
			txns: []domain.Transaction{
				txn("t1", "a1", 12, 150000, "Payroll", "salary"),
				txn("t2", "a1", 13, -20000, "Kroger", "groceries"),
			},
			want:  map[LegKind]int64{LegMoneyKept: 130000},
			start: 100000, end: 230000,
		},
		{
			name:     "an adjustment on a brokerage is market movement, not saving",
			accounts: []domain.Account{assetOfType("a2", "Brokerage", domain.TypeInvestment, 5000000)},
			txns: []domain.Transaction{
				adj(txn("t1", "a2", 12, 320000, "", "")),
			},
			want:  map[LegKind]int64{LegMarketMovement: 320000},
			start: 5000000, end: 5320000,
		},
		{
			name:     "an adjustment on a property is a revaluation",
			accounts: []domain.Account{assetOfType("a3", "Condo", domain.TypeProperty, 30400000)},
			txns: []domain.Transaction{
				adj(txn("t1", "a3", 12, 900000, "", "")),
			},
			want:  map[LegKind]int64{LegRevaluation: 900000},
			start: 30400000, end: 31300000,
		},
		{
			name:     "negative-stored debt: a payment pays down, a charge is new debt",
			accounts: []domain.Account{liabilityAcct("l1", "Visa", domain.TypeCreditCard, -200000)},
			txns: []domain.Transaction{
				txn("t1", "l1", 12, 50000, "Payment", ""),
				txn("t2", "l1", 13, -12000, "Charge", ""),
			},
			// |bal| goes 2000.00 → 1620.00, so net worth rises 380.00.
			want:  map[LegKind]int64{LegDebtPaidDown: 50000, LegNewDebt: -12000},
			start: -200000, end: -162000,
		},
		{
			name:     "positive-stored debt: the sign convention flips",
			accounts: []domain.Account{liabilityAcct("l2", "Loan", domain.TypeLoan, 500000)},
			txns: []domain.Transaction{
				txn("t1", "l2", 12, -80000, "Payment", ""),
				txn("t2", "l2", 13, 3000, "Interest", ""),
			},
			want:  map[LegKind]int64{LegDebtPaidDown: 80000, LegNewDebt: -3000},
			start: -500000, end: -423000,
		},
		{
			name: "a mixed household splits into every leg at once",
			accounts: []domain.Account{
				assetOfType("a1", "Checking", domain.TypeChecking, 100000),
				assetOfType("a2", "Brokerage", domain.TypeInvestment, 5000000),
				assetOfType("a3", "Condo", domain.TypeProperty, 30400000),
				liabilityAcct("l1", "Mortgage", domain.TypeMortgage, -25000000),
			},
			txns: []domain.Transaction{
				txn("t1", "a1", 12, 150000, "Payroll", "salary"),
				txn("t2", "a1", 13, -20000, "Kroger", "groceries"),
				adj(txn("t3", "a2", 14, 320000, "", "")),
				adj(txn("t4", "a3", 15, -100000, "", "")),
				txn("t5", "l1", 16, 90000, "Mortgage payment", ""),
			},
			want: map[LegKind]int64{
				LegMoneyKept: 130000, LegMarketMovement: 320000,
				LegRevaluation: -100000, LegDebtPaidDown: 90000,
			},
			start: 100000 + 5000000 + 30400000 - 25000000,
			end:   230000 + 5320000 + 30300000 - 24910000,
		},
		{
			name:     "an empty window still balances with every leg at zero",
			accounts: []domain.Account{assetOfType("a1", "Checking", domain.TypeChecking, 100000)},
			txns:     nil,
			want:     map[LegKind]int64{},
			start:    100000, end: 100000,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b, err := BuildBridge(Input{
				Accounts: tc.accounts, Txns: tc.txns, Rates: rates(),
				Since: since, Until: until, IsAdjustment: isAdjDesc,
			})
			if err != nil {
				t.Fatal(err)
			}
			if b.StartMinor != tc.start || b.EndMinor != tc.end {
				t.Fatalf("start/end = %d/%d, want %d/%d", b.StartMinor, b.EndMinor, tc.start, tc.end)
			}
			for _, k := range BridgeLegOrder {
				if k == LegResidual {
					continue
				}
				if got := b.Leg(k); got != tc.want[k] {
					t.Errorf("leg %s = %d, want %d", k, got, tc.want[k])
				}
			}
			if got := b.Leg(LegResidual); got != 0 {
				t.Errorf("residual = %d, want 0 for a fully-explained window", got)
			}
		})
	}
}

// TestBuildBridgeAlwaysBalances is the engine's core contract: whatever the
// input, start + every leg lands exactly on end. A waterfall that does not sum
// is worse than no waterfall.
func TestBuildBridgeAlwaysBalances(t *testing.T) {
	tests := []struct {
		name     string
		accounts []domain.Account
		txns     []domain.Transaction
	}{
		{
			name:     "ordinary activity",
			accounts: []domain.Account{assetOfType("a1", "Checking", domain.TypeChecking, 0)},
			txns: []domain.Transaction{
				txn("t1", "a1", 12, 150000, "Payroll", "salary"),
				txn("t2", "a1", 13, -20000, "Kroger", "groceries"),
			},
		},
		{
			name:     "a liability crossing zero mid-window still balances",
			accounts: []domain.Account{liabilityAcct("l1", "Card", domain.TypeCreditCard, -10000)},
			txns: []domain.Transaction{
				txn("t1", "l1", 12, 25000, "Overpayment", ""),
				txn("t2", "l1", 14, -5000, "Charge", ""),
			},
		},
		{
			name: "archived accounts are excluded from both cutoffs",
			accounts: []domain.Account{
				assetOfType("a1", "Checking", domain.TypeChecking, 100000),
				func() domain.Account {
					a := assetOfType("a9", "Old", domain.TypeSavings, 999999)
					a.Archived = true
					return a
				}(),
			},
			txns: []domain.Transaction{txn("t1", "a9", 12, 5000, "x", "")},
		},
		{
			name: "a foreign-currency account converts without breaking the identity",
			accounts: []domain.Account{
				func() domain.Account {
					a := assetOfType("a1", "Euro savings", domain.TypeSavings, 123457)
					a.Currency, a.OpeningBalance.Currency = "EUR", "EUR"
					return a
				}(),
			},
			txns: []domain.Transaction{
				func() domain.Transaction {
					tx := txn("t1", "a1", 12, 33333, "Interest", "")
					tx.Amount = money.New(33333, "EUR")
					return tx
				}(),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b, err := BuildBridge(Input{
				Accounts: tc.accounts, Txns: tc.txns,
				Rates: currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})},
				Since: since, Until: until, IsAdjustment: isAdjDesc,
			})
			if err != nil {
				t.Fatal(err)
			}
			if got, want := b.StartMinor+b.LegsSumMinor(), b.EndMinor; got != want {
				t.Fatalf("bridge does not sum: start %d + legs %d = %d, want end %d",
					b.StartMinor, b.LegsSumMinor(), got, want)
			}
			if b.DeltaMinor() != b.LegsSumMinor() {
				t.Fatalf("delta %d != legs %d", b.DeltaMinor(), b.LegsSumMinor())
			}
			if len(b.Legs) != len(BridgeLegOrder) {
				t.Fatalf("Legs has %d entries, want the full canonical shape %d", len(b.Legs), len(BridgeLegOrder))
			}
			for i, k := range BridgeLegOrder {
				if b.Legs[i].Kind != k {
					t.Fatalf("Legs[%d] = %s, want %s", i, b.Legs[i].Kind, k)
				}
			}
		})
	}
}

// TestBuildBridgeAgreesWithCompute pins the bridge to the E1 headline: both
// engines must report the SAME net-worth movement for the same window, or the
// page and the dashboard card would contradict each other.
func TestBuildBridgeAgreesWithCompute(t *testing.T) {
	in := Input{
		Accounts: []domain.Account{
			assetOfType("a1", "Checking", domain.TypeChecking, 100000),
			liabilityAcct("l1", "Visa", domain.TypeCreditCard, -200000),
		},
		Txns: []domain.Transaction{
			txn("t1", "a1", 12, 150000, "Payroll", "salary"),
			txn("t2", "a1", 13, -20000, "Kroger", "groceries"),
			txn("t3", "l1", 14, 50000, "Card payment", ""),
			adj(txn("t4", "a1", 15, 700, "", "")),
		},
		Rates: rates(), Since: since, Until: until, IsAdjustment: isAdjDesc, TopN: 10,
	}
	rep, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	b, err := BuildBridge(in)
	if err != nil {
		t.Fatal(err)
	}
	if b.DeltaMinor() != rep.NetDeltaMinor {
		t.Fatalf("bridge delta %d != attribution NetDeltaMinor %d", b.DeltaMinor(), rep.NetDeltaMinor)
	}
}

// TestBridgeContributorsSumToTheirLeg is the next-level-of-why contract: a leg
// names WHAT moved net worth, its contributors name WHICH accounts did it, and
// the two can never disagree because both come from one pass.
func TestBridgeContributorsSumToTheirLeg(t *testing.T) {
	in := Input{
		Accounts: []domain.Account{
			assetOfType("chk", "Checking", domain.TypeChecking, 100000),
			assetOfType("sav", "Savings", domain.TypeSavings, 500000),
			liabilityAcct("visa", "Visa", domain.TypeCreditCard, -200000),
			liabilityAcct("mort", "Mortgage", domain.TypeMortgage, -25000000),
		},
		Txns: []domain.Transaction{
			txn("t1", "chk", 12, 40000, "Payroll", "salary"),
			txn("t2", "sav", 12, 60000, "Transfer in", ""),
			txn("t3", "visa", 13, 15000, "Card payment", ""),
			txn("t4", "mort", 14, 85000, "Mortgage payment", ""),
			txn("t5", "visa", 15, -9000, "New charge", ""),
		},
		Rates: rates(), Since: since, Until: until, IsAdjustment: isAdjDesc,
	}
	b, err := BuildBridge(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range BridgeLegOrder {
		cs := b.Contributors(k)
		if k == LegResidual {
			if len(cs) != 0 {
				t.Errorf("the residual must have no contributors — it is what could not be attributed, got %v", cs)
			}
			continue
		}
		if b.Leg(k) == 0 {
			continue
		}
		var sum int64
		for _, c := range cs {
			sum += c.AmountMinor
			if c.AccountName == "" || c.AccountID == "" {
				t.Errorf("leg %s: contributor is unidentified: %+v", k, c)
			}
		}
		if sum != b.Leg(k) {
			t.Errorf("leg %s: contributors sum to %d, leg is %d", k, sum, b.Leg(k))
		}
		// Largest magnitude first, so a view can answer "which one mattered".
		for i := 1; i < len(cs); i++ {
			if abs64(cs[i-1].AmountMinor) < abs64(cs[i].AmountMinor) {
				t.Errorf("leg %s: contributors not ordered by magnitude: %+v", k, cs)
			}
		}
	}
	// The specific reading the page promises: the mortgage did most of the
	// paying down, not the card.
	paid := b.Contributors(LegDebtPaidDown)
	if len(paid) != 2 || paid[0].AccountName != "Mortgage" {
		t.Fatalf("debt paid down contributors = %+v, want Mortgage first", paid)
	}
	kept := b.Contributors(LegMoneyKept)
	if len(kept) != 2 || kept[0].AccountName != "Savings" {
		t.Fatalf("money kept contributors = %+v, want Savings first", kept)
	}
}

// TestBuildBridgeDoesNotDependOnTheOrderOfTransactions covers a loan stored as a positive amount
// whose payments used to count as new debt when they came before older transactions.
func TestBuildBridgeDoesNotDependOnTheOrderOfTransactions(t *testing.T) {
	loan := liabilityAcct("loan", "Loan", domain.TypeLoan, 0)
	txns := []domain.Transaction{
		txn("payment", "loan", 12, -80000, "Payment", ""),
		txn("interest", "loan", 13, 3000, "Interest", ""),
		{ID: "drawn", AccountID: "loan", Date: since.AddDate(0, -1, 0), Amount: usd(500000)},
	}
	for range len(txns) {
		b, err := BuildBridge(Input{Accounts: []domain.Account{loan}, Txns: txns, Rates: rates(), Since: since, Until: until})
		if err != nil {
			t.Fatal(err)
		}
		if b.StartMinor != -500000 || b.EndMinor != -423000 || b.Leg(LegDebtPaidDown) != 80000 || b.Leg(LegNewDebt) != -3000 || b.Leg(LegResidual) != 0 {
			t.Fatalf("bridge with %s first: %+v", txns[0].ID, b)
		}
		txns = append(txns[1:], txns[0])
	}
}

// TestBuildBridgeCountsAnOverpaidCardAsMoneyOwned follows a card through zero: ledger.NetWorth
// counts a credit balance in the household's favour, so the bridge has to end there too.
func TestBuildBridgeCountsAnOverpaidCardAsMoneyOwned(t *testing.T) {
	in := Input{
		Accounts: []domain.Account{liabilityAcct("card", "Card", domain.TypeCreditCard, -10000)},
		Txns:     []domain.Transaction{txn("t1", "card", 12, 25000, "Payment", "")},
		Rates:    rates(), Since: since, Until: until,
	}
	b, err := BuildBridge(in)
	if err != nil {
		t.Fatal(err)
	}
	if b.StartMinor != -10000 || b.EndMinor != 15000 || b.Leg(LegDebtPaidDown) != 25000 || b.Leg(LegResidual) != 0 {
		t.Fatalf("bridge: %+v", b)
	}
	report, err := Compute(in)
	if err != nil || report.NetDeltaMinor != 25000 {
		t.Fatalf("what changed: %+v, %v", report, err)
	}
}

func TestBuildBridgeSaysWhatEachAccountDid(t *testing.T) {
	euros := assetOfType("euros", "Euros", domain.TypeSavings, 0)
	euros.Currency, euros.OpeningBalance = "EUR", money.New(100, "EUR")
	custodial := assetOfType("custodial", "Custodial", domain.TypeInvestment, 700)
	custodial.ExcludeFromNetWorth = true
	inEuros := func(id string, day int, amount int64) domain.Transaction {
		t := txn(id, "euros", day, 0, "", "")
		t.Amount = money.New(amount, "EUR")
		return t
	}
	later := txn("later", "card", 12, 999, "", "")
	later.Date = until
	b, err := BuildBridge(Input{
		Accounts: []domain.Account{euros, custodial, liabilityAcct("card", "Card", domain.TypeCreditCard, 500)},
		Txns: []domain.Transaction{
			adj(inEuros("said", 13, 7)), inEuros("moved", 13, 11), inEuros("early", 12, 3),
			txn("market", "custodial", 12, 30, "", ""), later,
		},
		Rates: currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.15})},
		Since: since, Until: until, IsAdjustment: isAdjDesc,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []AccountMove{
		{AccountID: "euros", Counted: true, Start: 115, End: 139, Adjusted: 8, Flow: 16, Stated: true},
		{AccountID: "custodial", Start: 700, End: 730, Flow: 30},
		{AccountID: "card", Counted: true, Start: -500, End: -500, Stated: true},
	}
	if !slices.Equal(b.Accounts, want) || b.StartMinor != -385 || b.EndMinor != -361 || b.Accounts[0].Move() != 24 {
		t.Fatalf("got %+v", b)
	}
}

func TestBuildBridgeRefusesWhatItCannotAddUp(t *testing.T) {
	far := assetOfType("far", "Far", domain.TypeChecking, math.MaxInt64)
	one := txn("one", "far", 12, 1, "", "")
	unrated := assetOfType("unrated", "Unrated", domain.TypeChecking, 0)
	unrated.Currency, unrated.OpeningBalance = "JPY", money.New(5, "JPY")
	mixed := unrated
	mixed.OpeningBalance = usd(5)
	for name, tc := range map[string]struct {
		account domain.Account
		txn     domain.Transaction
		want    error
	}{
		"too large":        {far, one, money.ErrOverflow},
		"no rate":          {unrated, domain.Transaction{}, currency.ErrUnknownRate},
		"opening currency": {mixed, domain.Transaction{}, money.ErrCurrencyMismatch},
	} {
		b, err := BuildBridge(Input{Accounts: []domain.Account{tc.account}, Txns: []domain.Transaction{tc.txn}, Rates: rates(), Since: since, Until: until})
		if !errors.Is(err, tc.want) || len(b.Legs) != 0 {
			t.Errorf("%s: %+v, %v", name, b, err)
		}
	}
}

// The account counts without a transaction in another currency, as in every balance.
func TestBuildBridgeLeavesOutAnotherCurrency(t *testing.T) {
	account := assetOfType("a", "A", domain.TypeChecking, 100)
	foreign := txn("euro", "a", 12, 1, "", "")
	foreign.Amount = money.New(7, "EUR")
	b, err := BuildBridge(Input{Accounts: []domain.Account{account}, Txns: []domain.Transaction{foreign, txn("fine", "a", 12, 30, "", "")}, Rates: rates(), Since: since, Until: until})
	if err != nil || b.EndMinor-b.StartMinor != 30 {
		t.Fatalf("%+v, %v", b, err)
	}
}
