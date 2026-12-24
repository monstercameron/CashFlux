// SPDX-License-Identifier: MIT

// Package caticon holds the fixed list of household category glyphs and the deterministic rule
// that chooses which glyph a category shows without calling an AI service. Pure Go, no platform
// dependencies.
package caticon

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// DefaultSpending and DefaultIncome are the fallback glyph names when neither the category nor its
// parent names a chosen or guessed glyph.
const (
	DefaultSpending = "other"
	DefaultIncome   = "other-income"
)

// Glyph is one entry in the fixed list of category glyphs.
type Glyph struct {
	// Name is the stable key saved in domain.Category.Icon.
	Name string
	// Word is the plain English label sent to AI services when proposing glyphs.
	Word string
}

// list is the fixed, ordered set of household money glyphs.
var list = []Glyph{
	{Name: "groceries", Word: "Groceries"},
	{Name: "eating-out", Word: "Eating out"},
	{Name: "coffee", Word: "Coffee"},
	{Name: "home", Word: "Home"},
	{Name: "rent", Word: "Rent"},
	{Name: "power", Word: "Power"},
	{Name: "water", Word: "Water"},
	{Name: "phone", Word: "Phone"},
	{Name: "internet", Word: "Internet"},
	{Name: "car", Word: "Car"},
	{Name: "fuel", Word: "Fuel"},
	{Name: "transit", Word: "Public transport"},
	{Name: "travel", Word: "Travel"},
	{Name: "health", Word: "Health"},
	{Name: "medicine", Word: "Medicine"},
	{Name: "fitness", Word: "Fitness"},
	{Name: "clothes", Word: "Clothes"},
	{Name: "children", Word: "Children"},
	{Name: "pets", Word: "Pets"},
	{Name: "gifts", Word: "Gifts"},
	{Name: "education", Word: "Education"},
	{Name: "books", Word: "Books"},
	{Name: "music", Word: "Music"},
	{Name: "films", Word: "Films"},
	{Name: "games", Word: "Games"},
	{Name: "garden", Word: "Garden"},
	{Name: "tools", Word: "Tools"},
	{Name: "cleaning", Word: "Cleaning"},
	{Name: "shopping", Word: "Shopping"},
	{Name: "insurance", Word: "Insurance"},
	{Name: "taxes", Word: "Taxes"},
	{Name: "bank", Word: "Bank"},
	{Name: "debt", Word: "Debt"},
	{Name: "savings", Word: "Savings"},
	{Name: "investments", Word: "Investments"},
	{Name: "salary", Word: "Salary"},
	{Name: "bonus", Word: "Bonus"},
	{Name: "refund", Word: "Refund"},
	{Name: "work", Word: "Work"},
	{Name: "donation", Word: "Donation"},
	{Name: "beauty", Word: "Beauty"},
	{Name: "subscriptions", Word: "Subscriptions"},
	{Name: "party", Word: "Party"},
	{Name: "other-income", Word: "Other income"},
	{Name: "other", Word: "Other"},
}

var (
	byName map[string]Glyph
	byWord map[string]string
)

func init() {
	byName = make(map[string]Glyph, len(list))
	byWord = make(map[string]string, len(list))
	for _, g := range list {
		byName[g.Name] = g
		byWord[strings.ToLower(g.Word)] = g.Name
	}
}

// All returns a copy of the fixed list of glyphs in display order.
func All() []Glyph { return slices.Clone(list) }

// Names returns the glyph names in display order.
func Names() []string {
	out := make([]string, len(list))
	for i, g := range list {
		out[i] = g.Name
	}
	return out
}

// Words returns the plain English words for all glyphs in display order.
func Words() []string {
	out := make([]string, len(list))
	for i, g := range list {
		out[i] = g.Word
	}
	return out
}

// Valid reports whether name is in the fixed list of glyphs.
func Valid(name string) bool {
	_, ok := byName[name]
	return ok
}

// Clean returns name if it is in the fixed list, or empty otherwise. Unknown stored names count as
// empty and never produce an error when reading.
func Clean(name string) string {
	if Valid(name) {
		return name
	}
	return ""
}

// Word returns the plain English word for name, or empty if name is not in the fixed list.
func Word(name string) string { return byName[name].Word }

// ByWord maps a plain word from the fixed list back to its glyph name, ignoring case and outer
// spaces. Unknown words return false.
func ByWord(word string) (string, bool) {
	name, ok := byWord[strings.ToLower(strings.TrimSpace(word))]
	return name, ok
}

// For returns the glyph name to show for category: its chosen icon, else a guess from its name,
// else that of parent (chosen or guessed), else the default for income or spending.
func For(category domain.Category, parent *domain.Category) string {
	var parents []domain.Category
	if parent != nil {
		parents = []domain.Category{*parent}
	}
	return ForChain(category, parents)
}

// ForChain is like For, checking each ancestor in parents from nearest to outermost before falling
// back to the default glyph for category.Kind.
func ForChain(category domain.Category, parents []domain.Category) string {
	if chosen := Clean(category.Icon); chosen != "" {
		return chosen
	}
	if guessed := Guess(category.Name); guessed != "" {
		return guessed
	}
	for _, p := range parents {
		if chosen := Clean(p.Icon); chosen != "" {
			return chosen
		}
		if guessed := Guess(p.Name); guessed != "" {
			return guessed
		}
	}
	if category.Kind == domain.KindIncome {
		return DefaultIncome
	}
	return DefaultSpending
}
