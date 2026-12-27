// SPDX-License-Identifier: MIT

package transactions

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// moneyBackKey is where it is stored which income categories a payment had before it was marked as money
// back, followed by the id of the payment.
const moneyBackKey = "cashflux:money-back:"

// incomeCategories are the income categories that a payment, or the lines of its split, had. A line that
// had none is "".
type incomeCategories struct {
	Category string   `json:"category,omitempty"`
	Lines    []string `json:"lines,omitempty"`
}

// followMoneyBack keeps income categories off money back, whoever sets the mark. Money back lowers the
// spending of its category, so $100 of salary would show as -$100 spent. When the mark goes, what was
// taken off comes back.
func followMoneyBack(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	for _, d := range deltas {
		was := d.Before != nil && d.Before.IsMoneyBack()
		is := d.After != nil && d.After.IsMoneyBack()
		switch {
		case is && !was && d.Before != nil:
			err = setIncomeAside(tx, *d.Before, *d.After)
		case was && !is:
			err = bringIncomeBack(tx, d.ID, d.After)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func isIncomeCategory(r kernel.Reader, id string) (bool, error) {
	if id == "" {
		return false, nil
	}
	category, ok, err := kernel.Get(r, kernel.Categories, id)
	return ok && category.Kind == domain.KindIncome, err
}

func setIncomeAside(tx *kernel.Tx, before, after domain.Transaction) error {
	var aside incomeCategories
	if income, err := isIncomeCategory(tx, after.CategoryID); err != nil {
		return err
	} else if income {
		after.CategoryID = ""
	}
	if after.CategoryID == "" && !after.HasSplits() {
		// A command may have taken it off already.
		if income, err := isIncomeCategory(tx, before.CategoryID); err != nil {
			return err
		} else if income {
			aside.Category = before.CategoryID
		}
	}
	lines, found := make([]string, len(after.Splits)), false
	after.Splits = slices.Clone(after.Splits)
	for i, line := range after.Splits {
		income, err := isIncomeCategory(tx, line.CategoryID)
		if err != nil {
			return err
		}
		if income {
			lines[i], after.Splits[i].CategoryID, found = line.CategoryID, "", true
		}
	}
	if found {
		aside.Lines = lines
	}
	if aside.Category == "" && !found {
		return nil
	}
	raw, err := json.Marshal(aside)
	if err != nil {
		return fmt.Errorf("transactions: write the categories of money back: %w", err)
	}
	if err := kernel.SetValue(tx, kernel.Values, moneyBackKey+after.ID, string(raw)); err != nil {
		return err
	}
	return kernel.Put(tx, kernel.Transactions, after)
}

// bringIncomeBack puts the categories back where nobody chose another one since. After is nil when the
// payment is gone.
func bringIncomeBack(tx *kernel.Tx, id string, after *domain.Transaction) error {
	raw, ok, err := kernel.Value(tx, kernel.Values, moneyBackKey+id)
	if err != nil || !ok {
		return err
	}
	if err := kernel.ClearValue(tx, kernel.Values, moneyBackKey+id); err != nil {
		return err
	}
	if after == nil || after.IsTransfer() || !after.Amount.IsPositive() {
		return nil
	}
	var aside incomeCategories
	if err := json.Unmarshal([]byte(raw), &aside); err != nil {
		return fmt.Errorf("transactions: read the categories of money back: %w", err)
	}
	next := *after
	back := func(now *string, category string) error {
		if *now != "" {
			return nil
		}
		income, err := isIncomeCategory(tx, category)
		if income {
			*now = category
		}
		return err
	}
	if !next.HasSplits() {
		if err := back(&next.CategoryID, aside.Category); err != nil {
			return err
		}
	}
	if len(next.Splits) == len(aside.Lines) {
		next.Splits = slices.Clone(next.Splits)
		for i := range next.Splits {
			if err := back(&next.Splits[i].CategoryID, aside.Lines[i]); err != nil {
				return err
			}
		}
	}
	return kernel.Put(tx, kernel.Transactions, next)
}
