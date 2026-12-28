// SPDX-License-Identifier: MIT

package credit_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func usd(amount int64) money.Money { return money.New(amount, "USD") }

func on(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func card(id string, owed, limit int64) domain.Account {
	return domain.Account{ID: id, Name: "The " + id, OwnerID: "sam", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
		OpeningBalance: usd(-owed), LiabilitySign: domain.LiabilityNegativeOwed, CreditLimit: usd(limit)}
}

func with(account domain.Account, change func(*domain.Account)) domain.Account {
	change(&account)
	return account
}

func in(code string, account domain.Account) domain.Account {
	account.Currency, account.OpeningBalance.Currency, account.CreditLimit.Currency = code, code, code
	return account
}

func household(t *testing.T, accounts ...domain.Account) (*kerneltest.Fixture, credit.API) {
	t.Helper()
	f := kerneltest.New(t, func(cfg *kernel.Config) {
		cfg.Reactions, cfg.Invariants = credit.Reactions(), credit.Invariants()
	})
	f.Clock.Set(time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "sam", Name: "Sam"}, domain.Member{ID: "kim", Name: "Kim"})
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(90000_00)})
	kerneltest.Seed(t, f, kernel.Accounts, accounts...)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2})})
	}}); err != nil {
		t.Fatal(err)
	}
	return f, credit.New(f.Kernel)
}

func page(t *testing.T, api credit.API, member string) credit.Page {
	t.Helper()
	got, err := api.Page(t.Context(), credit.View{MemberID: member})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func pay(t *testing.T, f *kerneltest.Fixture, id, to string, day time.Time, amount int64) {
	t.Helper()
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: id + "-out", AccountID: "checking", Date: day, Amount: usd(-amount), TransferAccountID: to, TransferGroupID: id},
		domain.Transaction{ID: id, AccountID: to, Date: day, Amount: usd(amount), TransferAccountID: "checking", TransferGroupID: id})
}

func TestCards(t *testing.T) {
	f, api := household(t,
		card("within", 300_00, 1000_00), card("above", 300_01, 1000_00), card("full", 1000_00, 1000_00),
		card("over", 1000_01, 1000_00), card("little", 1, 1000_00), card("bare", 85_00, 0), card("favor", 100_00, 1000_00),
		in("JPY", card("yen", 500, 1000)),
		with(card("mixed", 100_00, 0), func(a *domain.Account) { a.CreditLimit = money.New(500_00, "CHF") }),
		with(card("euro", 100_00, 0), func(a *domain.Account) { a.CreditLimit, a.StatementDay = money.New(500_00, "EUR"), 20 }),
		with(card("gone", 100_00, 500_00), func(a *domain.Account) { a.Archived = true }),
		with(card("line", 100_00, 500_00), func(a *domain.Account) { a.Type = domain.TypeLineOfCredit }))
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "refund", AccountID: "favor", Date: on(2026, 6, 1), Amount: usd(120_00), Desc: "Refund"},
		domain.Transaction{ID: "later", AccountID: "within", Date: on(2026, 6, 21), Amount: usd(-500_00), Desc: "Later"})
	var got []string
	for _, c := range page(t, api, "").Cards {
		if c.Target != 30 {
			t.Errorf("target %d", c.Target)
		}
		got = append(got, fmt.Sprintf("%s %s %d%% owed %d favor %d limit %d excess %d pay %d %v", c.AccountID, c.State, c.Percent, c.Owed.Amount, c.Favor.Amount, c.Limit.Amount, c.Excess.Amount, c.Pay.Amount, c.Missing))
	}
	want := []string{
		"over over 101% owed 100001 favor 0 limit 100000 excess 1 pay 70001 []",
		"full above 100% owed 100000 favor 0 limit 100000 excess 0 pay 70000 []",
		"above above 31% owed 30001 favor 0 limit 100000 excess 0 pay 1 []",
		"within within 30% owed 30000 favor 0 limit 100000 excess 0 pay 0 []",
		"euro within 10% owed 10000 favor 0 limit 100000 excess 0 pay 0 []",
		"little within 1% owed 1 favor 0 limit 100000 excess 0 pay 0 []",
		"favor inFavor 0% owed 0 favor 2000 limit 100000 excess 0 pay 0 []",
		"bare noLimit 0% owed 8500 favor 0 limit 0 excess 0 pay 0 []",
		"mixed noRate 0% owed 10000 favor 0 limit 0 excess 0 pay 0 [CHF]",
		"yen above 50% owed 500 favor 0 limit 1000 excess 0 pay 200 []",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
	if closes := page(t, api, "").Cards[4].Closes; !closes.Equal(on(2026, 6, 20)) {
		t.Errorf("closes %v", closes)
	}
}

