// SPDX-License-Identifier: MIT

package mainmoney_test

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/mainmoney"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A household counted in dollars. An older holding or sale in an account in dollars is in dollars. In any other
// account nobody knows, and what is kept is that it was entered while the household counted in dollars.
func TestHoldingsAndSalesNameTheirCurrency(t *testing.T) {
	for name, tt := range map[string]struct {
		currency, entered, account string
		wantCurrency, wantEntered  string
	}{
		"in an account in dollars":     {"", "", "USD", "USD", ""},
		"in an account in euros":       {"", "", "EUR", "", "USD"},
		"with an account that is gone": {"", "", "", "USD", ""},
		"named already":                {"EUR", "", "USD", "EUR", ""},
		"asked about since yen":        {"", "JPY", "USD", "", "JPY"},
	} {
		changed := tt.currency != tt.wantCurrency || tt.entered != tt.wantEntered
		details := domain.HoldingDetails{Currency: tt.currency, Entered: tt.entered}
		h, did := mainmoney.Holding(domain.Holding{ID: "h", CostBasisMinor: 100, HoldingDetails: details}, tt.account, "USD")
		if h.Currency != tt.wantCurrency || h.Entered != tt.wantEntered || h.CostBasisMinor != 100 || did != changed {
			t.Errorf("%s: holding %+v, changed %v", name, h.HoldingDetails, did)
		}
		closed := &domain.Holding{ID: "h"}
		in := domain.RealizedSale{ID: "s", GainMinor: 5, SaleDetails: domain.SaleDetails{Currency: tt.currency, Entered: tt.entered, Closed: closed}}
		s, did := mainmoney.Sale(in, tt.account, "USD")
		if s.Currency != tt.wantCurrency || s.Entered != tt.wantEntered || s.GainMinor != 5 || !did {
			t.Errorf("%s: sale %+v, changed %v", name, s.SaleDetails, did)
		}
		if s.Closed.Currency != tt.wantCurrency || s.Closed.Entered != tt.wantEntered || closed.Currency != "" || closed.Entered != "" {
			t.Errorf("%s: the holding that it closed %+v, and the one it was given %+v", name, s.Closed.HoldingDetails, closed.HoldingDetails)
		}
		if again, did := mainmoney.Sale(s, tt.account, "EUR"); did || !reflect.DeepEqual(again, s) {
			t.Errorf("%s: another change of the main currency writes %+v", name, again.SaleDetails)
		}
	}
}

// inDollars is a household that counts in dollars and says nothing of an earlier currency. It has a rate for the yen, and
// an account in euros.
func inDollars() mainmoney.Old {
	return mainmoney.OldIn(currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"JPY": 0.01})}, nil,
		[]domain.Account{{ID: "us", Currency: "USD"}, {ID: "eu", Currency: "EUR"}})
}

