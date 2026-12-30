// SPDX-License-Identifier: MIT

package investments

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

func setTargets(tx *kernel.Tx, targets []Target) error {
	var problems kernel.Problems
	stored := []storedTarget{}
	seen, sum := map[Class]bool{}, 0
	for _, target := range targets {
		known := slices.Contains(Classes(), target.Class) && !seen[target.Class]
		seen[target.Class] = true
		switch {
		case !known:
			problems.Add("targets", ProblemRange)
		case target.Percent == nil:
		case *target.Percent < 0:
			problems.Add("targets", ProblemNegative)
		case *target.Percent > WholePercent:
			problems.Add("targets", ProblemRange)
		default:
			percent, err := quantity.FromMinor(int64(*target.Percent), 2)
			if err != nil {
				return err
			}
			sum += *target.Percent
			stored = append(stored, storedTarget{AssetClass: string(target.Class), Pct: percent})
		}
	}
	if err := problems.Err(); err != nil {
		return err
	}
	if len(stored) == 0 {
		return kernel.ClearValue(tx, kernel.SettingValues, keyTargets)
	}
	if sum != WholePercent {
		percent, err := quantity.FromMinor(int64(sum), 2)
		return cmp.Or(err, problem("targets", ProblemTargets, Decimal(percent)))
	}
	return setJSON(tx, keyTargets, stored)
}

func setJSON(tx *kernel.Tx, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("investments: write %s: %w", key, err)
	}
	return kernel.SetValue(tx, kernel.SettingValues, key, string(raw))
}

// read reads the table of an index. Without a table nothing is read, which is what a form shows
// before somebody has typed.
func (x Index) read() (holdings.IndexReading, error) {
	reading, err := holdings.ReadIndex(strings.TrimSpace(x.Name), x.Table)
	switch {
	case errors.Is(err, holdings.ErrTooLong):
		return reading, problem("table", ProblemTable)
	case errors.Is(err, holdings.ErrDuplicateDay):
		return reading, problem("table", ProblemIndexDuplicate)
	case errors.Is(err, holdings.ErrEmpty):
		return holdings.IndexReading{}, nil
	}
	return reading, err
}

func (x Index) preview() (IndexPreview, error) {
	reading, err := x.read()
	if err != nil {
		return IndexPreview{}, err
	}
	out := IndexPreview{Days: len(reading.Index.Points), Unread: len(reading.Unread)}
	out.From, out.To, _ = reading.Index.Span()
	return out, nil
}

func setIndex(tx *kernel.Tx, x Index) error {
	reading, err := x.read()
	if err != nil {
		return err
	}
	var problems kernel.Problems
	if strings.TrimSpace(x.Name) == "" {
		problems.Add("name", ProblemMissing)
	}
	if len(reading.Index.Points) < 2 {
		problems.Add("table", ProblemIndex)
	}
	today := dayOf(tx.Now())
	if slices.ContainsFunc(reading.Index.Points, func(p holdings.IndexPoint) bool { return dayOf(p.Day).After(today) }) {
		problems.Add("table", ProblemFuture)
	}
	if err := problems.Err(); err != nil {
		return err
	}
	return setJSON(tx, keyIndex, reading.Index)
}
