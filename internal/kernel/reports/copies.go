// SPDX-License-Identifier: MIT

package reports

import (
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reportsnap"
)

// keyCopies is where, in Values, earlier versions kept snapshots of reports.
const keyCopies = "cashflux:report-snapshots"

func (f *facts) copies() ([]Copy, error) { return readCopies(f.r) }

// readCopies returns the snapshots, the newest first.
func readCopies(r kernel.Reader) ([]Copy, error) {
	snapshots, err := stored[[]reportsnap.Snapshot](r, kernel.Values, keyCopies)
	if err != nil {
		return nil, err
	}
	var out []Copy
	for _, s := range snapshots {
		in, spent := money.New(s.Income, s.Base), money.New(s.Expense, s.Base)
		left, err := in.Sub(spent)
		if err != nil {
			return nil, fmt.Errorf("reports: snapshot %q: %w", s.ID, err)
		}
		out = append(out, Copy{
			ID: s.ID, Name: s.DisplayLabel(), Kept: s.TakenAt, In: in, Out: spent, Left: left,
			Categories: copied(s.Categories, s.Base), Shops: copied(s.Payees, s.Base),
		})
	}
	slices.SortStableFunc(out, func(a, b Copy) int { return b.Kept.Compare(a.Kept) })
	return out, nil
}

func copied(lines []reportsnap.LabelAmount, code string) []Line {
	var out []Line
	for _, line := range lines {
		next := Line{Name: line.Label, Amount: money.New(line.Amount, code)}
		if line.Label == "" {
			next.Kind = NoValue
		}
		out = append(out, next)
	}
	return out
}

func removeCopy(tx *kernel.Tx, copyID string) error {
	snapshots, err := stored[[]reportsnap.Snapshot](tx, kernel.Values, keyCopies)
	if err != nil {
		return err
	}
	if _, found := reportsnap.ByID(snapshots, copyID); !found {
		return fmt.Errorf("%w (snapshot %q)", kernel.ErrNotFound, copyID)
	}
	return store(tx, kernel.Values, keyCopies, reportsnap.Remove(snapshots, copyID))
}