func TestOtherRecordsNameTheirCurrency(t *testing.T) {
	bare, usd := money.Money{Amount: 5}, money.New(5, "USD")
	eur := money.New(5, "EUR")
	if a, did := mainmoney.Account(domain.Account{OpeningBalance: bare}, "USD"); a.Currency != "USD" || a.OpeningBalance != usd || !did {
		t.Errorf("account %+v", a)
	}
	if a, did := mainmoney.Account(domain.Account{Currency: "EUR"}, "USD"); a.Currency != "EUR" || did {
		t.Errorf("account %+v", a)
	}
	split := domain.Transaction{AccountID: "eu", Amount: bare, Splits: []domain.CategorySplit{{Amount: bare}}}
	if e, did := inDollars().Entry(split); e.Amount != eur || e.Splits[0].Amount != eur || split.Splits[0].Amount != bare || !did {
		t.Errorf("entry %+v", e)
	}
	if e, did := inDollars().Entry(domain.Transaction{Amount: eur}); e.Amount != eur || did {
		t.Errorf("entry %+v", e)
	}
	same := func(what string, got *money.Money, want bool) {
		t.Helper()
		if (got != nil) != want || got != nil && *got != usd {
			t.Errorf("%s: assumed %v, want it %v", what, got, want)
		}
	}
	b, did := inDollars().Budget(domain.Budget{Limit: bare, TargetAmount: bare})
	if b.Limit != usd || !did {
		t.Errorf("budget %+v", b)
	}
	same("a budget", b.Assumed, true)
	if b, did := inDollars().Budget(domain.Budget{Limit: eur}); b.Limit != eur || did || b.Assumed != nil {
		t.Errorf("budget %+v", b)
	}
	for _, c := range []struct {
		account string
		in      money.Money
		want    money.Money
		assumed bool
	}{{"", bare, usd, true}, {"us", bare, usd, false}, {"eu", bare, usd, true}, {"us", eur, eur, false}, {"us", money.Money{}, money.Money{}, false}} {
		r, did := inDollars().Bill(domain.Recurring{AccountID: c.account, Amount: c.in})
		if r.Amount != c.want || did != (c.in != c.want) {
			t.Errorf("bill on %q: %+v", c.account, r.Amount)
		}
		same("a bill on "+c.account, r.Assumed, c.assumed)
	}
	e, did := inDollars().Earmark(domain.Earmark{DestinationID: "us", Amount: bare})
	if e.Amount != usd || e.Currency != "USD" || !did {
		t.Errorf("earmark %+v", e)
	}
	same("a transfer", e.Assumed, false)
	if e, did := inDollars().Earmark(domain.Earmark{Amount: bare, Currency: "EUR"}); e.Currency != "EUR" || did {
		t.Errorf("earmark %+v", e)
	}
	// A household that never had another currency, and one whose books say that it began in dollars, ask nothing.
	for name, old := range map[string]mainmoney.Old{
		"only dollars": mainmoney.OldIn(currency.Rates{Base: "USD"}, nil, nil),
		"told":         mainmoney.OldIn(currency.Rates{Base: "JPY", Past: []currency.Past{{Base: "USD"}}}, nil, nil),
	} {
		if b, _ := old.Budget(domain.Budget{Limit: bare}); b.Limit != usd || b.Assumed != nil {
			t.Errorf("%s: %+v", name, b)
		}
	}
}

func TestTemplatesNameTheirCurrency(t *testing.T) {
	raw := `{"items":[{"accountId":"eu","amountMinor":5},{"accountId":"gone","amountMinor":6,"id":"g","new":1.50},{"amountMinor":7,"currency":"JPY"},{"amountMinor":0}]}`
	want := `{"items":[{"accountId":"eu","amountMinor":5,"currency":"EUR"},{"accountId":"gone","amountMinor":6,"assumed":{"Amount":6,"Currency":"USD"},"currency":"USD","id":"g","new":1.50},{"amountMinor":7,"currency":"JPY"},{"amountMinor":0}]}`
	got, err := inDollars().Templates(raw)
	if err != nil || got != want {
		t.Errorf("%s, %v", got, err)
	}
	for _, same := range []string{want, "", "[]", `{"items":[3]}`} {
		if got, err := inDollars().Templates(same); err != nil || got != same {
			t.Errorf("%q became %q, %v", same, got, err)
		}
	}
	answered, err := mainmoney.Answer{Currency: "KWD", Then: "USD"}.Template(got, "g", nil)
	if err != nil || !strings.Contains(answered, `{"accountId":"gone","amountMinor":60,"currency":"KWD","id":"g","new":1.50}`) {
		t.Errorf("%s, %v", answered, err)
	}
}

