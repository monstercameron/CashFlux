// SPDX-License-Identifier: MIT

package rules

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dismissed"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/rulesuggest"
)

// sentAway are the suggestions that somebody dismissed.
const sentAway = dismissed.List("cashflux:rulesuggest:dismissed")

// suggestions returns the rules worth adding from the last 12 months, without the dismissed ones.
func suggestions(r kernel.Reader, h *household, now time.Time) ([]Suggestion, error) {
	times, err := sentAway.Read(r)
	if err != nil {
		return nil, err
	}
	var out []Suggestion
	for _, s := range h.ideas() {
		if !times.Away(s.Key, now) {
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
	return s.do(ctx, "rules.dismiss", func(tx *kernel.Tx) error { return sentAway.Add(tx, key) })
}
