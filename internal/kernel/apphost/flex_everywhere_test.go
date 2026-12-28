// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/money"
)

// In the Flex method the everyday amount is the only budget. Home, Health, Studio, Notifications and the assistant judge
// it as the page of budgets does, and not the old budget for food, which is far over. That one counts again
// after a change of the method.
func TestTheEverydayAmountIsTheBudgetEverywhere(t *testing.T) {
	const old = "old"
	dollars := func(cents int64) *money.Money { m := money.New(cents, "USD"); return &m }
	for name, c := range map[string]struct {
		amount   *money.Money
		francs   bool // something was bought in francs, for which there is no rate
		month    int
		standing budgets.Standing
		over     int64
		left     int64
	}{
		"far below":            {amount: dollars(1000_00), standing: budgets.Fine, left: 700_00},
		"nearly gone":          {amount: dollars(320_00), standing: budgets.NearlyUsed, left: 20_00},
		"over":                 {amount: dollars(250_00), standing: budgets.OverLimit, over: 50_00},
		"over, and francs too": {amount: dollars(250_00), francs: true, standing: budgets.OverLimit, over: 50_00},
		"below, with francs":   {amount: dollars(1000_00), francs: true, standing: budgets.Fine, left: 700_00},
		"no amount":            {standing: budgets.Unknown},
	} {
		t.Run(name, func(t *testing.T) {
			now := utcOn(2026, 3, 20).Add(12 * time.Hour)
			account := func(id, code string) domain.Account {
				return domain.Account{ID: id, Name: id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking,
					Currency: code, OpeningBalance: money.New(5000_00, code)}
			}
			bought := func(id, from string, day int, m money.Money) domain.Transaction {
				return domain.Transaction{ID: id, AccountID: from, CategoryID: "food", Desc: "Shop", Payee: "Shop", Date: utcOn(2026, 3, day), Amount: m}
			}
			entries := []domain.Transaction{bought("a", "chk", 3, money.New(-180_00, "USD")), bought("b", "chk", 11, money.New(-120_00, "USD"))}
			accounts := []domain.Account{account("chk", "USD")}
			if c.francs {
				accounts = append(accounts, account("chf", "CHF"))
				entries = append(entries, bought("c", "chf", 12, money.New(-90_00, "CHF")))
			}
			h, _, _ := openLoanApp(t, func() time.Time { return now }, accounts, entries, nil)
			if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return errors.Join(
					kernel.Put(tx, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex}),
					kernel.Put(tx, kernel.Budgets, domain.Budget{ID: old, Name: "Food", CategoryID: "food", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
						Period: domain.PeriodMonthly, Limit: money.New(100_00, "USD")}))
			}}); err != nil {
				t.Fatal(err)
			}
			if _, err := h.Budgets.SetMethod(t.Context(), budgets.Flex); err != nil {
				t.Fatal(err)
			}
			if c.amount != nil {
				if _, err := h.Budgets.SetFlexAmount(t.Context(), budgets.FlexAmount{Day: now, Amount: *c.amount, ForGood: true}); err != nil {
					t.Fatal(err)
				}
			}
			page, err := h.Budgets.Page(t.Context(), budgets.View{From: utcOn(2026, 3, 1), To: utcOn(2026, 3, 31)})
			if err != nil {
				t.Fatal(err)
			}
			if page.Pool.Standing != c.standing || page.Pool.By.Amount != c.over || (len(page.Pool.Missing) > 0) != c.francs {
				t.Fatalf("the page says %+v", page.Pool)
			}
			said := saidOfBudgets(t, h)
			missing := []string(nil)
			if c.francs {
				missing = []string{"CHF"}
			}
			want := budgetsSaid{rows: []string{budgets.EverydayID}, standing: c.standing, amount: c.over + c.left, missing: missing}
			if c.amount == nil {
				want = budgetsSaid{standing: budgets.Unknown}
			}
			want.check(t, said)
			checkStudio(t, h, page)

			// With another method the budget for food is what counts, as before.
			if _, err := h.Budgets.SetMethod(t.Context(), budgets.Simple); err != nil {
				t.Fatal(err)
			}
			said = saidOfBudgets(t, h)
			if c.francs {
				return // the budget for food cannot be worked out without the rate
			}
			budgetsSaid{rows: []string{old}, standing: budgets.OverLimit, amount: 200_00}.check(t, said)
			if page, err = h.Budgets.Page(t.Context(), budgets.View{From: utcOn(2026, 3, 1), To: utcOn(2026, 3, 31)}); err != nil {
				t.Fatal(err)
			}
			checkStudio(t, h, page)
		})
	}
}

