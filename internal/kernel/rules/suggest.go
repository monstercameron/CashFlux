// SPDX-License-Identifier: MIT

package rules

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/rulesuggest"
)

// dismissedKey names the value that holds when each suggestion was dismissed, as a JSON object of
// Unix seconds.
const dismissedKey = "cashflux:rulesuggest:dismissed"

// quiet is how long a dismissed suggestion stays away.
const quiet = 30 * 24 * time.Hour

// suggestions returns the rules worth adding from the last 12 months, without the dismissed ones.
func suggestions(r kernel.Reader, h *household, now time.Time) ([]Suggestion, error) {
	dismissed, err := dismissals(r)
	if err != nil {
		return nil, err
	}
	var out []Suggestion
	for _, s := range h.ideas() {
		if at, ok := dismissed[s.Key]; !ok || now.Sub(time.Unix(at, 0)) >= quiet {
			out = append(out, s)
		}
	}
	return out, nil
}

func (h *household) ideas() []Suggestion {
	var out []Suggestion
	for _, idea := range rulesuggest.Find(h.filer, h.lately()) {
		out = append(out, Suggestion{
			Key: strings.ToLower(idea.Text) + "|" + idea.CategoryID, Text: idea.Text,
			Category: h.category(idea.CategoryID), Agree: idea.Agree, Seen: idea.Seen,
		})
	}
	return out
}

// dismissals reads the stored times. A damaged value counts as none: the worst it can do is offer
// a suggestion again.
func dismissals(r kernel.Reader) (map[string]int64, error) {
	raw, _, err := kernel.Value(r, kernel.Values, dismissedKey)
	if err != nil {
		return nil, err
	}
	var out map[string]int64
	if json.Unmarshal([]byte(raw), &out) != nil || out == nil {
		out = make(map[string]int64)
	}
	return out, nil
}

func (s service) Accept(ctx context.Context, key, id string) (kernel.Receipt, error) {
	return s.do(ctx, "rules.accept", func(tx *kernel.Tx) error {
		h, err := load(tx, tx.Now(), tx.Today())
		if err != nil {
			return err
		}
		if r, ok := h.find(id); ok && strings.ToLower(r.Match)+"|"+r.SetCategoryID == key {
			return nil // submitted twice
		}
		for _, idea := range h.ideas() {
			if idea.Key == key {
				return add(tx, h, rules.Rule{ID: id, Match: idea.Text, SetCategoryID: idea.Category.ID})
			}
		}
		return fmt.Errorf("%w: the suggestion no longer holds", kernel.ErrNotFound)
	})
}

func (s service) Dismiss(ctx context.Context, key string) (kernel.Receipt, error) {
	return s.do(ctx, "rules.dismiss", func(tx *kernel.Tx) error {
		dismissed, err := dismissals(tx)
		if err != nil {
			return err
		}
		maps.DeleteFunc(dismissed, func(_ string, at int64) bool { return tx.Now().Sub(time.Unix(at, 0)) >= quiet })
		if _, already := dismissed[key]; already {
			return nil
		}
		dismissed[key] = tx.Now().Unix()
		raw, err := json.Marshal(dismissed)
		if err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, dismissedKey, string(raw))
	})
}
