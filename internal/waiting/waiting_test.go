// SPDX-License-Identifier: MIT

package waiting_test

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

var rates = currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}

func usd(amount int64) money.Money { return money.New(amount, "USD") }
func eur(amount int64) money.Money { return money.New(amount, "EUR") }

func on(day int) time.Time { return time.Date(2026, 3, day, 0, 0, 0, 0, time.UTC) }

func entry(id, from, to string, amount int64, day int) domain.Earmark {
	arrives := usd(amount)
	return domain.Earmark{ID: id, FromID: from, DestinationID: to, Amount: usd(amount), Currency: "USD", Arrives: &arrives, CreatedAt: on(day).Add(22 * time.Hour)}
}

// older is an entry from before the place of the money was kept.
func older(id, to string, amount int64, day int) domain.Earmark {
	return domain.Earmark{ID: id, DestinationID: to, Amount: usd(amount), Currency: "USD", CreatedAt: on(day)}
}

// coming are transfers of which only the side that brings the money is known.
func coming(all ...domain.Transaction) []waiting.Move {
	var out []waiting.Move
	for _, t := range all {
		out = append(out, waiting.Move{In: t})
	}
	return out
}

func none(string) money.Money { return money.Money{} }

func same(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %+v, want %+v", what, got, want)
	}
}

func TestLeavingCountsWhatIsDueOnce(t *testing.T) {
	all := []domain.Earmark{entry("a", "checking", "card", 30000, 1), entry("b", "checking", "card", 20000, 2),
		entry("c", "checking", "fund", 5000, 3), entry("d", "savings", "loan", 1000, 3), older("e", "card", 99900, 1)}
	due := func(from, to string) money.Money {
		return map[[2]string]money.Money{{"checking", "card"}: usd(4000), {"checking", "fund"}: eur(4000), {"savings", "loan"}: usd(2500)}[[2]string{from, to}]
	}
	got, err := waiting.Leaving(all, due)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "leaving", got, map[string]money.Money{"checking": usd(51000), "savings": usd(0)})
}

func TestTakenOffLeavesOutWhatStaysCash(t *testing.T) {
	spendable := func(id string) bool { return id == "checking" || id == "savings" }
	due := func(id string) money.Money {
		if id == "card" {
			return usd(2500)
		}
		return money.Money{}
	}
	abroad := entry("f", "savings", "depot", 12500, 2)
	arrives := eur(10000)
	abroad.Arrives = &arrives
	got, err := waiting.TakenOff([]domain.Earmark{entry("a", "checking", "card", 30000, 1), entry("b", "savings", "card", 10000, 1),
		entry("c", "checking", "savings", 7000, 1), entry("d", "locked", "card", 8000, 1), older("e", "card", 500, 1), abroad}, spendable, due)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "taken off", got, []money.Money{usd(37500), eur(10000)})

	got, err = waiting.TakenOff([]domain.Earmark{entry("a", "checking", "card", 2000, 1)}, spendable, due)
	if err != nil || got != nil {
		t.Errorf("the minimum covers it: got %v, %v", got, err)
	}
}

func TestArrivesKeepsTheRateOfItsDay(t *testing.T) {
	kept := entry("a", "checking", "depot", 1000, 1)
	arrives := eur(700)
	kept.Arrives = &arrives
	plain := older("b", "depot", 1000, 1)
	plain.Amount.Currency = ""
	for _, tt := range []struct {
		entry domain.Earmark
		code  string
		want  money.Money
		known bool
	}{{kept, "EUR", eur(700), true}, {plain, "EUR", eur(800), true}, {plain, "CHF", money.Zero("CHF"), false}} {
		got, known, err := waiting.Arrives(tt.entry, tt.code, rates)
		if err != nil || known != tt.known || got != tt.want {
			t.Errorf("%s in %s: got %v, %v, %v", tt.entry.ID, tt.code, got, known, err)
		}
	}
}

