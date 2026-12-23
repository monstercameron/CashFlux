// SPDX-License-Identifier: MIT

package reports_test

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// places has an account of every kind, each with 9,000 or a debt of 500.
func places(t *testing.T) (*kerneltest.Fixture, reports.API, []domain.Account) {
	t.Helper()
	f, api := empty(t, "USD")
	var accounts []domain.Account
	for _, kind := range domain.AllAccountTypes {
		currency := "USD"
		if kind == domain.TypeCrypto {
			currency = "EUR" // worth two dollars
		}
		a := domain.Account{ID: string(kind), Name: string(kind), Class: kind.Class(), Type: kind, Currency: currency, OpeningBalance: money.New(900000, currency)}
		if a.IsLiability() {
			a.LiabilitySign, a.OpeningBalance.Amount = domain.LiabilityNegativeOwed, -50000
		}
		accounts = append(accounts, a)
	}
	kerneltest.Seed(t, f, kernel.Accounts, accounts...)
	kerneltest.Seed(t, f, kernel.Transactions, booked("early", "checking", on(1, 5), 100))
	return f, api, accounts
}

// booked is an ordinary entry on an account.
func booked(id, account string, date time.Time, amount int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: account, Date: date, Payee: id, Amount: usd(amount), Reviewed: true}
}

// sent is a transfer with both sides.
func sent(id, from, to string, date time.Time, amount int64) []domain.Transaction {
	out, in := booked(id+"-out", from, date, -amount), booked(id+"-in", to, date, amount)
	out.TransferAccountID, in.TransferAccountID = to, from
	out.TransferGroupID, in.TransferGroupID = id, id
	return []domain.Transaction{out, in}
}

// kept writes the parts of a page after checking that they come to what was kept.
func kept(t *testing.T, p reports.Page) string {
	t.Helper()
	if p.Parts == nil {
		t.Fatal("no parts")
	}
	sum := int64(0)
	for _, part := range []money.Money{p.Parts.Debts, p.Parts.Saved, p.Parts.Things, p.Parts.Left} {
		sum += part.Amount
		if part.Currency != p.Kept.Currency {
			t.Errorf("a part in %q", part.Currency)
		}
	}
	if sum != p.Kept.Amount {
		t.Errorf("%+v come to %d, and %v was kept", *p.Parts, sum, p.Kept)
	}
	out := fmt.Sprint(p.Parts.Debts.Amount, p.Parts.Saved.Amount, p.Parts.Things.Amount, p.Parts.Left.Amount)
	if len(p.Parts.Missing) > 0 {
		out += fmt.Sprint(p.Parts.Missing)
	}
	return out
}