// What a stored number means follows from the currency that it was stored in: 100000 stored as dollars was typed as
// 1,000.00.
func TestAnswers(t *testing.T) {
	list := func(all []mainmoney.Answer) string {
		var out []string
		for _, a := range all {
			minor, err := currency.Units(nil).Reread(100000, a.Then, a.Currency)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, money.FormatMinor(minor, currency.Decimals(a.Currency))+" "+a.Currency+" from "+a.Then)
		}
		return strings.Join(out, ", ")
	}
	known := []string{"EUR", "JPY", "KWD", "USD"}
	for _, c := range []struct {
		code, entered string
		told          bool
		want          string
	}{
		{"JPY", "USD", true, "1000 JPY from USD, 100000 JPY from JPY"},
		{"EUR", "USD", true, "1000.00 EUR from USD"},
		{"USD", "JPY", false, "1000.00 USD from USD, 100000.00 USD from JPY, 100.00 USD from KWD"},
		{"KWD", "USD", true, "1000.000 KWD from USD, 100.000 KWD from KWD"},
		{"JPY", "KWD", false, "100000 JPY from JPY, 100 JPY from KWD, 1000 JPY from EUR"},
	} {
		then := mainmoney.Then(c.code, c.entered, c.told, known)
		if got := list(mainmoney.Answers(c.code, then, nil)); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
		plain, ok := mainmoney.Answer{Currency: c.code}.Settled(then, nil)
		if ok != !strings.Contains(c.want, ",") || ok && plain.Then != c.entered {
			t.Errorf("%+v without Then: %+v, %v", c, plain, ok)
		}
	}
}

// Everything in a record goes along: what a budget had in other months and lent to others, and what a bill cost before.
func TestAnAnswerChangesTheWholeRecord(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	assumed := usd(500_00)
	b := domain.Budget{Limit: usd(500_00), Assumed: &assumed, TargetAmount: money.New(7, "EUR"), LimitHistory: map[string]int64{"a": 400_00}, PeriodBoosts: map[string]int64{"b": -10_00},
		PeriodTopups: map[string]int64{"c": 5_00}, ReleasedCarry: map[string]int64{"d": 12_00}, PeriodCovers: map[string]map[string]int64{"c": {"other": 5_00}}, PeriodPoolCovers: map[string]int64{"e": 15_00}, RecurringCover: &domain.RecurringCover{AmountMinor: 20_00}}
	got, err := mainmoney.Answer{Currency: "JPY", Then: "USD"}.Budget(b, nil)
	if err != nil || got.Limit != money.New(500, "JPY") || got.Assumed != nil || got.TargetAmount != money.New(7, "EUR") || got.LimitHistory["a"] != 400 || got.PeriodBoosts["b"] != -10 ||
		got.PeriodTopups["c"] != 5 || got.ReleasedCarry["d"] != 12 || got.PeriodCovers["c"]["other"] != 5 || got.PeriodPoolCovers["e"] != 15 || got.RecurringCover.AmountMinor != 20 {
		t.Errorf("%+v, %v", got, err)
	}
	if b.LimitHistory["a"] != 400_00 || b.ReleasedCarry["d"] != 12_00 || b.PeriodCovers["c"]["other"] != 5_00 || b.PeriodPoolCovers["e"] != 15_00 || b.RecurringCover.AmountMinor != 20_00 {
		t.Error("it changed the budget that it was given")
	}
	r, err := mainmoney.Answer{Currency: "KWD", Then: "USD"}.Bill(domain.Recurring{Amount: usd(-12_34), Assumed: &assumed, PastAmounts: []domain.PastAmount{{Amount: usd(-10_00)}},
		History: []domain.BillVersion{{Amount: usd(-11_00)}}}, nil)
	if err != nil || r.Amount != money.New(-12_340, "KWD") || r.PastAmounts[0].Amount != money.New(-10_000, "KWD") || r.History[0].Amount != money.New(-11_000, "KWD") || r.Assumed != nil {
		t.Errorf("%+v, %v", r, err)
	}
	e, err := mainmoney.Answer{Currency: "USD", Then: "USD"}.Earmark(domain.Earmark{Amount: money.New(70_00, "JPY"), Currency: "JPY"}, nil)
	if err != nil || e.Amount != usd(70_00) || e.Currency != "USD" {
		t.Errorf("%+v, %v", e, err)
	}
	if _, err := (mainmoney.Answer{Currency: "KWD", Then: "JPY"}).Bill(domain.Recurring{Amount: money.New(math.MaxInt64, "JPY")}, nil); err == nil {
		t.Error("an amount that does not fit was accepted")
	}
}