func TestTransfersMakeEntriesTrue(t *testing.T) {
	accounts := map[string]domain.Account{
		"checking": {ID: "checking", Currency: "USD"}, "fund": {ID: "fund", Currency: "USD"}, "depot": {ID: "depot", Currency: "CHF"},
		// What is owed on this one is above zero, so a payment is below.
		"card": {ID: "card", Currency: "USD", Class: domain.ClassLiability, LiabilitySign: domain.LiabilityPositiveOwed},
	}
	account := func(id string) (domain.Account, bool) { a, ok := accounts[id]; return a, ok }
	moves := func(to string, amount int64, day int) domain.Transaction {
		return domain.Transaction{AccountID: to, TransferAccountID: "checking", Amount: usd(amount), Date: on(day)}
	}
	newer := []domain.Earmark{entry("big", "checking", "card", 9000, 5), entry("small", "checking", "card", 5000, 3)}
	if got, err := waiting.Made(newer, coming(moves("card", -9000, 6)), account, rates); err != nil || !reflect.DeepEqual(got, []string{"big"}) {
		t.Errorf("a transfer of just as much: got %v, %v", got, err)
	}
	all := []domain.Earmark{entry("new", "checking", "card", 5000, 5), entry("old", "checking", "card", 9000, 3), entry("fund", "checking", "fund", 100, 3), older("chf", "depot", 1, 1)}
	spent, wrong := moves("card", -9000, 6), moves("card", -9000, 6)
	spent.TransferAccountID, wrong.Amount.Currency = "", "EUR"
	for name, tt := range map[string]struct {
		added []domain.Transaction
		want  []string
	}{
		"the oldest it covers":       {[]domain.Transaction{moves("card", -9000, 6)}, []string{"old"}},
		"just as much comes first":   {[]domain.Transaction{moves("card", -5000, 6)}, []string{"new"}},
		"two entries in one go":      {[]domain.Transaction{moves("card", -14000, 6)}, []string{"old", "new"}},
		"money counts once":          {[]domain.Transaction{moves("card", -13999, 6)}, []string{"old"}},
		"too little for the oldest":  {[]domain.Transaction{moves("card", -8999, 6)}, []string{"new"}},
		"two transfers, two entries": {[]domain.Transaction{moves("card", -9000, 6), moves("card", -9000, 6), moves("card", -9000, 6)}, []string{"old", "new"}},
		"before it was decided":      {[]domain.Transaction{moves("card", -9000, 4)}, []string{"old"}},
		"too early for all":          {[]domain.Transaction{moves("card", -9000, 2)}, nil},
		"money that goes out":        {[]domain.Transaction{moves("card", 9000, 6), moves("fund", -100, 6)}, nil},
		"no transfer":                {[]domain.Transaction{spent, wrong, moves("gone", 9000, 6)}, nil},
		"nobody knows how much":      {[]domain.Transaction{{AccountID: "depot", TransferAccountID: "checking", Amount: money.New(99, "CHF"), Date: on(9)}}, nil},
		"the same day":               {[]domain.Transaction{moves("fund", 100, 3)}, []string{"fund"}},
	} {
		got, err := waiting.Made(all, coming(tt.added...), account, rates)
		if err != nil {
			t.Fatal(err)
		}
		same(t, name, got, tt.want)
	}
}

func TestAmountsBeyondCountingAreAnError(t *testing.T) {
	all := []domain.Earmark{entry("a", "checking", "card", math.MaxInt64, 1), entry("b", "checking", "card", math.MaxInt64, 1)}
	if _, err := waiting.Leaving(all, func(string, string) money.Money { return money.Money{} }); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("leaving: %v", err)
	}
	if _, err := waiting.Leaving([]domain.Earmark{all[0], entry("b", "checking", "loan", 1, 1)}, func(string, string) money.Money { return money.Money{} }); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("leaving for two places: %v", err)
	}
	if _, err := waiting.TakenOff(all, func(id string) bool { return id == "checking" }, none); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("taken off: %v", err)
	}
	account := func(string) (domain.Account, bool) {
		return domain.Account{Currency: "USD", Class: domain.ClassLiability, LiabilitySign: domain.LiabilityPositiveOwed}, true
	}
	if _, err := waiting.Made(all, coming(domain.Transaction{AccountID: "card", TransferAccountID: "checking", Amount: usd(math.MinInt64), Date: on(3)}), account, rates); err == nil {
		t.Error("an amount without an opposite was compared")
	}
}