func TestAnswers(t *testing.T) {
	yen := in("JPY", card("yen", 500, 1000))
	for name, tc := range map[string]struct {
		cards []domain.Account
		want  credit.Answer
	}{
		"high": {[]domain.Account{card("a", 580_00, 1000_00), card("b", 0, 1000_00), card("c", 85_00, 0)},
			credit.Answer{Case: credit.High, Percent: 29, Owed: kernel.Total{Amount: usd(665_00)}, Pay: kernel.Total{Amount: usd(280_00)}, PayExact: usd(280_00), Above: 1, AboveCard: "The a", NoLimit: 1, NoLimitCard: "The c"}},
		"two above": {[]domain.Account{card("a", 580_00, 1000_00), in("EUR", card("b", 400_00, 1000_00)), yen},
			credit.Answer{Case: credit.High, Percent: 46, Owed: kernel.Total{Amount: usd(1380_00), Missing: []string{"JPY"}}, Pay: kernel.Total{Amount: usd(480_00)}, Above: 2, Missing: []string{"JPY"}}},
		"one in euros": {[]domain.Account{in("EUR", card("b", 400_00, 1000_00))},
			credit.Answer{Case: credit.High, Percent: 40, Owed: kernel.Total{Amount: usd(800_00)}, Pay: kernel.Total{Amount: usd(200_00)}, PayExact: money.New(100_00, "EUR"), Above: 1, AboveCard: "The b"}},
		"low": {[]domain.Account{card("a", 300_00, 1000_00), card("b", 10_00, 1000_00)},
			credit.Answer{Case: credit.Low, Percent: 16, Owed: kernel.Total{Amount: usd(310_00)}, Pay: kernel.Total{Amount: usd(0)}}},
		"nothing": {[]domain.Account{card("a", 0, 1000_00), card("b", 0, 0), card("c", 0, 0)},
			credit.Answer{Case: credit.Nothing, Owed: kernel.Total{Amount: usd(0)}, Pay: kernel.Total{Amount: usd(0)}, NoLimit: 2}},
		"no limits": {[]domain.Account{card("a", 85_00, 0)},
			credit.Answer{Case: credit.NoLimits, Owed: kernel.Total{Amount: usd(85_00)}, Pay: kernel.Total{Amount: usd(0)}, NoLimit: 1, NoLimitCard: "The a"}},
		"no rate": {[]domain.Account{yen, card("a", 85_00, 0)},
			credit.Answer{Case: credit.NeedsRate, Owed: kernel.Total{Amount: usd(85_00), Missing: []string{"JPY"}}, Pay: kernel.Total{Amount: usd(0)}, NoLimit: 1, NoLimitCard: "The a", Missing: []string{"JPY"}}},
	} {
		t.Run(name, func(t *testing.T) {
			_, api := household(t, tc.cards...)
			if got := page(t, api, "").Answer; !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestWeakCurrencyCardUtilizationDoesNotCollapseToZero(t *testing.T) {
	f, api := household(t, in("VND", card("vnd", 50, 100)))
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"VND": 0.00004, "CLP": 0.0001})})
	}}); err != nil {
		t.Fatal(err)
	}
	ans := page(t, api, "").Answer
	if ans.Case != credit.High || ans.Percent != 50 || ans.Above != 1 || ans.PayExact != money.New(20, "VND") {
		t.Fatalf("single weak-currency card: got %+v, want Case=high Percent=50 Above=1 PayExact=20 VND", ans)
	}
	// Add a second weak-currency card (40/40 CLP -> $0.004 rounds to $0.00):
	// total exact owed = 50*0.00004 + 40*0.0001 = 0.006 USD; total exact limit = 100*0.00004 + 40*0.0001 = 0.008 USD -> 75%.
	// total exact paydown = 20*0.00004 + 28*0.0001 = 0.0036 USD -> rounds up to $0.01 (never $0.00).
	kerneltest.Seed(t, f, kernel.Accounts, in("CLP", card("clp", 40, 40)))
	ans = page(t, api, "").Answer
	if ans.Case != credit.High || ans.Percent != 75 || ans.Above != 2 || ans.Pay.Amount != usd(1) {
		t.Fatalf("two weak-currency cards: got %+v, want Case=high Percent=75 Above=2 Pay=$0.01", ans)
	}
	// Boundary check: 301/1000 VND (30.1%) must never round down to 30% (Target), 1/1000 VND must be 1%, 1001/1000 VND must be 101%.
	for _, tc := range []struct {
		owed, lim int64
		want      int
	}{{1, 1000, 1}, {301, 1000, 31}, {1001, 1000, 101}} {
		f2, api2 := household(t, in("VND", card("edge", tc.owed, tc.lim)))
		if _, err := f2.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"VND": 0.000001})})
		}}); err != nil {
			t.Fatal(err)
		}
		if got := page(t, api2, "").Answer.Percent; got != tc.want {
			t.Errorf("VND %d/%d: got %d%%, want %d%%", tc.owed, tc.lim, got, tc.want)
		}
	}
}

