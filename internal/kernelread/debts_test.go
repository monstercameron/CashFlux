// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func june(day int) time.Time { return time.Date(2026, 6, day, 0, 0, 0, 0, time.UTC) }

func debtHousehold(t *testing.T, accounts ...domain.Account) *kerneltest.Fixture {
	t.Helper()
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Accounts, accounts...)
	saveDebts(t, f, func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2, "COP": 0.0001})})
	})
	return f
}

func saveDebts(t *testing.T, f *kerneltest.Fixture, plan func(tx *kernel.Tx) error) {
	t.Helper()
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: plan}); err != nil {
		t.Fatal(err)
	}
}

func readDebts(t *testing.T, f *kerneltest.Fixture) *kernelread.Debts {
	t.Helper()
	return read(t, f, func(r kernel.Reader) (*kernelread.Debts, error) { return kernelread.ReadDebts(r, f.Now()) })
}

func card(id string, owed int64) domain.Account {
	apr := 24.0
	return domain.Account{ID: id, Name: id, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
		OpeningBalance: money.New(-owed, "USD"), InterestRateAPR: &apr, MinPayment: money.New(50_00, "USD"), DueDayOfMonth: 25}
}

func TestPlannedDebts(t *testing.T) {
	no, yes := false, true
	accounts := []domain.Account{}
	want := map[string]kernelread.Outside{}
	add := func(id string, reason kernelread.Outside, change func(a *domain.Account)) {
		a := card(id, 100_00)
		change(&a)
		accounts, want[id] = append(accounts, a), reason
	}
	add("in", kernelread.InPlan, func(*domain.Account) {})
	add("hidden", kernelread.LeftOut, func(a *domain.Account) { a.ExcludeFromNetWorth, a.IncludeInPayoff = true, &yes })
	add("checking", kernelread.Overdrawn, func(a *domain.Account) { a.Class, a.Type = domain.ClassAsset, domain.TypeChecking })
	add("out", kernelread.Chosen, func(a *domain.Account) { a.IncludeInPayoff, a.InterestRateAPR = &no, nil })
	add("house", kernelread.Mortgage, func(a *domain.Account) { a.Type = domain.TypeMortgage })
	add("house in", kernelread.InPlan, func(a *domain.Account) { a.Type, a.IncludeInPayoff = domain.TypeMortgage, &yes })
	add("both", kernelread.NoRateNorLeast, func(a *domain.Account) { a.InterestRateAPR, a.MinPayment = nil, money.Money{} })
	add("rate", kernelread.NoRate, func(a *domain.Account) { a.InterestRateAPR = nil })
	add("least", kernelread.NoLeast, func(a *domain.Account) { a.MinPayment = money.Money{} })
	add("yen", kernelread.NoExchange, func(a *domain.Account) {
		a.Currency, a.OpeningBalance, a.MinPayment = "JPY", money.New(-9000, "JPY"), money.New(500, "JPY")
	})
	add("peso", kernelread.InPlan, func(a *domain.Account) {
		a.Currency, a.OpeningBalance, a.MinPayment = "COP", money.New(-10, "COP"), money.New(5, "COP")
	})
	gone := card("gone", 0)
	archived := card("archived", 100_00)
	archived.Archived = true
	debts := readDebts(t, debtHousehold(t, append(accounts, gone, archived)...))
	got, err := debts.PlannedDebts()
	if err != nil || len(got) != len(want) {
		t.Fatalf("%d debts, %v", len(got), err)
	}
	for _, d := range got {
		if d.Outside != want[d.Account.ID] || !d.Known {
			t.Errorf("%s: %q, want %q", d.Account.ID, d.Outside, want[d.Account.ID])
		}
		if (d.Outside == kernelread.InPlan) != (d.InBase.Balance > 0 && d.InBase.MinPayment > 0) {
			t.Errorf("%s: %+v", d.Account.ID, d.InBase)
		}
	}
}

func TestPlannedDebtsOmitsUtilities(t *testing.T) {
	yes := true
	apr := 18.0
	power := domain.Account{
		ID: "power", Name: "City Power", Class: domain.ClassLiability, Type: domain.TypeUtilities, Currency: "USD",
		OpeningBalance: money.New(-150_00, "USD"), InterestRateAPR: &apr, MinPayment: money.New(150_00, "USD"),
		DueDayOfMonth: 15, IncludeInPayoff: &yes,
	}
	water := domain.Account{
		ID: "water", Name: "Metro Water", Class: domain.ClassLiability, Type: domain.TypeUtilities, Currency: "USD",
		OpeningBalance: money.New(-65_00, "USD"), DueDayOfMonth: 20,
	}
	visa := card("visa", 500_00)
	visa.Name = "Visa"
	debts := readDebts(t, debtHousehold(t, power, water, visa))
	got, err := debts.PlannedDebts()
	if err != nil {
		t.Fatalf("PlannedDebts: %v", err)
	}
	if len(got) != 1 || got[0].Account.ID != "visa" {
		t.Fatalf("PlannedDebts = %+v, want only visa", got)
	}
}

