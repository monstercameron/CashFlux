// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// questions are the answers of this area about the household of lived.
func questions(t *testing.T, api budgets.API) map[string]func() (any, error) {
	ctx, march := t.Context(), date(time.March, 1)
	return map[string]func() (any, error){
		"page":      func() (any, error) { return api.Page(ctx, monthView(time.March, "")) },
		"past page": func() (any, error) { return api.Page(ctx, monthView(time.February, "")) },
		"why":       func() (any, error) { return api.Why(ctx, "food", march) },
		"year":      func() (any, error) { return api.Year(ctx, 2026, "") },
		"form":      func() (any, error) { return api.Form(ctx, "food", march) },
		"choices":   func() (any, error) { return api.Choices(ctx) },
		"proposal": func() (any, error) {
			got, err := api.Proposal(ctx, budgets.PlanAsk{Day: march, Start: budgets.StartUsual, IncludeIDs: []string{}})
			got.Plan.New = nil // new budgets have a new id each time
			return got, err
		},
		"closing":  func() (any, error) { return api.Closing(ctx, date(time.February, 1), "") },
		"leftover": func() (any, error) { return api.Leftover(ctx, "") },
		"offer":    func() (any, error) { return api.CoverOffer(ctx, budgets.CoverAsk{Day: march}) },
		"adjust":   func() (any, error) { return api.AdjustPreview(ctx, budgets.Adjustment{Hundredths: 100}) },
		"rules":    func() (any, error) { return api.Rules(ctx) },
		"classes":  func() (any, error) { return api.Classes(ctx) },
		"usual": func() (any, error) {
			return api.Usual(ctx, budgets.UsualAsk{CategoryIDs: []string{"food"}, OwnerID: budgets.Shared, Period: budgets.Monthly})
		},
	}
}

// When a record of any table cannot be read, an answer either does not need it and says the same as before, or
// fails. It never leaves the record out and shows other figures as if nothing were missing. Preferences are no
// record: with some that nobody can read the page has the usual ones, and the app says so on every page.
func TestADamagedRecordNeverChangesAnAnswer(t *testing.T) {
	fails := map[string][]string{} // the answers that failed, by table
	for table, id := range map[string]string{
		"transactions": "x", "txnlinks": "x", "accounts": "x", "categories": "x", "recurring": "x", "budgets": "x", "goals": "x", "earmarks": "x",
		"members": "x", "tasks": "x", "customfielddefs": "x", "payeealiases": "x", "settings": "app",
	} {
		f, api := lived(t)
		kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", OwnerID: budgets.Shared, AccountID: "savings", TargetAmount: usd(100000), CurrentAmount: usd(0)})
		if _, err := api.SetLeftoverRule(t.Context(), budgets.LeftoverRule{On: true, GoalID: "trip", BudgetIDs: []string{"home"}}); err != nil {
			t.Fatal(err)
		}
		asked := questions(t, api)
		before := map[string]any{}
		for name, ask := range asked {
			got, err := ask()
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			before[name] = got
		}
		f.Unreadable("an answer stops at a record it cannot read")
		f.Store.Write(t, table, id, "{")
		for name, ask := range asked {
			got, err := ask()
			switch {
			case err != nil:
				fails[table] = append(fails[table], name)
			case !reflect.DeepEqual(got, before[name]):
				t.Errorf("%s: %s left out a record that it cannot read:\n got %+v\nwant %+v", table, name, got, before[name])
			}
		}
	}
	for table, needed := range map[string][]string{
		"transactions": {"page", "past page", "why", "year", "proposal", "closing", "leftover", "offer", "adjust", "usual"},
		"recurring":    {"page", "past page", "why", "year", "proposal", "closing", "leftover", "offer"},
		"budgets":      {"page", "past page", "year", "proposal", "closing", "leftover", "offer", "adjust"},
		"accounts":     {"page", "past page", "why", "year", "proposal", "closing", "leftover", "offer"},
		"categories":   {"page", "past page", "why", "year", "choices", "proposal", "closing", "leftover", "offer", "classes"},
		"goals":        {"page", "past page", "year", "choices", "proposal", "leftover"},
		"earmarks":     {"page", "leftover"},
	} {
		for _, name := range needed {
			if !slices.Contains(fails[table], name) {
				t.Errorf("%s: %s did not fail, so it does not look there any more", table, name)
			}
		}
	}
}