func TestCountsSkipsArchivedEndpointsAndReturnsWhenUnarchived(t *testing.T) {
	accounts := []domain.Account{
		{ID: "checking", Currency: "USD"},
		{ID: "savings", Currency: "USD", Archived: true},
		{ID: "card", Currency: "USD", Class: domain.ClassLiability, LiabilitySign: domain.LiabilityPositiveOwed},
		{ID: "old", Currency: "USD", Archived: true},
	}
	byID := map[string]domain.Account{}
	for _, a := range accounts {
		byID[a.ID] = a
	}
	lookup := func(id string) (domain.Account, bool) { a, ok := byID[id]; return a, ok }

	all := []domain.Earmark{
		entry("active", "checking", "card", 5000, 1),
		entry("to-archived", "checking", "savings", 2000, 1),
		entry("from-archived", "old", "card", 3000, 1),
		older("legacy-archived", "savings", 1000, 1),
		older("legacy-unknown", "gone", 1000, 1),
	}
	got := waiting.Active(all, accounts)
	want := []domain.Earmark{all[0], all[4]}
	same(t, "active earmarks", got, want)

	// A transfer into card must not consume the dormant earmark from the archived account.
	made, err := waiting.Made([]domain.Earmark{entry("from-archived", "old", "card", 3000, 1)},
		coming(domain.Transaction{AccountID: "card", TransferAccountID: "checking", Amount: usd(-3000), Date: on(2)}), lookup, rates)
	if err != nil || len(made) != 0 {
		t.Errorf("Made matched archived source earmark: %v, %v", made, err)
	}

	// Unarchiving brings the transfer back.
	accounts[1].Archived = false
	gotBack := waiting.Active(all, accounts)
	wantBack := []domain.Earmark{all[0], all[1], all[3], all[4]}
	same(t, "after unarchive", gotBack, wantBack)
}

func TestOpenSettlesFromTransferDayOnAndReturnsWhenRemoved(t *testing.T) {
	accounts := []domain.Account{
		{ID: "checking", Currency: "USD"},
		{ID: "card", Currency: "USD", Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed},
	}
	all := []domain.Earmark{entry("e1", "checking", "card", 500_00, 15)}
	future := []domain.Transaction{
		{ID: "t-in", AccountID: "card", TransferAccountID: "checking", Amount: usd(500_00), Date: on(25)},
	}
	// On March 15, the March 25 transfer has not arrived yet: earmark stays open.
	open15, err := waiting.Open(all, accounts, future, rates, on(15))
	if err != nil {
		t.Fatal(err)
	}
	same(t, "before transfer day", open15, all)

	// On March 25 (no write needed), the transfer settles the earmark.
	open25, err := waiting.Open(all, accounts, future, rates, on(25))
	if err != nil {
		t.Fatal(err)
	}
	same(t, "on transfer day", open25, []domain.Earmark{})

	// Ending or removing the transfer brings the earmark back.
	ended := []domain.Transaction{
		{ID: "t-in", AccountID: "card", TransferAccountID: "", Amount: usd(500_00), Date: on(25)},
	}
	openEnded, err := waiting.Open(all, accounts, ended, rates, on(25))
	if err != nil {
		t.Fatal(err)
	}
	same(t, "after transfer ended", openEnded, all)
}