// budgetsSaid is what one page after the other says about how the budgets stand: which there are, how the worst
// stands, how much is left of it or how far it is over, and which currencies have no rate.
type budgetsSaid struct {
	rows     []string
	standing budgets.Standing
	amount   int64
	missing  []string

	needs, health []string
	told          []notifications.Kind
	assistant     assistant.Fact
}

func (want budgetsSaid) check(t *testing.T, got budgetsSaid) {
	t.Helper()
	if !slices.Equal(got.rows, want.rows) || got.standing != want.standing || got.amount != want.amount || !slices.Equal(got.missing, want.missing) {
		t.Errorf("Home shows %v, %s, %d, without %v; want %v, %s, %d, without %v", got.rows, got.standing, got.amount, got.missing, want.rows, want.standing, want.amount, want.missing)
	}
	var needs, over []string
	var told []notifications.Kind
	fact := assistant.SayBudget
	switch want.standing {
	case budgets.OverLimit:
		needs, over, told, fact = want.rows, want.rows, []notifications.Kind{notifications.BudgetOver}, assistant.SayBudgetOver
	case budgets.NearlyUsed:
		needs, told = want.rows, []notifications.Kind{notifications.BudgetNear}
	case budgets.Unknown:
		fact = assistant.SayNoBudgets
	}
	if !slices.Equal(got.needs, needs) {
		t.Errorf("Home asks to look at %v, want %v", got.needs, needs)
	}
	if !slices.Equal(got.health, over) {
		t.Errorf("Health finds %v over, want %v", got.health, over)
	}
	if !slices.Equal(got.told, told) {
		t.Errorf("Notifications tells %v, want %v", got.told, told)
	}
	if got.assistant.Kind != fact || got.assistant.Amount.Amount != want.amount {
		t.Errorf("the assistant says %+v, want %s of %d", got.assistant, fact, want.amount)
	}
}

func saidOfBudgets(t *testing.T, h *Host) (out budgetsSaid) {
	t.Helper()
	out.standing = budgets.Unknown
	home, err := h.Dashboard.Page(t.Context(), dashboard.View{})
	if err != nil {
		t.Fatal(err)
	}
	tile := home.Tiles.Budgets
	for _, row := range tile.Rows {
		out.rows = append(out.rows, row.ID)
		out.amount = max(row.Limit.Amount-row.Spent.Amount, row.Lacking.Amount)
	}
	switch {
	case tile.Over > 0:
		out.standing = budgets.OverLimit
	case tile.Near > 0:
		out.standing = budgets.NearlyUsed
	case tile.Fine > 0:
		out.standing = budgets.Fine
	}
	out.missing = tile.Missing
	for _, need := range home.Needs {
		if need.Kind == dashboard.NeedOver || need.Kind == dashboard.NeedNear {
			out.needs = append(out.needs, need.RecordID)
		}
	}
	score, err := h.Health.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if score.Budgets != nil {
		for _, over := range score.Budgets.Over {
			out.health = append(out.health, over.ID)
		}
	}
	if _, err := h.Notifications.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	board, err := h.Notifications.Alerts(t.Context(), notifications.View{})
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range board.Groups {
		for _, entry := range group.Entries {
			if entry.Kind == notifications.BudgetOver || entry.Kind == notifications.BudgetNear {
				out.told = append(out.told, entry.Kind)
			}
		}
	}
	facts, err := h.Assistant.Answer(t.Context(), "how are our budgets doing")
	if err != nil {
		t.Fatal(err)
	}
	out.assistant = facts[0]
	return out
}
