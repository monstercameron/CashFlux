// SPDX-License-Identifier: MIT

// Package rulesuggest proposes rules from how a household files its transactions by hand: when
// nearly everything from one merchant goes into the same category and no rule sees to that yet,
// one could. It counts, it does not guess, and every proposal carries the counts behind it.
package rulesuggest

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/rules"
)

const (
	enough   = 3 // transactions of a merchant that make a habit
	shortest = 3 // letters a text needs to mean something
)

// habitual reports whether so many of all is a habit: four in five.
func habitual(some, all int) bool { return some*5 >= all*4 }

// Idea is a rule worth having.
type Idea struct {
	// Text is what the rule would look for, as it is best shown.
	Text       string
	CategoryID string
	// Agree of the Seen transactions with this text are in the category.
	Agree, Seen int
}

// habit is what is known about one text.
type habit struct {
	Idea
	covered int            // how many a rule files, or are filed by the category's name already
	into    map[string]int // transactions for each category
}

// Find returns the rules worth having, best supported first.
func Find(f *ruleapply.Filer, transactions []domain.Transaction) []Idea {
	habits := make(map[string]*habit)
	for _, t := range transactions {
		if !ruleapply.Concerns(t) || t.HasSplits() || t.CategoryID == "" {
			continue
		}
		text := textOf(f, t)
		key := strings.ToLower(text)
		if utf8.RuneCountInString(key) < shortest {
			continue
		}
		h := habits[key]
		if h == nil {
			h = &habit{Idea: Idea{Text: text}, into: make(map[string]int)}
			habits[key] = h
		}
		h.Seen++
		h.into[t.CategoryID]++
		if r := f.Decide(t).By(rules.SetsCategory); r != nil && (r.ID != "" || r.SetCategoryID == t.CategoryID) {
			h.covered++
		}
	}
	for _, h := range habits {
		for category, n := range h.into {
			if n > h.Agree || n == h.Agree && category < h.CategoryID {
				h.CategoryID, h.Agree = category, n
			}
		}
	}
	crossed := crossing(habits)
	var out []Idea
	for key, h := range habits {
		if h.settled() && !habitual(h.covered, h.Seen) && !crossed[key] && f.HasCategory(h.CategoryID) {
			out = append(out, h.Idea)
		}
	}
	slices.SortFunc(out, func(a, b Idea) int {
		return cmp.Or(cmp.Compare(b.Agree, a.Agree), strings.Compare(a.Text, b.Text))
	})
	return out
}

// For returns the idea about one merchant, if there is one.
func For(f *ruleapply.Filer, transactions []domain.Transaction, payee string) (Idea, bool) {
	want := textOf(f, domain.Transaction{Payee: payee})
	for _, idea := range Find(f, transactions) {
		if strings.EqualFold(idea.Text, want) {
			return idea, true
		}
	}
	return Idea{}, false
}

// textOf returns the name a transaction is shown under, else its description.
func textOf(f *ruleapply.Filer, t domain.Transaction) string {
	return cmp.Or(f.Facts(t).Shown, strings.TrimSpace(t.Desc))
}

func (h *habit) settled() bool { return h.Seen >= enough && habitual(h.Agree, h.Seen) }

// crossing returns the texts that a longer one contains and that goes elsewhere: a rule for "Uber"
// would take what is from "Uber Eats" with it.
func crossing(habits map[string]*habit) map[string]bool {
	out := make(map[string]bool)
	for longer, h := range habits {
		if !h.settled() {
			continue
		}
		for short, sh := range habits {
			if len(short) >= len(longer) || (sh.CategoryID == h.CategoryID && sh.settled()) {
				continue
			}
			if containsWordStart(longer, short) {
				out[short] = true
			}
		}
	}
	return out
}

// containsWordStart reports whether short occurs in longer at a position not immediately
// preceded by a letter or digit.
func containsWordStart(longer, short string) bool {
	if short == "" {
		return false
	}
	for from := 0; ; {
		at := strings.Index(longer[from:], short)
		if at < 0 {
			return false
		}
		at += from
		if at == 0 {
			return true
		}
		prev, _ := utf8.DecodeLastRuneInString(longer[:at])
		if !unicode.IsLetter(prev) && !unicode.IsDigit(prev) {
			return true
		}
		from = at + 1
	}
}