// The share is worked out before anything is rounded. Of two cards in a weak currency, the 80 dong that
// are owed are $0.0032 and round to nothing, while the limits do not: "high" stood beside 0%.
func TestTheShareIsExactWhenWhatIsOwedRoundsToNothing(t *testing.T) {
	for _, c := range []struct {
		rate  float64
		cards [][2]int64 // owed and limit
		want  int
	}{
		{0.00004, [][2]int64{{80, 100}, {0, 1000}}, 7},    // 80 of 1,100
		{0.00004, [][2]int64{{80, 100}, {0, 100_000}}, 1}, // something is never nothing
		{0.00004, [][2]int64{{130, 200}, {130, 200}}, 65}, // each rounds up to a cent, 100% before
	} {
		var all []domain.Account
		for i, one := range c.cards {
			all = append(all, in("VND", card(string(rune('a'+i)), one[0], one[1])))
		}
		f, api := household(t, all...)
		if _, err := f.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"VND": c.rate})})
		}}); err != nil {
			t.Fatal(err)
		}
		if got := page(t, api, "").Answer; got.Case != credit.High || got.Percent != c.want {
			t.Errorf("%v: %s with %d%%, want high with %d%%", c.cards, got.Case, got.Percent, c.want)
		}
	}
	// A card in the household's own currency beside one in a weak one.
	f, api := household(t, card("usd", 40, 100), in("VND", card("vnd", 100, 200)))
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"VND": 0.004})})
	}}); err != nil {
		t.Fatal(err)
	}
	if got := page(t, api, "").Answer; got.Percent != 44 { // $0.40 + $0.40 of $1.00 + $0.80
		t.Errorf("two currencies: %d%%, want 44%%", got.Percent)
	}
}

