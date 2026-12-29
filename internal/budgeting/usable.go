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
	for day, p := range b.PeriodHistory {
		if _, err := time.Parse(dateutil.Layout, day); err != nil {
			continue
		}
		if !p.Valid() {
			return fmt.Errorf("budget %q: unsupported budget period %q on %s", b.ID, p, day)
		}
	}
	for day := range b.LimitHistory {
		if _, err := time.Parse(dateutil.Layout, day); err != nil {
			return fmt.Errorf("budget %q: limit history date %q: %w", b.ID, day, err)
		}
	}
	if b.Limit.Amount > money.MaxKept || b.Limit.Amount < -money.MaxKept {
		return fmt.Errorf("budget %q: %w", b.ID, money.ErrOverflow)
	}
	return nil
}
