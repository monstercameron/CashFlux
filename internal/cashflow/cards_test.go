// SPDX-License-Identifier: MIT

package cashflow

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

// entry is something on the card in 2026: below zero it was bought, above zero it was paid from checking.
type entry struct {
	month  time.Month
	day    int
	amount int64
}

// The usual months are October to December, and $1,000 were owed before that. What pays for purchases is
// spending already and adds nothing; the rest of what was paid is a part of what a month costs.
func TestACardCostsWhatIsPaidBeyondWhatWasBought(t *testing.T) {
	const oct, nov, dec, sep = time.October, time.November, time.December, time.September
	for _, tt := range []struct {
		name string
		rows []entry
		want int64 // in the three months
	}{
		{"nothing is paid", nil, 0},
		{"$50 a month off what is owed", []entry{{oct, 20, 5000}, {nov, 20, 5000}, {dec, 20, 5000}}, 15000},
		{"and $300 of purchases are paid as well", []entry{{oct, 2, -30000}, {nov, 2, -30000}, {dec, 2, -30000}, {oct, 20, 35000}, {nov, 20, 35000}, {dec, 20, 35000}}, 15000},
		{"paid in full in the same month", []entry{{oct, 2, -30000}, {nov, 2, -10000}, {dec, 2, -50000}, {oct, 20, 30000}, {nov, 20, 10000}, {dec, 20, 50000}}, 0},
		{"paid in full a month later, and less is bought each time", []entry{{sep, 2, -50000}, {oct, 2, -30000}, {nov, 2, -20000}, {dec, 2, -10000}, {oct, 20, 50000}, {nov, 20, 30000}, {dec, 20, 20000}}, 0},
		{"less is paid than was bought", []entry{{oct, 2, -30000}, {nov, 2, -30000}, {oct, 20, 5000}, {nov, 20, 5000}}, 0},
		{"a single payoff", []entry{{nov, 20, 100000}}, 0},
		{"in two payments on one day", []entry{{nov, 20, 40000}, {nov, 20, 60000}}, 0},
		{"a payoff among payments of $50", []entry{{oct, 20, 5000}, {nov, 20, 5000}, {dec, 20, 80000}}, 15000},
		{"payments that differ", []entry{{oct, 20, 10000}, {nov, 20, 20000}, {dec, 20, 15000}}, 45000},
		{"overpaid: $1,000 were owed", []entry{{oct, 20, 60000}, {nov, 20, 60000}, {dec, 20, 60000}}, 100000},
		{"nothing before or after counts", []entry{{sep, 20, 5000}, {time.January + 12, 5, 5000}}, 0},
	} {
		for _, positive := range []bool{false, true} { // how the card books what is owed
			sign := int64(1)
			card := domain.Account{ID: "card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed}
			if positive {
				sign, card.LiabilitySign = -1, domain.LiabilityPositiveOwed
			}
			card.OpeningBalance = money.New(-100000*sign, "USD")
			var txns []domain.Transaction
			for _, e := range tt.rows {
				if e.month == sep {
					card.OpeningBalance.Amount -= e.amount * sign // still $1,000 on 1 October
				}
				at := time.Date(2026, e.month, e.day, 0, 0, 0, 0, time.UTC)
				one := domain.Transaction{AccountID: "card", Date: at, Amount: money.New(e.amount*sign, "USD")}
				if e.amount > 0 {
					one.TransferAccountID = "bank"
					txns = append(txns, domain.Transaction{AccountID: "bank", TransferAccountID: "card", Date: at, Amount: money.New(-e.amount, "USD")})
				}
				txns = append(txns, one)
			}
			accounts := []domain.Account{{ID: "bank", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"}, card}
			from, to := time.Date(2026, oct, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
			got, err := PaidOffCards(txns, accounts, currency.Rates{Base: "USD"}, from, to, Cards{})
			if err != nil || got.Total != money.New(tt.want, "USD") || got.Cards["card"].Amount != tt.want {
				t.Errorf("%s (owed above zero: %v): %+v, %v, want %d", tt.name, positive, got, err, tt.want)
			}
		}
	}
}

// What a month costs has the card once, in the main currency: €40 a month off a card in euros are $80, whatever
// the bank took for them. Money back, a corrected balance, a payment from another card and cash taken out with
// the card are no payment for what is owed.
func TestAMonthCostsWhatPaysOffACard(t *testing.T) {
	on := func(month time.Month, day int, account, to string, amount int64, code string) domain.Transaction {
		return domain.Transaction{AccountID: account, TransferAccountID: to, Date: time.Date(2026, month, day, 0, 0, 0, 0, time.UTC), Amount: money.New(amount, code)}
	}
	accounts := []domain.Account{{ID: "bank", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"},
		{ID: "card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "EUR", OpeningBalance: money.New(-100000, "EUR")},
		{ID: "line", Type: domain.TypeLineOfCredit, Class: domain.ClassLiability, Currency: "USD", OpeningBalance: money.New(-500000, "USD")}}
	txns := []domain.Transaction{on(1, 1, "bank", "", 300000, "USD"), on(1, 3, "bank", "", -100000, "USD"), on(2, 3, "bank", "", -100000, "USD")}
	for month := time.January; month <= time.February; month++ {
		txns = append(txns, on(month, 5, "card", "", -10000, "EUR"), on(month, 20, "bank", "card", -29000, "USD"), on(month, 20, "card", "bank", 14000, "EUR"))
	}
	back := on(1, 9, "card", "", 2000, "EUR") // so €180 was bought, and €280 paid
	back.MoneyBack = true
	corrected := on(1, 10, "card", "", 7000, "EUR")
	corrected.BalanceCheckpointAt = corrected.Date
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	now := time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)
	want := func(when string, txns []domain.Transaction, rates currency.Rates, spending, cost int64, missing ...string) {
		t.Helper()
		got, err := Typical(txns, accounts, rates, now, 3, Cards{})
		if err != nil || got.Months != 2 || got.Spending.Amount != spending || got.Cost.Amount != cost || !slices.Equal(got.Missing, missing) {
			t.Errorf("%s: %+v, %v, want %d and %d, missing %v", when, got, err, spending, cost, missing)
		}
	}
	want("€40 a month", txns, rates, 120000, 128000)
	txns = append(txns, back, corrected)
	want("€20 came back", txns, rates, 118000, 128000)
	// Moved to the credit line, and €30 of cash taken out: both make more to pay, and neither paid anything.
	moved := append(slices.Clone(txns), on(2, 25, "line", "card", -20000, "USD"), on(2, 25, "card", "line", 10000, "EUR"))
	want("from another debt", moved, rates, 118000, 128000)
	cash := append(slices.Clone(txns), on(2, 25, "card", "bank", -3000, "EUR"), on(2, 25, "bank", "card", 6000, "USD"))
	want("cash with the card", cash, rates, 118000, 125000)
	want("without a rate", txns, currency.Rates{Base: "USD"}, 100000, 100000, "EUR")
	if got, err := Typical(txns, nil, rates, now, 3, Cards{}); err != nil || got.Cost != got.Spending || got.PaidOff.Cards != nil {
		t.Errorf("without accounts: %+v, %v", got, err)
	}
}

// numbers returns the lines of a file that Lean wrote.
func numbers(t *testing.T, file string) (rows [][]int64) {
	for i, line := range leanvectors.Lines(t, file) {
		var v []int64
		for _, field := range strings.Split(line, "\t") {
			n, err := strconv.ParseInt(field, 10, 64)
			if err != nil {
				t.Fatalf("line %d: %v", i+1, err)
			}
			v = append(v, n)
		}
		rows = append(rows, v)
	}
	if len(rows) < 300 {
		t.Errorf("only %d lines", len(rows))
	}
	return rows
}

func TestBeyondBoughtMatchesTheProvedModel(t *testing.T) {
	for i, v := range numbers(t, "card-payoff.tsv") {
		got, err := BeyondBought(v[0], v[1], v[2], v[4:4+v[3]])
		if want := v[len(v)-1]; err != nil || got != want {
			t.Fatalf("line %d: BeyondBought(%v) = %d, %v, want %d", i+1, v, got, err, want)
		}
	}
}

// A card has the payments of a line, one a day, and the first of them paid the bills.
func TestWhatPaidBillsGoesOnAsInTheProvedModel(t *testing.T) {
	for i, v := range numbers(t, "card-payoff-bills.tsv") {
		card := cardMonths{owed: v[0], paid: v[1], bought: v[2], days: map[time.Time]int64{}}
		byEntry, left := map[string]int64{}, v[9]
		for day, paid := range v[4 : 4+v[3]] {
			id := strconv.Itoa(day)
			card.days[time.Date(2026, 1, day+1, 0, 0, 0, 0, time.UTC)], card.payments = paid, append(card.payments, id)
			byEntry[id] = min(left, paid)
			left -= byEntry[id]
		}
		got, err := card.beyond(func() (map[string]int64, error) { return byEntry, nil })
		if want := v[10]; err != nil || got != want {
			t.Fatalf("line %d: %v goes on as %d, %v, want %d", i+1, v, got, err, want)
		}
	}
}

// Entries on a card from September to December, of which the last three months are the usual ones. Interest that was charged before
// them is in what is owed and says nothing else, however much it was.
func TestTheUsualMonthsOfACardMatchTheProvedModel(t *testing.T) {
	on := func(month time.Month, day int) time.Time { return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC) }
	const owed, paid, before, between, last, charged, bills, count, payments = 0, 1, 2, 3, 4, 5, 6, 7, 8
	for i, v := range numbers(t, "card-payoff-usual.tsv") {
		for _, earlier := range []int64{0, 777_00} {
			opening := v[owed] - v[before] - earlier
			accounts := []domain.Account{{ID: "bank", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"},
				{ID: "card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OpeningBalance: money.New(-opening, "USD")}}
			entry := func(id, name, category string, day time.Time, amount int64) domain.Transaction {
				return domain.Transaction{ID: id, AccountID: "card", CategoryID: category, Payee: name, Date: day, Amount: money.New(amount, "USD")}
			}
			rows := []domain.Transaction{entry("", "Interest", "", on(9, 30), -earlier), entry("", "Shop", "", on(9, 2), -v[before]), entry("", "Shop", "", on(10, 1), -v[between]),
				entry("", "Shop", "", on(12, 31), -v[last]), entry("", "Bank", "costs", on(time.Month(10+i%3), 28), -v[charged])}
			byEntry, left := map[string]int64{}, v[bills]
			for at, amount := range v[payments : payments+v[count]] {
				one := entry(strconv.Itoa(at), "", "", on(time.Month(10+at), 20), amount)
				one.TransferAccountID = "bank"
				byEntry[one.ID] = min(left, amount)
				rows, left = append(rows, one), left-byEntry[one.ID]
			}
			known := Cards{Bills: func() (map[string]int64, error) { return byEntry, nil }, Categories: []domain.Category{{ID: "costs", Name: "Interest and fees"}}}
			got, err := PaidOffCards(rows, accounts, currency.Rates{Base: "USD"}, on(10, 1), on(13, 1), known)
			if want := v[len(v)-1]; err != nil || got.Total.Amount != want {
				t.Fatalf("line %d with %d charged before: %v goes on as %v, %v, want %d", i+1, earlier, v, got.Total, err, want)
			}
		}
	}
}