func TestABalanceThatIsNotKnown(t *testing.T) {
	f, api := household(t, card("a", 100_00, 1000_00), card("b", 100_00, 1000_00))
	f.Broken("an amount in another currency than its account", integrity.CheckCurrencyMismatch)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "x", AccountID: "a", Date: on(2026, 5, 1), Amount: money.New(-5, "EUR")})
	got := page(t, api, "")
	if !reflect.DeepEqual(got.Answer, credit.Answer{Case: credit.Unknown, Card: "The a"}) || len(got.History.Points) != 0 ||
		got.Cards[1].State != credit.Unbalanced || got.Cards[1].Owed != (money.Money{}) || len(got.Concerns) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestWhoseCards(t *testing.T) {
	f, api := household(t, card("sams", 1, 100_00),
		with(card("kims", 1, 100_00), func(a *domain.Account) { a.OwnerID = "kim" }),
		with(card("ours", 1, 100_00), func(a *domain.Account) { a.OwnerID = domain.GroupOwnerID }))
	for member, want := range map[string][]string{"": {"kims", "ours", "sams"}, "sam": {"ours", "sams"}, "kim": {"kims", "ours"}} {
		got := page(t, api, member)
		var ids []string
		for _, c := range got.Cards {
			ids = append(ids, c.AccountID)
		}
		if !slices.Equal(ids, want) || (got.Member == "") != (member == "") || len(got.Payments.Cards) != len(want) {
			t.Errorf("%q: %q, %q", member, ids, got.Member)
		}
	}
	if _, err := api.Page(t.Context(), credit.View{MemberID: "nobody"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a member that does not exist: %v", err)
	}
	f.Identity.Become(domain.RoleViewer)
	if got := page(t, api, ""); got.CanEdit || got.CanPay || len(got.Cards) != 3 {
		t.Errorf("a viewer sees %+v", got)
	}
	_, api = household(t)
	if got := page(t, api, "sam"); !reflect.DeepEqual(got, credit.Page{Today: on(2026, 6, 20), CanEdit: true, CanPay: true, Member: "Sam"}) {
		t.Errorf("without cards %+v", got)
	}
}

func TestPayments(t *testing.T) {
	due := func(id string, day int) domain.Account {
		return with(card(id, 500_00, 5000_00), func(a *domain.Account) { a.DueDayOfMonth = day })
	}
	f, api := household(t, due("late", 10), due("paid", 15), card("dayless", 500_00, 5000_00), due("new", 12))
	buy := func(id, account string, day time.Time) {
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: id, AccountID: account, Date: day, Amount: usd(-10_00), Desc: "Lunch"})
	}
	buy("l1", "late", on(2026, 1, 20))
	buy("p1", "paid", on(2026, 3, 1))
	buy("n1", "new", on(2026, 6, 14))
	pay(t, f, "late feb", "late", on(2026, 2, 8), 20_00)
	pay(t, f, "late apr", "late", on(2026, 4, 9), 20_00)
	pay(t, f, "late may", "late", on(2026, 5, 13), 20_00) // booked some days later
	pay(t, f, "paid apr", "paid", on(2026, 4, 10), 20_00)
	pay(t, f, "paid may", "paid", on(2026, 5, 15), 20_00)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "paid jun", AccountID: "checking", BillAccountID: "paid", Date: on(2026, 6, 14), Amount: usd(-20_00), Desc: "Card bill"},
		domain.Transaction{ID: "refund", AccountID: "late", Date: on(2026, 6, 9), Amount: usd(5_00), Desc: "Lunch"})
	got := page(t, api, "")
	var lines []string
	for _, c := range got.Payments.Cards {
		line := fmt.Sprintf("%s %v %d/%d", c.AccountID, c.HasDay, c.Paid, c.Judged)
		for _, m := range c.Missed {
			line += " " + m.Due.Format("Jan 2") + " from " + m.From.Format("Jan 2") + " to " + m.To.Format("Jan 2")
		}
		lines = append(lines, line)
	}
	slices.Sort(lines)
	want := []string{"dayless false 0/0", "late true 3/5 Jun 10 from May 16 to Jun 15 Mar 10 from Feb 16 to Mar 15", "new true 0/0", "paid true 3/3"}
	if !slices.Equal(lines, want) {
		t.Errorf("got\n%q\nwant\n%q", lines, want)
	}
	if p := got.Payments; p.Paid != 6 || p.Judged != 8 || p.Months != 5 {
		t.Errorf("%d of %d in %d months", p.Paid, p.Judged, p.Months)
	}
}

func TestPaymentsThatNeedAWord(t *testing.T) {
	due := func(id string, day int) domain.Account {
		return with(card(id, 500_00, 5000_00), func(a *domain.Account) { a.DueDayOfMonth = day })
	}
	f, api := household(t, due("a", 10), due("open", 18), due("next", 25))
	for _, id := range []string{"a", "open", "next"} {
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "buy " + id, AccountID: id, Date: on(2026, 3, 1), Amount: usd(-40_00), Payee: "Shoe Shop"})
	}
	pay(t, f, "apr", "a", on(2026, 4, 13), 20_00)
	pay(t, f, "may", "open", on(2026, 5, 18), 20_00)
	in := func(id, account string, day time.Time, minor int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: account, Date: day, Amount: usd(minor), Payee: "Somebody"}
	}
	kerneltest.Seed(t, f, kernel.Transactions, in("jun", "a", on(2026, 6, 9), 5_00), in("may in", "a", on(2026, 5, 9), 7_00), in("soon", "next", on(2026, 6, 19), 9_00))
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.RefundLink("buy a", "may in", on(2026, 5, 9)))
	got := page(t, api, "")
	lines := map[string]credit.CardPayments{}
	for _, c := range got.Payments.Cards {
		lines[c.AccountID] = c
	}
	// June cannot be told, May was missed because the money is a refund, and April was booked later.
	june := credit.Credit{TransactionID: "jun", Name: "Somebody", Day: on(2026, 6, 9), Amount: usd(5_00)}
	want := credit.CardPayments{AccountID: "a", Name: "The a", HasDay: true, Paid: 1, Judged: 2,
		Missed: []credit.Missed{{Due: on(2026, 5, 10), From: on(2026, 4, 16), To: on(2026, 5, 15)}},
		After:  []credit.After{{Due: on(2026, 4, 10), Booked: on(2026, 4, 13), Days: 3}},
		Unsure: []credit.Unsure{{Due: on(2026, 6, 10), From: on(2026, 5, 16), To: on(2026, 6, 15), Credits: []credit.Credit{june}}}}
	if !reflect.DeepEqual(lines["a"], want) {
		t.Errorf("got  %+v\nwant %+v", lines["a"], want)
	}
	// A payment for June 18 may still be booked, so it is not counted.
	if open := lines["open"]; open.Paid != 1 || open.Judged != 2 || len(open.Missed) != 1 {
		t.Errorf("%+v", open)
	}
	if got.Payments.Unsure != 1 {
		t.Errorf("%d cannot be told", got.Payments.Unsure)
	}
	for _, c := range got.Cards {
		soon := []credit.Credit{{TransactionID: "soon", Name: "Somebody", Day: on(2026, 6, 19), Amount: usd(9_00)}}
		if c.AccountID == "next" && (c.DuePaid || !reflect.DeepEqual(c.DueUnsure, soon)) || c.AccountID != "next" && c.DueUnsure != nil {
			t.Errorf("%s: %v %+v", c.AccountID, c.DuePaid, c.DueUnsure)
		}
	}
}