// In February a yen payment of the second week has no exchange rate. The sentence about the month names the
// yen, instead of taking the weeks around it for the whole month.
func TestAPastMonthNamesTheRateThatIsMissing(t *testing.T) {
	f, api := lived(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "yen", Name: "Yen", Type: domain.TypeChecking, Currency: "JPY", OwnerID: budgets.Shared})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "yen", AccountID: "yen", CategoryID: "hobby", MemberID: "ana", Date: date(time.February, 11), Amount: money.New(-500, "JPY")})
	past := page(t, api, monthView(time.February, "")).Opening
	if (past.Case != budgets.PastFine && past.Case != budgets.PastOver) || !slices.Equal(past.Amount.Missing, []string{"JPY"}) {
		t.Errorf("February: %+v, want what was left without the yen, and their name", past)
	}
	closing, err := api.Closing(t.Context(), date(time.February, 1), "")
	if err != nil || !slices.Equal(closing.Left.Missing, []string{"JPY"}) {
		t.Errorf("finishing February: %+v, %v, want the yen named", closing.Left, err)
	}
	setRate(t, f, "JPY", 0.01)
	if past = page(t, api, monthView(time.February, "")).Opening; len(past.Amount.Missing) != 0 {
		t.Errorf("with a rate: %+v", past)
	}
}

// Half of $1,000 goes to needs, $300 to wants and $200 to saving. Both wants were
// set to nothing for March and have no spending, so nothing says how to share, and each gets half.
func TestASplitPlanSharesEvenlyBetweenBudgetsThatHaveNothing(t *testing.T) {
	f := kerneltest.New(t)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "rent", Name: "Rent", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed},
		domain.Category{ID: "books", Name: "Books", Kind: domain.KindExpense}, domain.Category{ID: "games", Name: "Games", Kind: domain.KindExpense}, domain.Category{ID: "pot", Name: "Pot", Kind: domain.KindExpense})
	savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":100000}`)
	budget := func(id string, limit int64, direction domain.BudgetDirection) domain.Budget {
		return domain.Budget{ID: id, Name: id, CategoryID: id, OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(limit), Direction: direction}
	}
	books, games := budget("books", 1000, ""), budget("games", 2000, "")
	books.LimitHistory, games.LimitHistory = map[string]int64{"2026-03-01": 0}, map[string]int64{"2026-03-01": 0}
	kerneltest.Seed(t, f, kernel.Budgets, budget("rent", 1000, ""), books, games, budget("pot", 100, domain.DirectionSave))
	got, err := api.Proposal(t.Context(), budgets.PlanAsk{Start: budgets.StartSplit})
	if err != nil {
		t.Fatal(err)
	}
	amounts := map[string]money.Money{}
	for _, row := range got.Rows {
		amounts[row.ID] = row.Amount
	}
	if want := map[string]money.Money{"rent": usd(50000), "books": usd(15000), "games": usd(15000), "pot": usd(20000)}; !reflect.DeepEqual(amounts, want) || got.Unassigned == nil || !got.Unassigned.IsZero() {
		t.Errorf("got %v and %v left, want %v and nothing", amounts, got.Unassigned, want)
	}
}

// The records begin on 10 February, so nobody knows what that month left. It is not offered as leftover, and it
// is when they have the month from its first day on.
func TestLeftoverWaitsForAWholeMonthOfRecords(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "savings", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(100000)})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", AccountID: "savings", TargetAmount: usd(500000), CurrentAmount: usd(0)})
	kerneltest.Seed(t, f, kernel.Transactions, spend("first", "fun", date(time.February, 10), 4000))
	if _, err := api.SetLeftoverRule(t.Context(), budgets.LeftoverRule{On: true, GoalID: "trip", BudgetIDs: []string{"fun-budget"}}); err != nil {
		t.Fatal(err)
	}
	got := leftover(t, api, "")
	if got.Due || !got.Found.IsZero() || !got.Incomplete || !got.RecordsInMonth || !got.RecordsFrom.Equal(date(time.February, 10)) {
		t.Errorf("with a part of February: %+v, want incomplete from Feb 10", got)
	}
	kerneltest.Seed(t, f, kernel.Transactions, spend("earlier", "fun", date(time.February, 1), 1000))
	if got := leftover(t, api, ""); !got.Due || got.Incomplete || got.Found != usd(5000) || got.Amount != usd(5000) {
		t.Errorf("with all of February: %+v, want $50", got)
	}
}
