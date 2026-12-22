// SPDX-License-Identifier: MIT

package transactions

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
)

// asidesKey is where it is stored which transactions somebody put off or is done with.
const asidesKey = "cashflux:review-resolutions"

func readAsides(r kernel.Reader) (reviewqueue.Resolutions, error) {
	out := reviewqueue.Resolutions{}
	raw, ok, err := kernel.Value(r, kernel.SettingValues, asidesKey)
	if err != nil || !ok || raw == "" {
		return out, err
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("transactions: read what was put off: %w", err)
	}
	return out, nil
}

// saveAsides stores what was put off, without what has come back since.
func saveAsides(tx *kernel.Tx, asides reviewqueue.Resolutions) error {
	asides.Prune(tx.Now())
	if len(asides) == 0 {
		return kernel.ClearValue(tx, kernel.SettingValues, asidesKey)
	}
	raw, err := json.Marshal(asides)
	if err != nil {
		return fmt.Errorf("transactions: write what was put off: %w", err)
	}
	return kernel.SetValue(tx, kernel.SettingValues, asidesKey, string(raw))
}

// waiting reports whether a transaction needs a decision.
func (b *books) waiting(t domain.Transaction) (bool, error) {
	tier, err := b.tier(t)
	return tier != "", err
}

// tier says where in the review a transaction stands, or nowhere.
func (b *books) tier(t domain.Transaction) (TierKind, error) {
	if b.asides == nil {
		var err error
		if b.asides, err = readAsides(b.r); err != nil {
			return "", err
		}
	}
	if b.later(t) || t.IsBalanceCheckpoint() || b.asides.Suppressed(t.ID, b.now) {
		return "", nil
	}
	if t.IsTransfer() {
		if b.unpaired(t) {
			return TierBroken, nil
		}
		return "", nil
	}
	if t.HasSplits() && !t.SplitsReconcile() {
		return TierBroken, nil
	}
	unfiled := b.unfiled(t)
	if unfiled {
		t.CategoryID = "" // it may have one that is gone
	}
	if _, ok := b.unlinked().Maybe[t.ID]; ok && unfiled && !t.Reviewed && t.CountsInReports() {
		return TierTransfer, nil
	}
	if !reviewqueue.Needs(t) {
		return "", nil
	}
	suggested, err := b.suggest(t)
	switch {
	case err != nil:
		return "", err
	case suggested == nil:
		return TierOpen, nil
	case suggested.Sure:
		return TierSure, nil
	default:
		return TierUnsure, nil
	}
}

// inAWeek is when something that is put off now comes back: when that day starts where the household is.
func inAWeek(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day()+7, 0, 0, 0, 0, now.Location())
}