// The example at the function: 5,000 came in, 2,400 went out, and 2,600 were kept.
func TestWhereTheRestWent(t *testing.T) {
	f, api, _ := places(t)
	kerneltest.Seed(t, f, kernel.Transactions, slices.Concat([]domain.Transaction{
		booked("pay", "checking", on(3, 1), 500000), booked("rent", "checking", on(3, 1), -150000),
		booked("shopping", "credit_card", on(3, 2), -80000), booked("interest", "loan", on(3, 9), -10000),
	}, sent("card paid", "checking", "credit_card", on(3, 8), 80000), sent("loan paid", "checking", "loan", on(3, 9), 60000), sent("put away", "checking", "savings", on(3, 10), 50000))...)
	p := page(t, api, march)
	flows(t, p)
	if got := kept(t, p); got != "50000 50000 0 160000" || p.Kept != usd(260000) {
		t.Errorf("got %s of %v", got, p.Kept)
	}
	const want = "<none> 2400.00 48% new 2400.00\n<toDebts> 500.00 10% new 500.00\n<toSavings> 500.00 10% new 500.00\n<toAccounts> 1600.00 32% new 1600.00\n"
	if got := text(p.Flow.To); got != want || text(p.Flow.Few) != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	// A car takes the fourth end, and February is what it all is compared with.
	kerneltest.Seed(t, f, kernel.Transactions, append(sent("car", "checking", "vehicle", on(3, 11), 100000), sent("last month", "checking", "savings", on(2, 3), 20000)...)...)
	p = page(t, api, march)
	flows(t, p)
	if got, want := text(p.Flow.To[1:]), "<toDebts> 500.00 10% new 500.00\n<toSavings> 500.00 10% more 300.00\n<toThings> 1000.00 20% new 1000.00\n<toAccounts> 600.00 12% new 600.00\n"; got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

// Each case adds to 1,000 that came in on the checking account.
func TestPartsOfWhatWasKept(t *testing.T) {
	alone := func(side int, legs []domain.Transaction) []domain.Transaction { return legs[side : side+1] }
	change := func(legs []domain.Transaction, with func(out, in *domain.Transaction)) []domain.Transaction {
		with(&legs[0], &legs[1])
		return legs
	}
	for name, test := range map[string]struct {
		entries []domain.Transaction
		want    string // debts, saved, things, left
		broken  []integrity.Check
	}{
		"nothing else": {nil, "0 0 0 100000", nil},
		// The debt grew by what is on the card, and nothing has left the account for it yet.
		"bought with a card, not paid yet": {[]domain.Transaction{booked("shoes", "credit_card", on(3, 4), -30000)}, "-30000 0 0 100000", nil},
		"sent and sent back":               {slices.Concat(sent("there", "checking", "savings", on(3, 3), 40000), sent("back", "savings", "checking", on(3, 9), 40000)), "0 0 0 100000", nil},
		"interest on savings":              {[]domain.Transaction{booked("interest", "savings", on(3, 3), 700)}, "0 700 0 100000", nil},
		"from savings to a loan":           {sent("early", "savings", "mortgage", on(3, 3), 25000), "25000 -25000 0 100000", nil},
		"cash from the machine":            {sent("cash", "checking", "cash", on(3, 3), 5000), "0 0 0 100000", nil},
		"in another month":                 {sent("before", "checking", "savings", on(2, 28), 40000), "0 0 0 100000", nil},
		"after today":                      {sent("later", "checking", "savings", on(3, 19), 40000), "0 0 0 100000", nil},
		"left out of reports": {change(sent("hidden", "checking", "savings", on(3, 3), 40000), func(out, in *domain.Transaction) {
			out.ExcludeFromReports, in.ExcludeFromReports = true, true
		}), "0 0 0 100000", nil},
		"one side left out of reports":  {change(sent("half hidden", "checking", "savings", on(3, 3), 40000), func(_, in *domain.Transaction) { in.ExcludeFromReports = true }), "0 40000 0 60000", nil},
		"a balance that somebody typed": {[]domain.Transaction{{ID: "typed", AccountID: "savings", Date: on(3, 3), Amount: usd(12345), BalanceCheckpointAt: on(3, 3), Reviewed: true}}, "0 0 0 100000", nil},
		"only the side that left":       {alone(0, sent("gone", "checking", "savings", on(3, 3), 40000)), "0 40000 0 60000", []integrity.Check{integrity.CheckTransferOrphan}},
		"only the side that arrived":    {alone(1, sent("came", "checking", "savings", on(3, 3), 40000)), "0 40000 0 60000", []integrity.Check{integrity.CheckTransferOrphan}},
		"only the side of the debt":     {alone(1, sent("paid", "checking", "loan", on(3, 3), 40000)), "40000 0 0 60000", []integrity.Check{integrity.CheckTransferOrphan}},
		// 100 dollars left, and at today's rate 98 arrived. The side of the savings says how much it was.
		"with a rate that changed": {change(sent("coins", "checking", "crypto", on(3, 3), 10000), func(_, in *domain.Transaction) { in.Amount = money.New(4900, "EUR") }), "0 9800 0 90200", nil},
	} {
		t.Run(name, func(t *testing.T) {
			f, api, _ := places(t)
			if len(test.broken) > 0 {
				f.Broken("a transfer with one side", test.broken...)
			}
			kerneltest.Seed(t, f, kernel.Transactions, append(test.entries, booked("pay", "checking", on(3, 1), 100000))...)
			p := page(t, api, march)
			flows(t, p)
			if got := kept(t, p); got != test.want {
				t.Errorf("got %s, want %s", got, test.want)
			}
		})
	}
}

// The two sides of a transfer can lie in two months. It counts once, on the day of the savings.
func TestATransferOverTheEndOfAMonth(t *testing.T) {
	f, api, _ := places(t)
	over := sent("over", "checking", "savings", on(2, 28), 40000)
	over[1].Date = on(3, 2)
	kerneltest.Seed(t, f, kernel.Transactions, over...)
	february := reports.View{Time: reports.Time{Kind: reports.Month, From: on(2, 1)}}
	if before, after := kept(t, page(t, api, february)), kept(t, page(t, api, march)); before != "0 0 0 0" || after != "0 40000 0 -40000" {
		t.Errorf("February %s, March %s", before, after)
	}
}

func TestPartsWithoutARate(t *testing.T) {
	f, api, _ := places(t)
	yen := domain.Account{ID: "yen", Name: "yen", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "JPY", OpeningBalance: money.New(0, "JPY")}
	kerneltest.Seed(t, f, kernel.Accounts, yen, domain.Account{ID: "wallet", Name: "wallet", Class: domain.ClassAsset, Type: domain.TypeCash, Currency: "JPY", OpeningBalance: money.New(5000, "JPY")})
	known := sent("known", "checking", "yen", on(3, 3), 10000)
	known[1].Amount = money.New(15000, "JPY")
	kerneltest.Seed(t, f, kernel.Transactions, known...)
	// The side in dollars says how much it was.
	if got := kept(t, page(t, api, march)); got != "0 10000 0 -10000" {
		t.Errorf("one side has a rate: %s", got)
	}
	unknown := sent("unknown", "wallet", "yen", on(3, 4), 900)
	unknown[0].Amount, unknown[1].Amount = money.New(-900, "JPY"), money.New(900, "JPY")
	kerneltest.Seed(t, f, kernel.Transactions, unknown...)
	if got := kept(t, page(t, api, march)); got != "0 10000 0 -10000[JPY]" {
		t.Errorf("no side has a rate: %s", got)
	}
}

// What was closed or stores its debt the other way round is still where the money went.
func TestPartsOfOtherAccounts(t *testing.T) {
	f, api, accounts := places(t)
	for i := range accounts {
		accounts[i].Archived = true
		if accounts[i].Type == domain.TypeLoan {
			accounts[i].LiabilitySign, accounts[i].OpeningBalance = domain.LiabilityPositiveOwed, usd(50000)
		}
	}
	kerneltest.Seed(t, f, kernel.Accounts, accounts...)
	loan := sent("loan paid", "checking", "loan", on(3, 9), 20000)
	loan[1].Amount = usd(-20000) // the debt gets less
	kerneltest.Seed(t, f, kernel.Transactions, append(loan, sent("put away", "checking", "retirement", on(3, 10), 7000)...)...)
	if got := kept(t, page(t, api, march)); got != "20000 7000 0 -27000" {
		t.Errorf("closed accounts: %s", got)
	}
	f.Broken("the account of these entries is gone", integrity.CheckOrphanAccount, integrity.CheckTransferOrphan)
	kerneltest.Seed(t, f, kernel.Transactions, booked("lost", "nowhere", on(3, 11), 300), sent("to nowhere", "savings", "nowhere", on(3, 12), 1000)[0])
	if got := kept(t, page(t, api, march)); got != "20000 6000 0 -25700" {
		t.Errorf("an account that is gone: %s", got)
	}
}

func TestNoPartsOfAPart(t *testing.T) {
	_, api := household(t)
	for name, change := range map[string]func(*reports.View){
		"account": func(v *reports.View) { v.AccountIDs = []string{"checking"} }, "bank": func(v *reports.View) { v.BankID = "b1" },
		"kind": func(v *reports.View) { v.Kind = domain.TypeSavings }, "person": func(v *reports.View) { v.MemberIDs = []string{"ann"} },
	} {
		view := march
		change(&view)
		if p := page(t, api, view); p.Parts != nil {
			t.Errorf("%s: %+v", name, *p.Parts)
		}
	}
	// Lunch was paid from savings, so the flow ends in one line.
	if p := page(t, api, march); kept(t, p) != "20000 -2000 0 167500" || p.Flow.To[len(p.Flow.To)-1].Kind != reports.KeptMoney {
		t.Errorf("%+v, %s", *p.Parts, text(p.Flow.To))
	}
}

func TestPartsTooLarge(t *testing.T) {
	f, api, _ := places(t)
	f.Broken("amounts beyond what can be added up", integrity.CheckBalance)
	kerneltest.Seed(t, f, kernel.Transactions, append(sent("one", "checking", "savings", on(3, 3), math.MaxInt64-1), sent("two", "checking", "savings", on(3, 4), math.MaxInt64-1)...)...)
	if p, err := api.Page(t.Context(), march); err == nil {
		t.Errorf("got %+v", p.Parts)
	}
}

// Whatever a household does, the parts are what its balances say: by how much its debts went down, and
// by how much each kind of account went up. Nothing here comes from the rule that is tested.
func TestPartsAreWhatTheBalancesSay(t *testing.T) {
	for seed := range uint64(40) {
		state := seed + 1
		random := func(n int) int {
			state = state*6364136223846793005 + 1442695040888963407
			return int((state >> 33) % uint64(n))
		}
		f, api, accounts := places(t)
		accounts = slices.DeleteFunc(accounts, func(a domain.Account) bool { return a.Currency != "USD" })
		all := []domain.Transaction{booked("early", "checking", on(1, 5), 100)}
		for i := range 40 {
			id, date := "r"+strconv.Itoa(i), on(1+time.Month(random(3)), 6+random(12))
			from, to := accounts[random(len(accounts))].ID, accounts[random(len(accounts))].ID
			if random(2) == 0 || from == to {
				all = append(all, booked(id, from, date, int64(random(90001)-50000)))
				continue
			}
			legs := sent(id, from, to, date, int64(1+random(50000)))
			if random(3) == 0 { // as it was written before transfers had a group
				legs[0].TransferGroupID, legs[1].TransferGroupID = "", ""
			}
			all = append(all, legs...)
		}
		kerneltest.Seed(t, f, kernel.Transactions, all...)
		p := page(t, api, march)
		flows(t, p)
		var debts, saved, things, left int64
		for _, a := range accounts {
			before := must[money.Money](t)(ledger.BalanceThrough(a, all, on(2, 28)))
			grew := must[money.Money](t)(ledger.BalanceThrough(a, all, on(3, 31))).Amount - before.Amount
			switch a.Type {
			case domain.TypeCreditCard, domain.TypeLineOfCredit, domain.TypeLoan, domain.TypePersonalLoan, domain.TypeMortgage, domain.TypeUtilities:
				debts += grew
			case domain.TypeSavings, domain.TypeInvestment, domain.TypeRetirement:
				saved += grew
			case domain.TypeProperty, domain.TypeVehicle, domain.TypeOther:
				things += grew
			default:
				left += grew
			}
		}
		if got, want := kept(t, p), fmt.Sprint(debts, saved, things, left); got != want {
			t.Errorf("seed %d: got %s, the balances say %s", seed, got, want)
		}
	}
}

// With rates that changed, sides that are missing, refunds and typed balances the balances say something else, and the
// parts still come to what was kept, in every month.
func TestPartsAlwaysComeToWhatWasKept(t *testing.T) {
	for seed := range uint64(30) {
		state := seed + 77
		random := func(n int) int {
			state = state*6364136223846793005 + 1442695040888963407
			return int((state >> 33) % uint64(n))
		}
		f, api, accounts := places(t)
		f.Broken("transfers without another side", integrity.CheckTransferOrphan)
		all := sent("alone", "checking", "savings", on(3, 2), 500)[:1]
		for i := range 40 {
			id, date := "r"+strconv.Itoa(i), on(1+time.Month(random(3)), 6+random(12))
			from, to := accounts[random(len(accounts))], accounts[random(len(accounts))]
			legs := sent(id, from.ID, to.ID, date, int64(1+random(50000)))
			if from.ID == to.ID || random(3) == 0 {
				legs = []domain.Transaction{booked(id, from.ID, date, int64(random(90001)-50000))}
				if random(6) == 0 {
					legs[0].BalanceCheckpointAt = date
				}
			}
			for j := range legs {
				legs[j].Amount.Currency = map[string]string{from.ID: from.Currency, to.ID: to.Currency}[legs[j].AccountID]
				legs[j].ExcludeFromReports = random(10) == 0
			}
			if len(legs) == 2 {
				legs[1].Date = legs[1].Date.AddDate(0, 0, random(4))
				if legs[0].Amount.Currency != legs[1].Amount.Currency {
					legs[1].Amount.Amount = int64(1 + random(50000))
				}
				if random(5) == 0 {
					legs = legs[random(2):][:1]
				}
			}
			all = append(all, legs...)
		}
		kerneltest.Seed(t, f, kernel.Transactions, all...)
		for month := time.January; month <= time.March; month++ {
			p := page(t, api, reports.View{Time: reports.Time{Kind: reports.Month, From: on(month, 1)}})
			flows(t, p)
			kept(t, p)
		}
	}
}
