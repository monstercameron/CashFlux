// SPDX-License-Identifier: MIT

package tasks

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/tasksuggest"
)

// dismissedKey names the value that holds when each suggestion was dismissed or accepted, as a
// JSON object of Unix seconds.
const dismissedKey = "cashflux:tasksuggest:dismissed"

// quiet is how long a dismissed suggestion stays away. Its cause may still be there after that.
const quiet = 30 * 24 * time.Hour

func (s service) Suggestions(ctx context.Context) ([]Suggestion, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]Suggestion, error) {
		now, today := s.k.Now(), s.k.Today()
		found, err := scan(r, now)
		if err != nil {
			return nil, err
		}
		dismissed, err := dismissals(r)
		if err != nil {
			return nil, err
		}
		tasks, err := kernel.List(r, kernel.Tasks)
		if err != nil {
			return nil, err
		}
		type link struct {
			kind LinkKind
			id   string
		}
		listed := make(map[link]bool)
		for _, task := range tasks {
			if task.Status == domain.StatusOpen && task.RelatedID != "" {
				listed[link{task.RelatedType, task.RelatedID}] = true
			}
		}
		var out []Suggestion
		for _, f := range found {
			if at, ok := dismissed[f.Key]; ok && now.Sub(time.Unix(at, 0)) < quiet {
				continue
			}
			if listed[link{f.RelatedType, f.RelatedID}] {
				continue
			}
			out = append(out, Suggestion{Key: f.Key, Kind: f.Kind, Name: f.Name, Count: f.Count,
				Due: today.AddDate(0, 0, f.DueDays), Link: Link{Kind: f.RelatedType, ID: f.RelatedID, Name: f.Name}})
		}
		return out, nil
	})
}

func scan(r kernel.Reader, now time.Time) ([]tasksuggest.Suggestion, error) {
	settings, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	budgets, err := kernel.List(r, kernel.Budgets)
	if err != nil {
		return nil, err
	}
	in, err := kernelread.Budgets(r, now)
	if err != nil {
		return nil, err
	}
	return tasksuggest.Scan(accounts, budgets, kernelread.FreshnessWindows(settings), in), nil
}

// dismissals reads the stored times. A damaged value counts as none: the worst it can do is
// offer a suggestion again.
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

func dismiss(tx *kernel.Tx, key string) error {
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
}

func (s service) AcceptSuggestion(ctx context.Context, key, id, title string) (kernel.Receipt, error) {
	return s.do(ctx, "tasks.acceptSuggestion", func(tx *kernel.Tx) error {
		if task, ok, err := kernel.Get(tx, kernel.Tasks, id); err != nil {
			return err
		} else if ok && task.Source == domain.SourceNudge {
			return nil // submitted twice
		}
		found, err := scan(tx, tx.Now())
		if err != nil {
			return err
		}
		for _, f := range found {
			if f.Key != key {
				continue
			}
			var problems kernel.Problems
			if strings.TrimSpace(title) == "" {
				problems.Add("title", ProblemTitle)
				return problems.Err()
			}
			task := domain.Task{ID: id, Title: strings.TrimSpace(title), Status: domain.StatusOpen, Priority: Medium,
				Source: domain.SourceNudge, Due: tx.Today().AddDate(0, 0, f.DueDays),
				RelatedType: f.RelatedType, RelatedID: f.RelatedID, Resolve: f.Resolve}
			if err := create(tx, task); err != nil {
				return err
			}
			return dismiss(tx, key)
		}
		return fmt.Errorf("%w: suggestion %q", kernel.ErrNotFound, key)
	})
}

func (s service) DismissSuggestion(ctx context.Context, key string) (kernel.Receipt, error) {
	return s.do(ctx, "tasks.dismissSuggestion", func(tx *kernel.Tx) error { return dismiss(tx, key) })
}
