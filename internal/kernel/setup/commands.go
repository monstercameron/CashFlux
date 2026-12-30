// SPDX-License-Identifier: MIT

package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

func (s service) SetCurrency(ctx context.Context, code string, weekStart WeekStart) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "setup.setCurrency", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		f, err := read(tx)
		if err != nil {
			return err
		}
		other := code != f.settings.BaseCurrency
		var problems kernel.Problems
		switch {
		case other && !slices.Contains(currency.Codes(), code):
			problems.Add("currency", ProblemCurrency)
		case other && f.fixed:
			problems.Add("currency", ProblemCurrencyFixed)
		}
		if !slices.Contains([]WeekStart{prefs.WeekSunday, prefs.WeekMonday, prefs.WeekSaturday}, weekStart) {
			problems.Add("weekStart", ProblemWeekStart)
		}
		if err := problems.Err(); err != nil {
			return err
		}
		if other {
			next := f.settings
			next.BaseCurrency, next.FXRates, next.FXUpdatedAt = code, nil, nil
			if err := kernel.PutSettings(tx, next); err != nil {
				return err
			}
		}
		if weekStart != f.prefs.WeekStart {
			next := f.prefs
			next.WeekStart = weekStart
			if err := kernelread.MoveBudgets(tx, f.prefs, next); err != nil {
				return err
			}
			if err := changePreferences(tx, func(fields map[string]json.RawMessage) error {
				raw, err := json.Marshal(weekStart)
				fields["weekStart"] = raw
				return err
			}); err != nil {
				return err
			}
		} else if !other && f.chosen() {
			return nil // Nothing is new, not even that somebody has decided.
		}
		return kernel.SetValue(tx, kernel.Values, keyConfirmed, set)
	}})
}

func (s service) Skip(ctx context.Context, step Step) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "setup.skip", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		now, err := page(tx, View{}, tx.Today(), true, s.k.Allows(kernel.ManageMembers))
		if err != nil {
			return err
		}
		at := slices.IndexFunc(now.Steps, func(s StepState) bool { return s.Step == step })
		if at < 0 {
			return refused(ProblemStep)
		}
		if now.Steps[at].Done || now.Steps[at].Skipped {
			return nil
		}
		f, err := read(tx)
		if err != nil {
			return err
		}
		names := []string{string(step)}
		for _, skipped := range f.skipped {
			names = append(names, string(skipped))
		}
		slices.Sort(names)
		return kernel.SetValue(tx, kernel.Values, keySkipped, strings.Join(slices.Compact(names), ","))
	}})
}

// changePreferences changes single preferences and leaves all others as they are stored, those that
// this version does not know included.
func changePreferences(tx *kernel.Tx, change func(fields map[string]json.RawMessage) error) error {
	raw, _, err := kernel.Stored(tx, kernel.SettingValues, prefs.StorageKey)
	if err != nil {
		return err
	}
	fields := make(map[string]json.RawMessage)
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &fields); err != nil {
			return fmt.Errorf("read preferences: %w", err)
		}
	}
	before := maps.Clone(fields)
	if err := change(fields); err != nil {
		return err
	}
	if maps.EqualFunc(before, fields, func(a, b json.RawMessage) bool { return bytes.Equal(a, b) }) {
		return nil
	}
	text, err := json.Marshal(fields)
	if err != nil {
		return fmt.Errorf("encode preferences: %w", err)
	}
	return kernel.SetValue(tx, kernel.SettingValues, prefs.StorageKey, string(text))
}
