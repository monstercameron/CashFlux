// SPDX-License-Identifier: MIT

package categories

import (
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// uneven reports whether a transaction is split and still counts whole, because its parts do not
// add up to it. What it counts for says so, and not the parts: that way the two cannot disagree.
func uneven(entry lookback.Entry) bool {
	return entry.Transaction.HasSplits() && len(entry.Lines) == 1 && entry.Lines[0].Split == (domain.CategorySplit{})
}

// unevens says what the transactions come to whose parts do not add up to them.
func (f *figures) unevens() (Uneven, error) {
	if len(f.uneven) == 0 {
		return Uneven{}, nil
	}
	var all sum
	for _, entry := range f.uneven {
		amount, missing, err := valueOf(entry, entry.Lines[0])
		if err != nil {
			return Uneven{}, err
		}
		if err := all.add(amount, missing); err != nil {
			return Uneven{}, err
		}
	}
	out := Uneven{Count: len(f.uneven), Total: f.shown(&all)}
	if out.Count > 1 {
		return out, nil
	}
	t := f.uneven[0].Transaction
	out.ID, out.Payee, out.Category, out.Income = t.ID, t.Payee, f.byID[t.CategoryID].Name, f.uneven[0].Kind == counted.Income
	var err error
	if out.Amount, err = t.Amount.AbsChecked(); err != nil {
		return Uneven{}, err
	}
	out.Gap, out.Over, err = gap(t)
	return out, err
}

// gap returns how far the parts of a transaction are from its amount, and whether they are more.
func gap(t domain.Transaction) (money.Money, bool, error) {
	parts, err := domain.SplitsTotalChecked(t.Splits)
	if err != nil {
		return money.Money{}, false, err
	}
	parts.Currency = t.Amount.Currency
	apart, err := t.Amount.Sub(parts)
	if err != nil {
		return money.Money{}, false, err
	}
	if apart, err = apart.AbsChecked(); err != nil {
		return money.Money{}, false, err
	}
	partsAbs, err := parts.AbsChecked()
	if err != nil {
		return money.Money{}, false, err
	}
	totalAbs, err := t.Amount.AbsChecked()
	if err != nil {
		return money.Money{}, false, err
	}
	return apart, partsAbs.Amount > totalAbs.Amount, nil
}
