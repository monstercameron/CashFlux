// SPDX-License-Identifier: MIT

package reports_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
)

func inYen(amount int64) money.Money { return money.New(amount, "JPY") }

// What is worth knowing names the currencies its amounts leave out, also when nothing has a rate.
func TestFindingsNameWhatHasNoExchangeRate(t *testing.T) {
	f, api := household(t)
	fee := paid("Account fee", on(3, 6), 0, "gifts")
	fee.AccountID, fee.Amount = "yen", inYen(-300)
	kerneltest.Seed(t, f, kernel.Transactions, fee)
	kerneltest.Seed(t, f, kernel.Events, domain.Event{ID: "fair", Name: "Fair", Start: on(3, 5), End: on(3, 7)})
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "at-fair", Kind: domain.TxnLinkEventTxn, EventID: "fair", TxnIDs: []string{"Account fee"}})
	got := map[reports.FindingKind]reports.Finding{}
	for _, finding := range page(t, api, march).Findings {
		got[finding.Kind] = finding
	}
	for kind, want := range map[reports.FindingKind]money.Money{reports.Fees: usd(500), reports.Event: usd(0)} {
		if one := got[kind]; one.Amount == nil || *one.Amount != want || !slices.Equal(one.Missing, []string{"JPY"}) {
			t.Errorf("%s: %+v, want %v without JPY", kind, one, want)
		}
	}
	if d := detail(t, api, march, reports.FeesID); d.Line.Amount != usd(500) || d.Count != 2 || !slices.Equal(d.Missing, []string{"JPY"}) {
		t.Errorf("fees: %+v", d)
	}
	if one := got[reports.Biggest]; one.Missing != nil {
		t.Errorf("the biggest payment: %+v", one)
	}
}

// A line that is opened shows what it stands for, also what has no exchange rate: in its parts, its
// payments, its steps and by the name of the currency, however the lines are grouped.
func TestAnOpenedLineShowsWhatHasNoExchangeRate(t *testing.T) {
	f, api := household(t)
	ramen := paid("ramen", on(3, 7), 0, "", "ann", "bo")
	ramen.AccountID, ramen.Amount, ramen.Payee, ramen.Tags = "yen", inYen(-901), "Mega Mart", []string{"Trip"}
	ramen.Custom = map[string]any{"project": "Garden", "work": true}
	ramen.Splits = []domain.CategorySplit{{CategoryID: "snacks", Amount: inYen(-701)}, {CategoryID: "home", Amount: inYen(-200)}}
	only := paid("only", on(3, 8), 0, "gigs-cost", "bo")
	only.AccountID, only.Amount, only.Payee, only.Tags = "yen", inYen(-50), "Kiosk", []string{"tokyo"}
	came := paid("came", on(3, 9), 0, "gigs")
	came.AccountID, came.Amount, came.Payee = "yen", inYen(4000), "Gig"
	earlier := paid("earlier", on(2, 7), 0, "snacks")
	earlier.AccountID, earlier.Amount = "yen", inYen(-30)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "gigs-cost", Name: "Costs", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Transactions, ramen, only, came, earlier)
	openAll(t, api, march)
	for _, tt := range []struct {
		line    string
		rated   int64 // cents
		unrated int64 // yen
		count   int
		payment string
	}{
		{"food", 6000, 701, 4, "ramen"},
		{"snacks", 3000, 701, 2, "ramen"},
		{"food/shop:mega mart", 4000, 701, 3, "ramen"},
		{"home", 100000, 200, 2, "ramen"},
		{"shop:mega mart", 6000, 901, 3, "ramen"},
		{"shop:mega mart/food", 4000, 701, 3, "ramen"},
		{"shop:mega mart/snacks", 3000, 701, 2, "ramen"},
		{"shop:mega mart/home", 0, 200, 1, "ramen"},
		{"tag:trip", 6000, 901, 3, "ramen"},
		{"tag:trip/snacks", 3000, 701, 2, "ramen"},
		{"class:fixed", 100000, 200, 2, "ramen"},
		{"field:project:garden", 106000, 901, 3, "ramen"},
		{"field:work:yes", 100000, 901, 2, "ramen"},
		{"gigs-cost", 0, 50, 1, "only"},
		{"shop:kiosk", 0, 50, 1, "only"},
		{"tag:tokyo", 0, 50, 1, "only"},
		{"in:gigs", 0, 4000, 1, "came"},
		{"in:gigs/shop:gig", 0, 4000, 1, "came"},
	} {
		d := detail(t, api, march, tt.line)
		if d.Line.Amount != usd(tt.rated) || d.Count != tt.count || len(d.Payments) != tt.count || !slices.Equal(d.Missing, []string{"JPY"}) {
			t.Errorf("%s: %+v", tt.line, d)
			continue
		}
		at := slices.IndexFunc(d.Payments, func(p reports.Payment) bool { return p.TransactionID == tt.payment })
		if at < 0 || !d.Payments[at].NoRate || d.Payments[at].Counted != inYen(tt.unrated) {
			t.Errorf("%s: payments %+v", tt.line, d.Payments)
		}
		if d.PartsBy != "" {
			if last := d.Parts[len(d.Parts)-1]; last.Kind != reports.NoRate || last.Amount != inYen(tt.unrated) || last.ID != "" || last.Percent != nil {
				t.Errorf("%s: parts %+v", tt.line, d.Parts)
			}
		}
		missed := 0
		for _, point := range d.Points {
			missed += len(point.Missing)
		}
		if missed != 1 {
			t.Errorf("%s: %d steps miss a currency", tt.line, missed)
		}
	}
	// Two people share the payment as they share others: 451 and 450, and the whole of it is as it was paid.
	ann, bo := detail(t, api, march, "member:ann"), detail(t, api, march, "member:bo/home")
	at := slices.IndexFunc(ann.Payments, func(p reports.Payment) bool { return p.TransactionID == "ramen" })
	if at < 0 || ann.Payments[at].Counted != inYen(451) || *ann.Payments[at].Whole != inYen(901) || bo.Parts[len(bo.Parts)-1].Amount != inYen(100) {
		t.Errorf("Ann: %+v\nBo: %+v", ann.Payments, bo.Parts)
	}
	if d := detail(t, api, march, "snacks"); !slices.Equal(d.BeforeMissing, []string{"JPY"}) || detail(t, api, march, "home").BeforeMissing != nil {
		t.Errorf("before: %+v", d.BeforeMissing)
	}
	if d := detail(t, api, march, "office"); d.Missing != nil || d.Count != 1 {
		t.Errorf("office has nothing in yen: %+v", d)
	}
	if d := must[reports.Detail](t)(api.Line(t.Context(), march, "food", 1)); len(d.Payments) != 1 || d.Count != 4 || !slices.Equal(d.Missing, []string{"JPY"}) {
		t.Errorf("one of four: %+v", d)
	}
}
