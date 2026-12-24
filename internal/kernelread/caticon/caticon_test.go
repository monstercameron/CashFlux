// SPDX-License-Identifier: MIT

package caticon_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernelread/caticon"
)

func TestListIntegrity(t *testing.T) {
	all := caticon.All()
	if len(all) < 40 || len(all) > 50 {
		t.Fatalf("got %d glyphs, want between 40 and 50", len(all))
	}
	seenNames, seenWords := map[string]bool{}, map[string]bool{}
	for _, g := range all {
		if g.Name == "" || g.Word == "" {
			t.Errorf("empty name or word: %+v", g)
		}
		if seenNames[g.Name] {
			t.Errorf("duplicate glyph name %q", g.Name)
		}
		if seenWords[g.Word] {
			t.Errorf("duplicate glyph word %q", g.Word)
		}
		seenNames[g.Name], seenWords[g.Word] = true, true
		if !caticon.Valid(g.Name) {
			t.Errorf("Valid(%q) = false", g.Name)
		}
		if got := caticon.Word(g.Name); got != g.Word {
			t.Errorf("Word(%q) = %q, want %q", g.Name, got, g.Word)
		}
		if name, ok := caticon.ByWord(g.Word); !ok || name != g.Name {
			t.Errorf("ByWord(%q) = (%q, %v), want (%q, true)", g.Word, name, ok, g.Name)
		}
	}
	if !caticon.Valid(caticon.DefaultSpending) || !caticon.Valid(caticon.DefaultIncome) {
		t.Error("default glyphs must be in the fixed list")
	}
	if got := caticon.Clean("not-a-glyph"); got != "" {
		t.Errorf("Clean(unknown) = %q, want empty", got)
	}
	if _, ok := caticon.ByWord("banana-rocket"); ok {
		t.Error("ByWord accepted an unknown word")
	}
}

func TestGuessEnglishAndSpanish(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		// English
		{"Groceries", "groceries"},
		{"Part-time", "work"},
		{"Side projects", "work"},
		{"Investing gains", "investments"},
		{"Eating out", "eating-out"},
		{"Coffee shop", "coffee"},
		{"Home", "home"},
		{"Rent", "rent"},
		{"Electric bill", "power"},
		{"Water", "water"},
		{"Phone", "phone"},
		{"Internet", "internet"},
		{"Car repairs", "car"},
		{"Gas", "fuel"},
		{"Public transport", "transit"},
		{"Transportation", "car"},
		{"Travel", "travel"},
		{"Dentist", "health"},
		{"Pharmacy", "medicine"},
		{"Gym", "fitness"},
		{"Clothes", "clothes"},
		{"Children", "children"},
		{"Pet food", "pets"},
		{"Gifts", "gifts"},
		{"Tuition", "education"},
		{"Books", "books"},
		{"Music", "music"},
		{"Movies", "films"},
		{"Entertainment", "films"},
		{"Video games", "games"},
		{"Garden", "garden"},
		{"Tools", "tools"},
		{"Laundry", "cleaning"},
		{"Car insurance", "insurance"},
		{"Taxes", "taxes"},
		{"Bank fees", "bank"},
		{"Credit card", "debt"},
		{"Savings", "savings"},
		{"Investments", "investments"},
		{"Salary", "salary"},
		{"Bonus", "bonus"},
		{"Refunds", "refund"},
		{"Office supplies", "work"},
		{"Charity", "donation"},
		{"Haircut", "beauty"},
		{"Subscriptions", "subscriptions"},
		{"Party", "party"},
		// Spanish (with and without accents)
		{"Supermercado", "groceries"},
		{"Restaurante", "eating-out"},
		{"Café", "coffee"},
		{"Alquiler", "rent"},
		{"Electricidad", "power"},
		{"Agua", "water"},
		{"Teléfono móvil", "phone"},
		{"Gasolina", "fuel"},
		{"Transporte público", "transit"},
		{"Viajes", "travel"},
		{"Farmacia", "medicine"},
		{"Gimnasio", "fitness"},
		{"Ropa", "clothes"},
		{"Niños", "children"},
		{"Mascotas", "pets"},
		{"Regalos", "gifts"},
		{"Educación", "education"},
		{"Libros", "books"},
		{"Música", "music"},
		{"Películas", "films"},
		{"Ocio", "films"},
		{"Videojuegos", "games"},
		{"Jardín", "garden"},
		{"Herramientas", "tools"},
		{"Seguro médico", "health"},
		{"Impuestos", "taxes"},
		{"Ahorros", "savings"},
		{"Inversiones", "investments"},
		{"Sueldo", "salary"},
		{"Reembolso", "refund"},
		{"Donaciones", "donation"},
		{"Suscripciones", "subscriptions"},
		{"Fiesta", "party"},
	}
	for _, tc := range cases {
		got := caticon.Guess(tc.name)
		if got != tc.want {
			t.Errorf("Guess(%q) = %q, want %q", tc.name, got, tc.want)
		}
		if again := caticon.Guess(tc.name); again != got {
			t.Errorf("Guess(%q) is not deterministic: %q vs %q", tc.name, got, again)
		}
	}
}

func TestGuessWholeWordsOnly(t *testing.T) {
	noMatch := []string{
		"Carpet",
		"Oscar",
		"Las Vegas",
		"Gastronomy",
		"Steak",
		"Parent",
		"Current",
		"Gymnast",
		"Abuse",
		"Blusa",
		"Peter",
		"Zorblax",
		"",
		"   ",
	}
	for _, name := range noMatch {
		if got := caticon.Guess(name); got != "" {
			t.Errorf("Guess(%q) = %q, want empty (whole words only)", name, got)
		}
	}
	if got := caticon.Guess("Taxi"); got != "transit" {
		t.Errorf("Guess(%q) = %q, want transit (not taxes)", "Taxi", got)
	}
}

func TestForPrecedenceAndFallbacks(t *testing.T) {
	food := domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}
	petsParent := domain.Category{ID: "p", Name: "Other", Kind: domain.KindExpense, Icon: "pets"}
	unknownParent := domain.Category{ID: "u", Name: "Zorblax", Kind: domain.KindExpense, Icon: "bogus"}

	cases := []struct {
		name   string
		cat    domain.Category
		parent *domain.Category
		want   string
	}{
		{"chosen wins over guess and parent", domain.Category{Name: "Groceries", Icon: "coffee", Kind: domain.KindExpense}, &petsParent, "coffee"},
		{"unknown chosen counts as empty and guesses", domain.Category{Name: "Groceries", Icon: "not-real", Kind: domain.KindExpense}, nil, "groceries"},
		{"guess wins over parent", domain.Category{Name: "Coffee", Kind: domain.KindExpense}, &petsParent, "coffee"},
		{"parent chosen icon fallback", domain.Category{Name: "Zorblax", Kind: domain.KindExpense}, &petsParent, "pets"},
		{"parent guessed icon fallback", domain.Category{Name: "Zorblax", Kind: domain.KindExpense}, &food, "groceries"},
		{"unknown parent icon falls back to spending default", domain.Category{Name: "Zorblax", Kind: domain.KindExpense}, &unknownParent, caticon.DefaultSpending},
		{"spending fallback", domain.Category{Name: "Zorblax", Kind: domain.KindExpense}, nil, caticon.DefaultSpending},
		{"income fallback", domain.Category{Name: "Zorblax", Kind: domain.KindIncome}, nil, caticon.DefaultIncome},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := caticon.For(tc.cat, tc.parent); got != tc.want {
				t.Errorf("For = %q, want %q", got, tc.want)
			}
		})
	}
}
