// SPDX-License-Identifier: MIT

package importdraft

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/catsuggest"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/staging"
)

// SuggestionNote records why a row received a category suggestion or why it
// was intentionally left pending for manual confirmation.
type SuggestionNote struct {
	// Basis is one of "rule", "history", "merchant", "p2p", or "conflict".
	Basis        string
	Category     string
	HistoryCount int
}

// IsPersonToPerson reports whether description looks like a person-to-person
// payment whose purpose cannot be inferred reliably from the recipient alone.
func IsPersonToPerson(description string) bool {
	lower := strings.ToLower(strings.TrimSpace(description))
	if lower == "" {
		return false
	}
	for _, token := range []string{"zelle", "venmo", "cash app", "cashapp", "paypal", "apple cash", "e-transfer", "etransfer", "p2p"} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

// SuggestLocal applies user rules, 90%-similar categorized history, then the
// offline merchant dictionary without sending any data. Existing categories,
// stable IDs and other row fields are preserved.
func SuggestLocal(rows []extract.Row, userRules []rules.Rule, categories []domain.Category, history []domain.Transaction, decimals int) []extract.Row {
	updated, _ := SuggestLocalWithNotes(rows, userRules, categories, history, decimals)
	return updated
}

// SuggestLocalWithNotes is like SuggestLocal and also returns per-row
// explanation notes (keyed by row.ID) stating the basis of each suggestion or
// why an ambiguous row (such as a person-to-person payment or conflicting
// payee history) was left pending for confirmation.
func SuggestLocalWithNotes(rows []extract.Row, userRules []rules.Rule, categories []domain.Category, history []domain.Transaction, decimals int) ([]extract.Row, map[string]SuggestionNote) {
	updated := append([]extract.Row(nil), rows...)
	notes := make(map[string]SuggestionNote)
	matchedHistory := newCategoryHistoryIndex(history, categories)
	for i, row := range updated {
		if row.Category != "" {
			continue
		}
		minor, err := staging.ParseAmount(row.Amount, decimals)
		if err != nil {
			continue
		}
		ruleCategory := rules.Category(userRules, row.Description, row.Description)
		if ruleCategory == "" {
			matches, _ := matchedHistory.match(row.Description, minor > 0)
			if len(matches) > 1 {
				notes[row.ID] = SuggestionNote{Basis: "conflict"}
				continue // conflicting past choices need a person's review
			}
			if len(matches) == 1 {
				name := matchedHistory.names[matches[0].categoryID]
				updated[i].Category = name
				notes[row.ID] = SuggestionNote{Basis: "history", Category: name, HistoryCount: matches[0].count}
				continue
			}
			if IsPersonToPerson(row.Description) {
				notes[row.ID] = SuggestionNote{Basis: "p2p"}
				continue // person-to-person payments without history stay pending
			}
		}
		suggestion, ok := catsuggest.Resolve(catsuggest.Input{
			Desc: row.Description, AmountMinor: minor, Categories: categories,
			RuleCategoryID: ruleCategory,
		})
		if !ok {
			continue
		}
		for _, cat := range categories {
			if cat.ID == suggestion.CategoryID {
				updated[i].Category = cat.Name
				basis := "merchant"
				if ruleCategory != "" {
					basis = "rule"
				}
				notes[row.ID] = SuggestionNote{Basis: basis, Category: cat.Name}
				break
			}
		}
	}
	return updated, notes
}

// Suggest applies all local suggestions as one immutable draft change.
func (m *Model) Suggest(userRules []rules.Rule, categories []domain.Category, history []domain.Transaction, decimals int) {
	rows, notes := SuggestLocalWithNotes(m.Rows, userRules, categories, history, decimals)
	m.Rows = rows
	if m.SuggestionNotes == nil {
		m.SuggestionNotes = map[string]SuggestionNote{}
	}
	for id, note := range notes {
		m.SuggestionNotes[id] = note
	}
	m.changed()
}
