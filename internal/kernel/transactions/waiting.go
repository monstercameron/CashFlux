// SPDX-License-Identifier: MIT

package transactions

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
)

// asidesKey is where it is stored which transactions somebody put off or is done with.
const asidesKey = "cashflux:review-resolutions"

func readAsides(r kernel.Reader) (reviewqueue.Resolutions, error) {
	out, ok, err := kernel.Saved[reviewqueue.Resolutions](r, kernel.SettingValues, asidesKey)
	if err != nil || !ok || out == nil {
		return reviewqueue.Resolutions{}, err
	}
	return out, nil
}

// saveAsides stores what was put off, without what has come back since.
func saveAsides(tx *kernel.Tx, asides reviewqueue.Resolutions) error {
	asides.Prune(tx.Now())
	if len(asides) == 0 {
		if raw, _, err := kernel.Stored(tx, kernel.SettingValues, asidesKey); err != nil || raw != "" && !json.Valid([]byte(raw)) {
			return err // nobody can read what was put off, and nothing is put off now
		}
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

// readPutOff reads once what somebody put off.
func (b *books) readPutOff() error {
	if b.asides != nil {
		return nil
	}
	var err error
	b.asides, err = readAsides(b.r)
	return err
}

// settled reports whether it is plain that nobody has to look at a transaction: a non-transfer
// payment in a category that exists without the review tag, or a reconciled split whose lines all
// have categories. That is most of them. tier says it of any other.
func (b *books) settled(t *domain.Transaction) bool {
	if t.TransferAccountID != "" {
		return false
	}
	if len(t.Splits) > 0 {
		return t.SplitsReconcile() && !b.lacksCategory(*t)
	}
	return t.CategoryID != "" && b.categoryInUse(t.CategoryID) != "" && !slices.ContainsFunc(t.Tags, func(tag string) bool { return strings.EqualFold(strings.TrimSpace(tag), reviewqueue.ReviewTag) })
}

// tier says where in the review a transaction stands, or nowhere.
func (b *books) tier(t domain.Transaction) (TierKind, error) {
	kind, _, err := b.tierWithSuggestion(t)
	return kind, err
}

func (b *books) hasCategory(id string) bool { return b.categoryInUse(id) != "" }

func (b *books) tierWithSuggestion(t domain.Transaction) (TierKind, *Suggestion, error) {
	if err := b.readPutOff(); err != nil {
		return "", nil, err
	}
	exists := b.hasCat
	if exists == nil {
		exists = b.hasCategory
	}
	waits := kernelread.Waiting{Exists: exists, Asides: b.asides, Now: b.now}
	if t.IsTransfer() {
		_, paired, err := b.otherSideID(t.ID)
		if err != nil {
			return "", nil, err
		}
		if paired {
			return "", nil, nil
		}
		unlinked, err := b.unlinked()
		if err != nil {
			return "", nil, err
		}
		waits.Orphans = unlinked.Orphans
		if !waits.Has(t) {
			return "", nil, nil
		}
		return TierBroken, nil, nil
	}
	if !waits.Has(t) {
		return "", nil, nil
	}
	if t.HasSplits() && (!t.SplitsReconcile() || b.lacksCategory(t)) {
		return TierBroken, nil, nil
	}
	if b.unfiled(t) && !t.Reviewed && t.CountsInReports() && !b.hasRefundLink(t.ID) {
		unlinked, err := b.unlinked()
		if err != nil {
			return "", nil, err
		}
		if other, ok := unlinked.Maybe[t.ID]; ok && !b.hasRefundLink(other.ID) {
			return TierTransfer, nil, nil
		}
	}
	suggested, err := b.suggest(t)
	switch {
	case err != nil:
		return "", nil, err
	case suggested != nil && suggested.Sure:
		return TierSure, suggested, nil
	case suggested != nil:
		return TierUnsure, suggested, nil
	case !b.unfiled(t):
		return TierCheck, nil, nil
	default:
		return TierOpen, nil, nil
	}
}
