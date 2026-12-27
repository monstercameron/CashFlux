// SPDX-License-Identifier: MIT

package assistant

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// about says what each sentence of an answer is about, such as "say.budget Van".
func (h *home) about(t *testing.T, text string) []string {
	t.Helper()
	var out []string
	for _, fact := range must(h.Answer(t.Context(), text))(t) {
		out = append(out, string(fact.Kind)+" "+fact.Name)
	}
	return out
}

// Each name is a budget with its category, a goal and an account, and also a word that says nothing, a
// month or a topic. The answer is about what has the name, and never about all of them.
func TestANameOfTheHouseholdGoesBeforeACommonWord(t *testing.T) {
	names := []string{"Van", "May", "Car", "Rent", "Bills", "Savings", "El", "Casa", "Subscriptions", "Mayo", "Total", "The Van Fund", "Water Bill", "Más", "Net Worth"}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			h, id := household(t), "named"
			if name == "Rent" {
				id = "rent" // which the household has
			}
			kerneltest.Seed(t, h.Fixture, kernel.Categories, domain.Category{ID: id, Name: name, Kind: domain.KindExpense})
			kerneltest.Seed(t, h.Fixture, kernel.Budgets, domain.Budget{ID: "named", Name: name, CategoryID: id, Limit: usd(900000), Period: domain.PeriodMonthly, OwnerID: domain.GroupOwnerID},
				domain.Budget{ID: "other", Name: "Play", CategoryID: "fun", Limit: usd(8000), Period: domain.PeriodMonthly, OwnerID: domain.GroupOwnerID})
			kerneltest.Seed(t, h.Fixture, kernel.Goals, domain.Goal{ID: "named", Name: name, TargetAmount: usd(70000), CurrentAmount: usd(0)})
			kerneltest.Seed(t, h.Fixture, kernel.Accounts, account("named", name, domain.TypeSavings, usd(4200)))
			kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay("named", day(3, 4), "Shop", id, -1200))
			for text, want := range map[string]FactKind{
				"how is the " + name + " budget":               SayBudget,
				"How is the " + name + " budget going?":        SayBudget,
				"how much is left for " + name:                 SayBudget,
				"how much did we spend on " + name:             SaySpent,
				"how is the " + name + " goal":                 SayGoal,
				"what is the balance of the " + name:           SayAccount,
				"how much is in the " + name + " account":      SayAccount,
				"¿Cómo va el presupuesto " + name + "?":        SayBudget,
				"¿Cómo va el presupuesto de " + name + "?":     SayBudget,
				"¿Cómo va la meta " + name + "?":               SayGoal,
				"¿Cuánto gastamos este mes para " + name + "?": SaySpent,
				"saldo de la cuenta " + name:                   SayAccount,
			} {
				got := h.about(t, text)
				if len(got) == 0 || got[0] != string(want)+" "+name {
					t.Errorf("%q: %q", text, got)
				}
				for _, line := range got[min(1, len(got)):] {
					if line != string(SayGoalBy)+" "+name && line[len(line)-1] != ' ' {
						t.Errorf("%q also says %q", text, line)
					}
				}
			}
		})
	}
}

// The words keep their usual sense where no name can stand, whatever the household calls its things.
func TestCommonWordsStayWordsBesideNames(t *testing.T) {
	plain, named := household(t), household(t)
	for _, name := range []string{"Van", "May", "Mayo", "Bills", "Savings", "El", "The", "Our", "Subscriptions", "Total", "Left", "Cash", "Now", "Mes", "Es"} {
		kerneltest.Seed(t, named.Fixture, kernel.Categories, domain.Category{ID: "c-" + name, Name: name, Kind: domain.KindExpense})
		kerneltest.Seed(t, named.Fixture, kernel.Accounts, account("a-"+name, name, domain.TypeOther, usd(0)))
	}
	for _, text := range []string{
		"How are our budgets?", "¿Cómo van los presupuestos?", "¿Cómo va el presupuesto?", "how is our budget", "How are my savings goals going?", "¿Cómo van las metas?",
		"Which bills are due?", "What bills do we have to pay?", "What subscriptions do we have?", "how much do we pay for subscriptions", "¿Qué suscripciones tengo?",
		"How much did we spend in total?", "¿Cuánto gastamos en total?", "¿Cuánto gastamos en el último mes?", "¿Cuánto gastamos el mes pasado?", "how much did we spend this month",
		"how much is left to spend", "How much cash do we have?", "What is our net worth?", "How much did we spend in March?", "¿Cuánto gastamos en marzo?", "How much do we owe?",
		"how much did we spend on groceries in total this month",
	} {
		if want, got := plain.about(t, text), named.about(t, text); !slices.Equal(got, want) || want[0] == string(CannotSay)+" " {
			t.Errorf("%q: %q, without the names %q", text, got, want)
		}
	}
}

// What the device cannot say about a person or a shop is not answered with a figure about everything.
func TestAPersonOrShopWithACommonNameIsNotEverybody(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Members, domain.Member{ID: "ann", Name: "Ann"}, domain.Member{ID: "van", Name: "Van"})
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay("fuel", day(3, 4), "Total", "", -4000))
	for _, text := range []string{"How much did Van spend this month?", "how much has Van spent on groceries", "¿Cuánto ha gastado Van?", "how much did we spend at Total", "latest payments to Van", "our largest purchase at Total", "how much did Ann spend"} {
		if got := h.about(t, text); !slices.Equal(got, []string{string(CannotSay) + " "}) {
			t.Errorf("%q: %q", text, got)
		}
	}
}

// Of two names that share a word, the one that was said is meant.
func TestTheNameWithExactlyTheseWords(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Categories, domain.Category{ID: "gas", Name: "Gas", Kind: domain.KindExpense}, domain.Category{ID: "van-gas", Name: "Van Gas", Kind: domain.KindExpense},
		domain.Category{ID: "van", Name: "Van", Kind: domain.KindExpense}, domain.Category{ID: "school", Name: "Educación", Kind: domain.KindExpense})
	for text, want := range map[string]string{"what did we spend on gas": "Gas", "what did we spend on van gas": "Van Gas", "what did we spend on the van": "Van", "cuánto gastamos en educacion": "Educación"} {
		if got := h.about(t, text); len(got) != 1 || got[0] != string(SaySpentNothing)+" "+want {
			t.Errorf("%q: %q", text, got)
		}
	}
}