func TestWhatIsDueNext(t *testing.T) {
	due := func(id string, owed int64, day int, least int64) domain.Account {
		return with(card(id, owed, 5000_00), func(a *domain.Account) { a.DueDayOfMonth, a.MinPayment = day, usd(least) })
	}
	f, api := household(t, due("today", 500_00, 20, 25_00), due("paid", 500_00, 25, 25_00), due("small", 10_00, 19, 25_00), due("open", 500_00, 31, 0),
		due("dayless", 500_00, 0, 25_00), due("nothing", 0, 25, 25_00), due("wrong", 500_00, 25, 25_00), due("itself", 0, 26, 30_00))
	// Nothing is owed on it, so the app does not pay the 30.00 either.
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "r", Label: "Pay the card", AccountID: "checking", Amount: usd(-30_00), Cadence: domain.CadenceMonthly, NextDue: on(2026, 6, 26), Autopost: true})
	pay(t, f, "p", "paid", on(2026, 6, 18), 30_00)
	f.Broken("an amount in another currency than its account", integrity.CheckCurrencyMismatch)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "x", AccountID: "wrong", Date: on(2026, 5, 1), Amount: money.New(-5, "EUR")})
	got := make(map[string]string)
	for _, c := range page(t, api, "").Cards {
		least := "-"
		if c.DueLeast != nil {
			least = c.DueLeast.String()
		}
		if !c.Due.IsZero() {
			got[c.AccountID] = fmt.Sprint(c.Due.Format(time.DateOnly), " ", c.DuePaid, " ", least)
		}
	}
	full, small := usd(25_00), usd(10_00)
	want := map[string]string{"today": "2026-06-20 false " + full.String(), "paid": "2026-06-25 true " + full.String(), "small": "2026-07-19 false " + small.String(),
		"open": "2026-06-30 false -", "wrong": "2026-06-25 false " + full.String()}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%v\nwant\n%v", got, want)
	}
}

// Credit said "No payment for The card was found for June 10" also about a payment that Bills had as paid, and offered
// to pay with an empty amount. It names the payments that are late by the rule of Bills, with what is left to pay.
func TestLatePaymentsOfCards(t *testing.T) {
	due := func(id string, day int) domain.Account {
		return with(card(id, 500_00, 5000_00), func(a *domain.Account) { a.DueDayOfMonth, a.MinPayment = day, usd(25_00) })
	}
	f, api := household(t, due("later", 10), due("first", 5), due("booked", 18), due("done", 10))
	for _, id := range []string{"later", "first", "booked", "done"} {
		pay(t, f, "apr "+id, id, on(2026, 4, 3), 25_00)
		pay(t, f, "may "+id, id, on(2026, 5, 3), 25_00)
	}
	pay(t, f, "jun done", "done", on(2026, 6, 9), 25_00)
	got := page(t, api, "")
	late := func(id string, day int) credit.Late {
		return credit.Late{BillID: id, ToDebt: true, DebtID: id, Name: "The " + id, Day: on(2026, 6, day), Amount: usd(25_00)}
	}
	if want := []credit.Late{late("first", 5), late("later", 10)}; !reflect.DeepEqual(got.Late, want) {
		t.Errorf("got  %+v\nwant %+v", got.Late, want)
	}
	for _, c := range got.Cards {
		if named := slices.ContainsFunc(got.Late, func(l credit.Late) bool { return l.DebtID == c.AccountID }); named != (len(c.Late) == 1) {
			t.Errorf("the row of %s has %+v", c.AccountID, c.Late)
		}
	}
}

