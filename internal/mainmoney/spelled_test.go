// SPDX-License-Identifier: MIT

package mainmoney_test

import (
	"reflect"
	"testing"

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

func TestOtherRecordsNameTheirCurrency(t *testing.T) {
	bare, usd := money.Money{Amount: 5}, money.New(5, "USD")
	eur := money.New(5, "EUR")
	if a, did := mainmoney.Account(domain.Account{OpeningBalance: bare}, "USD"); a.Currency != "USD" || a.OpeningBalance != usd || !did {
		t.Errorf("account %+v", a)
	}
	if a, did := mainmoney.Account(domain.Account{Currency: "EUR"}, "USD"); a.Currency != "EUR" || did {
		t.Errorf("account %+v", a)
	}
	split := domain.Transaction{Amount: bare, Splits: []domain.CategorySplit{{Amount: bare}}}
	if e, did := mainmoney.Entry(split, "USD"); e.Amount != usd || e.Splits[0].Amount != usd || split.Splits[0].Amount != bare || !did {
		t.Errorf("entry %+v", e)
	}
	if e, did := mainmoney.Entry(domain.Transaction{Amount: eur}, "USD"); e.Amount != eur || did {
		t.Errorf("entry %+v", e)
	}
	if b, did := mainmoney.Budget(domain.Budget{Limit: bare}, "USD"); b.Limit != usd || !did {
		t.Errorf("budget %+v", b)
	}
	if b, did := mainmoney.Budget(domain.Budget{Limit: eur}, "USD"); b.Limit != eur || did {
		t.Errorf("budget %+v", b)
	}
	for _, c := range []struct {
		in, want money.Money
		did      bool
	}{{bare, usd, true}, {eur, eur, false}, {money.Money{}, money.Money{}, false}} {
		if r, did := mainmoney.Bill(domain.Recurring{Amount: c.in}, "USD"); r.Amount != c.want || did != c.did {
			t.Errorf("bill %+v", r.Amount)
		}
	}
	if e, did := mainmoney.Earmark(domain.Earmark{Amount: bare}, "USD"); e.Amount != usd || e.Currency != "USD" || !did {
		t.Errorf("earmark %+v", e)
	}
	if e, did := mainmoney.Earmark(domain.Earmark{Amount: bare, Currency: "EUR"}, "USD"); e.Currency != "EUR" || did {
		t.Errorf("earmark %+v", e)
	}
}

func TestTemplatesNameTheirCurrency(t *testing.T) {
	accountOf := func(id string) string { return map[string]string{"eu": "EUR"}[id] }
	raw := `{"items":[{"accountId":"eu","amountMinor":5},{"accountId":"gone","amountMinor":6,"new":1.50},{"amountMinor":7,"currency":"JPY"},{"amountMinor":0}]}`
	want := `{"items":[{"accountId":"eu","amountMinor":5,"currency":"EUR"},{"accountId":"gone","amountMinor":6,"currency":"USD","new":1.50},{"amountMinor":7,"currency":"JPY"},{"amountMinor":0}]}`
	got, did, err := mainmoney.Templates(raw, "USD", accountOf)
	if err != nil || !did || got != want {
		t.Errorf("%s, %v, %v", got, did, err)
	}
	for _, same := range []string{want, "", "[]", `{"items":[3]}`} {
		if got, did, err := mainmoney.Templates(same, "JPY", accountOf); err != nil || did || got != same {
			t.Errorf("%q became %q, %v, %v", same, got, did, err)
		}
	}
}