func TestPaymentsOfADebt(t *testing.T) {
	plain, linked := card("plain", 500_00), card("linked", 500_00)
	quarterly := card("quarterly", 500_00)
	quarterly.MinPayment = money.New(70_00, "USD")
	checking := domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(900_00, "USD")}
	linked.MinPayment = money.New(60_00, "USD")
	f := debtHousehold(t, plain, linked, quarterly, checking)
	item := func(id string, amount int64, cadence domain.RecurringCadence, next time.Time) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, AccountID: "checking", Amount: money.New(amount, "USD"), Cadence: cadence, NextDue: next}
	}
	kerneltest.Seed(t, f, kernel.Recurring, item("same", -60_00, domain.CadenceMonthly, june(25)),
		item("another day", -50_00, domain.CadenceMonthly, june(24)), item("yearly", -70_00, domain.CadenceYearly, june(25)))
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "bill", AccountID: "checking", BillAccountID: "plain", Date: june(18), Amount: money.New(-20_00, "USD")})
	debts := readDebts(t, f)
	if rows := debts.Rows("plain"); len(rows) != 1 || rows[0].ID != "bill" {
		t.Errorf("rows %+v", rows)
	}
	for _, account := range []domain.Account{plain, linked, quarterly} {
		if !debts.HasBill(account) {
			t.Errorf("%s has no bill", account.ID)
		}
		payments, err := debts.Payments(account)
		if err != nil {
			t.Fatal(err)
		}
		next, err := payments.On(june(25))
		if err != nil || (next.Amount == 20_00) != (account.ID == "plain") {
			t.Errorf("%s: %+v, %v", account.ID, next, err)
		}
	}
	if never := (domain.Account{ID: "x"}); debts.HasBill(never) {
		t.Error("an account without a payment has a bill")
	}
}

func TestCheckedAndIncludes(t *testing.T) {
	a := card("card", 100_00)
	a.BalanceAsOf = june(1).AddDate(-1, 0, 0)
	debts := readDebts(t, debtHousehold(t, a))
	if day, old := debts.Checked(a); !day.Equal(a.BalanceAsOf) || !old {
		t.Errorf("a year ago: %v, %v", day, old)
	}
	a.BalanceAsOf = june(19)
	if day, old := debts.Checked(a); !day.Equal(june(19)) || old {
		t.Errorf("yesterday: %v, %v", day, old)
	}
	a.BalanceAsOf = time.Time{}
	if day, _ := debts.Checked(a); !day.IsZero() {
		t.Errorf("never: %v", day)
	}
	// A stored day is no moment: west of Greenwich the balance was confirmed a day too early.
	a.BalanceAsOf = june(19)
	f := debtHousehold(t, a)
	f.Clock.Set(time.Date(2026, 6, 20, 12, 0, 0, 0, time.FixedZone("UTC-5", -5*60*60)))
	if day, _ := readDebts(t, f).Checked(a); !day.Equal(june(19)) {
		t.Errorf("west of Greenwich: %v", day)
	}
	if kernelread.Includes(a) != 0 {
		t.Error("nothing is included")
	}
	part := money.New(12_00, "USD")
	if a.PaymentIncludes = &part; kernelread.Includes(a) != 12_00 {
		t.Error("the part is not included")
	}
}

func TestDebtPlan(t *testing.T) {
	for raw, want := range map[string]kernelread.DebtPlan{
		"": {Strategy: payoff.Avalanche},
		`{"defaultStrategy":"snowball","defaultExtraMinor":5000}`:                      {Extra: 5000, Strategy: payoff.Snowball},
		`{"defaultStrategy":"avalanche","defaultExtraMinor":-5}`:                       {Strategy: payoff.Avalanche},
		`{"defaultStrategy":"avalanche","defaultExtraMinor":5,"extraCurrency":"EUR"}`:  {Extra: 10, Strategy: payoff.Avalanche},
		`{"defaultStrategy":"avalanche","defaultExtraMinor":5,"extraCurrency":"JPY"}`:  {Strategy: payoff.Avalanche},
		`{"defaultStrategy":"avalanche","defaultExtraMinor":55,"extraCurrency":"USD"}`: {Extra: 55, Strategy: payoff.Avalanche},
	} {
		f := debtHousehold(t)
		if raw != "" {
			f.Store.Write(t, "appkv", kernelread.DebtPlanKey, raw)
		}
		if got := read(t, f, kernelread.ReadDebtPlan); got != want {
			t.Errorf("%s: %+v, want %+v", raw, got, want)
		}
		next := kernelread.DebtPlan{Extra: 1234, Strategy: payoff.Snowball}
		saveDebts(t, f, func(tx *kernel.Tx) error { return kernelread.SaveDebtPlan(tx, next) })
		if got := read(t, f, kernelread.ReadDebtPlan); got != next {
			t.Errorf("after %s: %+v", raw, got)
		}
	}
	f := debtHousehold(t)
	f.Store.Write(t, "appkv", kernelread.DebtPlanKey, `{"defaultExtraMinor":[]}`)
	if got := read(t, f, kernelread.ReadDebtPlan); got.Extra != 0 {
		t.Errorf("a damaged plan has %+v", got)
	}
	f.Store.Write(t, "appkv", kernelread.DebtPlanKey, "[]")
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.save", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernelread.SaveDebtPlan(tx, kernelread.DebtPlan{Extra: 1})
	}}); err == nil {
		t.Error("a damaged plan was written over")
	}
}