func TestConcernsAreInOrder(t *testing.T) {
	_, api := household(t, card("little", 1010_00, 1000_00), card("much", 1200_00, 1000_00), in("JPY", card("yen", 3000, 1000)))
	var got []string
	for _, c := range page(t, api, "").Concerns {
		got = append(got, string(c.Kind)+" "+c.AccountID)
	}
	if want := []string{"overLimit much", "overLimit little", "overLimit yen"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if c := page(t, api, "").Concerns[0]; c.Amount != usd(200_00) || c.Limit != usd(1000_00) || c.Pay != usd(900_00) {
		t.Errorf("%+v", c)
	}
}

func TestHistory(t *testing.T) {
	f, api := household(t, card("a", 0, 1000_00), card("b", 0, 2000_55), card("bare", 700_00, 0))
	if got := page(t, api, "").History; len(got.Points) != 0 || got.LeftOut != 1 || got.Way != credit.Same {
		t.Errorf("nothing was owed: %+v", got)
	}
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "1", AccountID: "a", Date: on(2025, 1, 5), Amount: usd(-50_00), Desc: "Old"},
		domain.Transaction{ID: "2", AccountID: "a", Date: on(2025, 1, 6), Amount: usd(50_00), Desc: "Old refund"},
		domain.Transaction{ID: "3", AccountID: "a", Date: on(2026, 4, 5), Amount: usd(-400_00), Desc: "Bed"},
		domain.Transaction{ID: "4", AccountID: "b", Date: on(2026, 5, 31), Amount: usd(-50_00), Desc: "Lamp"},
		domain.Transaction{ID: "5", AccountID: "bare", Date: on(2026, 5, 31), Amount: usd(-50_00), Desc: "Lamp"})
	pay(t, f, "6", "a", on(2026, 6, 2), 300_00)
	got := page(t, api, "").History
	target := usd(900_16) // 30% of $3,000.55 is $900.165
	want := credit.History{Points: []credit.Point{{Day: on(2026, 4, 30), Owed: usd(400_00), Target: target}, {Day: on(2026, 5, 31), Owed: usd(450_00), Target: target}, {Day: on(2026, 6, 20), Owed: usd(150_00), Target: target}},
		Way: credit.Less, Change: usd(250_00), Since: on(2026, 4, 30), LeftOut: 1}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "7", AccountID: "b", Date: on(2026, 6, 5), Amount: usd(-900_00), Desc: "Bike"})
	if got := page(t, api, "").History; got.Way != credit.More || got.Change != usd(650_00) {
		t.Errorf("more %+v", got)
	}
}

func TestAmountsTooLargeToAddUpAreAnError(t *testing.T) {
	const most = 1<<63 - 1
	for name, cards := range map[string][]domain.Account{
		"owed":   {card("a", most, 100), card("b", most, 100)},
		"limits": {card("a", 1, most), card("b", 1, most)},
		"base":   {in("EUR", card("a", most, 100))},
		"limit":  {with(card("a", 1, 0), func(a *domain.Account) { a.CreditLimit = money.New(most, "EUR") })},
	} {
		f, api := household(t, cards...)
		if name == "owed" {
			f.Broken("balances beyond what can be added up", integrity.CheckNetWorth)
		}
		if got, err := api.Page(t.Context(), credit.View{}); err == nil {
			t.Errorf("%s: %+v", name, got.Answer)
		}
	}
}

func TestEmptyHousehold(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC))
	api := credit.New(f.Kernel)
	got, err := api.Page(t.Context(), credit.View{})
	if err != nil || !reflect.DeepEqual(got, credit.Page{Today: on(2026, 6, 20), CanEdit: true, CanPay: true}) {
		t.Errorf("owner: %+v, %v", got, err)
	}
	if _, err := api.Page(t.Context(), credit.View{MemberID: "nobody"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("unknown member: %v", err)
	}
	f.Identity.Become(domain.RoleViewer)
	if got, err := api.Page(t.Context(), credit.View{}); err != nil || got.CanEdit || got.CanPay || len(got.Cards) != 0 {
		t.Errorf("viewer: %+v, %v", got, err)
	}
}