func TestWhatWasThereAlreadyCarriesNothingOut(t *testing.T) {
	place := domain.Account{ID: "card", Currency: "USD", Class: domain.ClassLiability, LiabilitySign: domain.LiabilityPositiveOwed}
	pays := func(id string, amount int64, day int) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "card", TransferAccountID: "checking", Amount: usd(amount), Date: on(day)}
	}
	alone, elsewhere := pays("alone", -100, 15), pays("elsewhere", -100, 15)
	alone.TransferAccountID, elsewhere.AccountID = "", "loan"
	known := waiting.Known(place, nil, []domain.Transaction{pays("today", -200, 15), pays("before", -200, 1), pays("ahead", -200, 16),
		pays("bought", 300, 15), pays("nothing", 0, 15), alone, elsewhere}, rates, on(15).Add(20*time.Hour))
	same(t, "known", known, []string{"alone", "before", "today"})
	same(t, "known a month later", waiting.Known(place, nil, []domain.Transaction{pays("long ago", -200, 1)}, rates, on(1).AddDate(0, 0, 32)), []string(nil))

	account := func(id string) (domain.Account, bool) {
		return map[string]domain.Account{"card": place, "checking": {ID: "checking", Currency: "USD"}}[id], true
	}
	decided := entry("e", "checking", "card", 200, 15)
	decided.KnownTxnIDs = known
	moved := pays("before", -200, 17) // the date was corrected
	for name, tt := range map[string]struct {
		transfer domain.Transaction
		want     []string
	}{
		"one that was there":          {pays("today", -200, 15), nil},
		"one that was there, later":   {moved, nil},
		"one that came the same day":  {pays("new", -200, 15), []string{"e"}},
		"one that was dated ahead":    {pays("ahead", -200, 16), []string{"e"}},
		"a new one of the day before": {pays("new", -200, 14), nil},
	} {
		got, err := waiting.Made([]domain.Earmark{decided}, coming(tt.transfer), account, rates)
		if err != nil {
			t.Fatal(err)
		}
		same(t, name, got, tt.want)
	}
}

func TestOneInAnotherCurrencyThanItsAccountDoesNotCount(t *testing.T) {
	accounts := []domain.Account{{ID: "dollars", Currency: "USD"}, {ID: "euros", Currency: "EUR"}}
	euros, dollars := money.New(90, "EUR"), money.New(100, "USD")
	for name, c := range map[string]struct {
		e    domain.Earmark
		want bool
	}{
		"as it is made":       {domain.Earmark{FromID: "dollars", DestinationID: "euros", Amount: dollars, Arrives: &euros}, true},
		"of an earlier app":   {domain.Earmark{DestinationID: "euros", Amount: dollars}, true},
		"of an even earlier":  {domain.Earmark{FromID: "dollars", DestinationID: "euros", Amount: money.Money{Amount: 5}, Currency: "USD"}, true},
		"an account is gone":  {domain.Earmark{FromID: "x", DestinationID: "y", Amount: dollars, Arrives: &euros}, true},
		"the amount is wrong": {domain.Earmark{FromID: "dollars", DestinationID: "euros", Amount: euros, Arrives: &euros}, false},
	} {
		if got := len(waiting.Active([]domain.Earmark{c.e}, accounts)) == 1; got != c.want {
			t.Errorf("%s: counts = %v", name, got)
		}
	}
}

// Two entries for one place that say different currencies are two amounts, and no reason to know nothing.
func TestMoneyForOnePlaceInTwoCurrencies(t *testing.T) {
	euros := money.New(90, "EUR")
	all := []domain.Earmark{{ID: "a", FromID: "cash", DestinationID: "fund", Amount: usd(100)}, {ID: "b", FromID: "cash", DestinationID: "fund", Amount: usd(100), Arrives: &euros},
		{ID: "c", FromID: "other", DestinationID: "fund", Amount: usd(50)}}
	got, err := waiting.TakenOff(all, func(id string) bool { return id != "fund" }, func(string) money.Money { return usd(30) })
	if err != nil || !reflect.DeepEqual(got, []money.Money{usd(120), euros}) {
		t.Errorf("got %v, %v", got, err)
	}
}
