// SPDX-License-Identifier: MIT

package kernelread

import "github.com/monstercameron/CashFlux/internal/domain"

// SureAfter is how many payments of a payee a person has to file in one category, and none in another,
// before the app files the next one there by itself.
const SureAfter = 3

// Habit is the category in which most payments of a payee are filed.
type Habit struct {
	CategoryID string
	// Count is how many are there, whoever filed them.
	Count int
	// Sure is set when a person filed or confirmed at least SureAfter of them, none is in a second category,
	// and nobody took one out of it that has no category since.
	// Only Transaction.Reviewed says that a person did. What the app or an AI service filed does not count, or
	// their guesses would become the household's habit.
	Sure bool
}

// Habits are the categories in which a household filed its payments.
type Habits struct {
	HabitBook
	payee func(*domain.Transaction) string
}

// HabitBook is what Habits learned, by payee. It keeps none of the transactions and never changes, so it
// can be kept for the next question.
type HabitBook struct {
	past map[payeeWay]habitCounts
	// doubts are the payees of which a person took the category off a payment that has none since.
	doubts map[payeeWay]bool
}

// habitCounts stores the first seen category inline so single-category payees (the vast majority)
// allocate no inner map.
type habitCounts struct {
	firstCat string
	first    filedThere
	extra    map[string]filedThere
}

// payeeWay is a payee together with the direction of the money, because money back is not filed like a
// purchase.
type payeeWay struct {
	payee   string
	comesIn bool
}

type filedThere struct{ all, byPerson int }

// NewHabits learns from transactions. Only these categories exist, and payee returns the same text for every
// transaction of a payee.
func NewHabits(transactions []domain.Transaction, categories []domain.Category, payee func(domain.Transaction) string) *Habits {
	b := NewHabitBuilder(categories, func(t *domain.Transaction) string { return payee(*t) })
	for i := range transactions {
		b.Add(&transactions[i])
	}
	return b.Build()
}

// HabitBuilder incrementally builds Habits one transaction at a time so callers streaming via
// kernel.EachRef avoid cloning the full transactions table.
type HabitBuilder struct {
	habits *Habits
	known  map[string]bool
}

// NewHabitBuilder prepares a streaming HabitBuilder for the given categories and payee resolver.
func NewHabitBuilder(categories []domain.Category, payee func(*domain.Transaction) string) *HabitBuilder {
	known := make(map[string]bool, len(categories))
	for _, c := range categories {
		known[c.ID] = true
	}
	return &HabitBuilder{
		habits: &Habits{payee: payee, HabitBook: HabitBook{past: make(map[payeeWay]habitCounts, 64)}},
		known:  known,
	}
}

// Add incorporates one transaction into the learned habits. It keeps nothing of it.
func (b *HabitBuilder) Add(t *domain.Transaction) {
	h := b.habits
	if t.CategoryID == "" && t.Filing == domain.FilingRefused && !t.IsTransfer() {
		if h.doubts == nil {
			h.doubts = make(map[payeeWay]bool, 8)
		}
		h.doubts[h.wayOf(t)] = true
	}
	if !b.known[t.CategoryID] || t.IsTransfer() || t.CorrectsBalance() || t.HasSplits() {
		return
	}
	way := h.wayOf(t)
	entry := h.past[way]
	if entry.firstCat == "" || entry.firstCat == t.CategoryID {
		entry.firstCat = t.CategoryID
		entry.first.all++
		if t.Reviewed {
			entry.first.byPerson++
		}
	} else {
		if entry.extra == nil {
			entry.extra = make(map[string]filedThere, 2)
		}
		n := entry.extra[t.CategoryID]
		n.all++
		if t.Reviewed {
			n.byPerson++
		}
		entry.extra[t.CategoryID] = n
	}
	h.past[way] = entry
}

// Build returns the completed Habits.
func (b *HabitBuilder) Build() *Habits { return b.habits }

func (h *Habits) wayOf(t *domain.Transaction) payeeWay {
	return payeeWay{h.payee(t), !t.Amount.IsNegative()}
}

// Of returns the habit for the payee of a transaction. There is none for a payee without a name, a new one,
// or one that no category has more than half of.
func (h *Habits) Of(t domain.Transaction) (Habit, bool) {
	return h.Named(h.payee(&t), !t.Amount.IsNegative())
}

// Named is Of for a payee as the function given to NewHabits calls it. comesIn says that they pay.
func (h HabitBook) Named(payee string, comesIn bool) (Habit, bool) {
	way := payeeWay{payee, comesIn}
	if way.payee == "" {
		return Habit{}, false
	}
	entry, ok := h.past[way]
	if !ok || entry.firstCat == "" {
		return Habit{}, false
	}
	if len(entry.extra) == 0 {
		sure := entry.first.byPerson >= SureAfter && !h.doubts[way]
		return Habit{CategoryID: entry.firstCat, Count: entry.first.all, Sure: sure}, true
	}
	most := Habit{CategoryID: entry.firstCat, Count: entry.first.all}
	byPerson := entry.first.byPerson
	total := entry.first.all
	for id, n := range entry.extra {
		total += n.all
		if n.all > most.Count {
			most.CategoryID, most.Count, byPerson = id, n.all, n.byPerson
		}
	}
	if 2*most.Count <= total {
		return Habit{}, false
	}
	most.Sure = most.Count == total && byPerson >= SureAfter && !h.doubts[way]
	return most, true
}