func TestReadDebtsRowsParity(t *testing.T) {
	archived := card("arch", 100_00)
	archived.Archived = true
	eur := domain.Account{ID: "eur", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR", OpeningBalance: money.New(500_00, "EUR")}
	chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1000_00, "USD")}
	c1 := card("c1", 200_00)
	f := debtHousehold(t, archived, eur, chk, c1)
	f.Broken("orphan-bill intentionally references a missing account", integrity.CheckOrphanAccount)
	txns := []domain.Transaction{
		{ID: "split", AccountID: "chk", Date: june(10), Amount: money.New(-50_00, "USD"), Splits: []domain.CategorySplit{{CategoryID: "a", Amount: money.New(-20_00, "USD")}, {CategoryID: "b", Amount: money.New(-30_00, "USD")}}},
		{ID: "bill", AccountID: "chk", BillAccountID: "c1", Date: june(10), Amount: money.New(-25_00, "USD")},
		{ID: "selfbill", AccountID: "c1", BillAccountID: "c1", Date: june(11), Amount: money.New(-10_00, "USD")},
		{ID: "xfer-out", AccountID: "chk", TransferAccountID: "c1", TransferGroupID: "g1", Date: june(12), Amount: money.New(-40_00, "USD")},
		{ID: "xfer-in", AccountID: "c1", TransferAccountID: "chk", TransferGroupID: "g1", Date: june(12), Amount: money.New(40_00, "USD")},
		{ID: "refund", AccountID: "c1", Date: june(15), Amount: money.New(15_00, "USD")},
		{ID: "future", AccountID: "chk", Date: june(30), Amount: money.New(-5_00, "USD")},
		{ID: "eur", AccountID: "eur", Date: june(10), Amount: money.New(-10_00, "EUR")},
		{ID: "arch-tx", AccountID: "arch", Date: june(5), Amount: money.New(-10_00, "USD")},
		{ID: "orphan-bill", AccountID: "missing", BillAccountID: "c1", Date: june(5), Amount: money.New(-1_00, "USD")},
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)
	debts := readDebts(t, f)

	want := map[string][]string{}
	for _, row := range txns {
		want[row.AccountID] = append(want[row.AccountID], row.ID)
		if row.BillAccountID != "" && row.BillAccountID != row.AccountID {
			want[row.BillAccountID] = append(want[row.BillAccountID], row.ID)
		}
	}
	for _, id := range []string{"chk", "c1", "eur", "arch", "missing", "empty"} {
		rows := debts.Rows(id)
		var got []string
		for _, r := range rows {
			got = append(got, r.ID)
		}
		slices.Sort(got)
		slices.Sort(want[id])
		if !slices.Equal(got, want[id]) {
			t.Errorf("%s: got %v, want %v", id, got, want[id])
		}
	}
}

func TestDebtsPayableConcurrentTakenBackSafe(t *testing.T) {
	c1 := card("c1", 200_00)
	f := debtHousehold(t, c1)
	// Seed enough history entries so populating the lazy takenBack map spans multiple writes.
	for i := range 20 {
		key := bills.BookedKey("item-"+string(rune('a'+i)), june(25))
		saveDebts(t, f, func(tx *kernel.Tx) error {
			return kernel.SetValue(tx, kernel.Values, key, "1")
		})
	}
	for range 8 {
		debts := readDebts(t, f)
		home := debts.Payable()
		start := make(chan struct{})
		var wg sync.WaitGroup
		errs := make(chan error, 8)
		for g := range 8 {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				<-start
				name := "item-" + string(rune('a'+id))
				got, err := home.TakenBack(name, june(25))
				if err != nil {
					errs <- err
					return
				}
				if !got {
					errs <- fmt.Errorf("TakenBack(%s) = false, want true", name)
				}
			}(g)
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}
