// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Unusable reports whether a saved budget holds a period, history date or limit amount that this
// version cannot read, so pages can leave it out and name it instead of failing to open.
func Unusable(b domain.Budget) error {
	if b.Period != "" && !b.Period.Valid() {
		return fmt.Errorf("budget %q: unsupported budget period %q", b.ID, b.Period)
	}
	if b.Direction != "" && b.Direction != domain.DirectionSpend && b.Direction != domain.DirectionSave {
		return fmt.Errorf("budget %q: unsupported budget direction %q", b.ID, b.Direction)
	}
	for day, p := range b.PeriodHistory {
		if _, err := time.Parse(dateutil.Layout, day); err != nil {
			return fmt.Errorf("budget %q: period history date %q: %w", b.ID, day, err)
		}
		if !p.Valid() {
			return fmt.Errorf("budget %q: unsupported budget period %q on %s", b.ID, p, day)
		}
	}
	for day, dir := range b.DirectionHistory {
		if _, err := time.Parse(dateutil.Layout, day); err != nil {
			return fmt.Errorf("budget %q: direction history date %q: %w", b.ID, day, err)
		}
		if dir != "" && dir != domain.DirectionSpend && dir != domain.DirectionSave {
			return fmt.Errorf("budget %q: unsupported budget direction %q on %s", b.ID, dir, day)
		}
	}
	for day, covers := range b.PeriodCovers {
		if _, err := time.Parse(dateutil.Layout, day); err != nil {
			return fmt.Errorf("budget %q: period cover date %q: %w", b.ID, day, err)
		}
		for other, amount := range covers {
			if !money.Keepable(amount) {
				return fmt.Errorf("budget %q: period cover %s on %s: %w", b.ID, other, day, money.ErrOverflow)
			}
		}
	}
	for day, was := range b.CarriedUntil {
		if _, err := time.Parse(dateutil.Layout, day); err != nil {
			return fmt.Errorf("budget %q: carried until date %q: %w", b.ID, day, err)
		}
		if was.CapPeriods < 0 {
			return fmt.Errorf("budget %q: invalid carry cap %d on %s", b.ID, was.CapPeriods, day)
		}
	}
	for day, amount := range b.LimitHistory {
		if _, err := time.Parse(dateutil.Layout, day); err != nil {
			return fmt.Errorf("budget %q: limit history date %q: %w", b.ID, day, err)
		}
		if amount > money.MaxKept || amount < -money.MaxKept {
			return fmt.Errorf("budget %q: limit history on %s: %w", b.ID, day, money.ErrOverflow)
		}
	}
	for day, amount := range b.ReleasedCarry {
		if _, err := time.Parse(dateutil.Layout, day); err != nil {
			return fmt.Errorf("budget %q: released carry date %q: %w", b.ID, day, err)
		}
		if amount > money.MaxKept || amount < -money.MaxKept {
			return fmt.Errorf("budget %q: released carry on %s: %w", b.ID, day, money.ErrOverflow)
		}
	}
	if b.Limit.Amount > money.MaxKept || b.Limit.Amount < -money.MaxKept {
		return fmt.Errorf("budget %q: %w", b.ID, money.ErrOverflow)
	}
	return nil
}
