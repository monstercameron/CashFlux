// SPDX-License-Identifier: MIT

package recurring

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestSkipGroupsAgendaAndSlimChoicesParity(t *testing.T) {
	f, api := setup(t)
	rent := bill("rent", day(4, 1))
	rent.Provider = "Acme Corp"
	netflix := bill("netflix", day(3, 25))
	netflix.Provider = "Netflix"
	dup := bill("dup", day(3, 28))
	dup.Provider = "Acme Corp"
	kerneltest.Seed(t, f, kernel.Recurring, rent, netflix, dup)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "b1", Name: "Bills", CategoryID: "home", Period: domain.PeriodMonthly, Limit: money.New(2000_00, "USD")})

	full, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	ahead, err := api.Page(t.Context(), View{SkipReview: true, SkipGroups: true, SkipAgenda: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(ahead.Groups) != 0 || len(ahead.Agenda.Dues) != 0 || ahead.Review.Count != 0 {
		t.Fatalf("expected skipped sections empty: groups=%d agenda=%d review=%d", len(ahead.Groups), len(ahead.Agenda.Dues), ahead.Review.Count)
	}
	if len(full.Groups) == 0 || len(full.Agenda.Dues) == 0 {
		t.Fatalf("expected full page to have groups and agenda: groups=%d agenda=%d", len(full.Groups), len(full.Agenda.Dues))
	}
	full.Groups = nil
	full.Agenda = Agenda{}
	full.Review = Review{}
	if !reflect.DeepEqual(ahead, full) {
		t.Fatalf("AheadOnly Page mismatch vs full Page:\ngot =%+v\nwant=%+v", ahead, full)
	}

	choices, err := api.Choices(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	wantCompanies := []string{"Acme Corp", "Netflix"}
	if choices.Base != "USD" || !reflect.DeepEqual(choices.Companies, wantCompanies) {
		t.Fatalf("Choices mismatch: base=%q companies=%v want=%v", choices.Base, choices.Companies, wantCompanies)
	}
	if len(choices.Categories) == 0 || len(choices.Budgets) == 0 || len(choices.Accounts) == 0 {
		t.Fatalf("Choices missing entries: %+v", choices)
	}
}
