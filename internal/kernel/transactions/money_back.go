// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/moneyback"
)

// The hooks for money back look at payments, and at categories because one can become a category for income.
var moneyBackTables = []string{kernel.Transactions.Table(), kernel.Categories.Table()}

// followMoneyBack keeps income categories off money back, whatever command put one there, see package
// moneyback. When the mark goes, what was taken off comes back.
func followMoneyBack(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	f := moneyBackFollower{tx: tx}
	seen := make(map[string]bool, len(deltas))
	for _, d := range deltas {
		seen[d.ID] = true
		was := d.Before != nil && d.Before.IsMoneyBack()
		switch {
		case d.After != nil && d.After.IsMoneyBack():
			before := d.Before
			if was {
				before = nil
			}
			err = f.mend(*d.After, before)
		case was:
			err = f.restore(d.ID, d.After)
		}
		if err != nil {
			return err
		}
	}
	turned, err := kindsChanged(tx)
	if err != nil {
		return err
	}
	if turned {
		all, err := kernel.List(tx, kernel.Transactions)
		if err != nil {
			return err
		}
		for _, t := range all {
			if !t.IsMoneyBack() || seen[t.ID] {
				continue
			}
			if err := f.mend(t, nil); err != nil {
				return err
			}
		}
	}
	switch {
	case f.taken == 1:
		tx.Notify(NoticeMoneyBack)
	case f.taken > 1:
		tx.Notify(NoticeMoneyBacks, f.taken)
	}
	return nil
}

// kindsChanged reports whether a category there was before is for something else now.
func kindsChanged(tx *kernel.Tx) (bool, error) {
	deltas, err := kernel.Deltas(tx, kernel.Categories)
	for _, d := range deltas {
		if d.Before != nil && d.After != nil && (d.Before.Kind == domain.KindIncome) != (d.After.Kind == domain.KindIncome) {
			return true, nil
		}
	}
	return false, err
}

type moneyBackFollower struct {
	tx *kernel.Tx
	// kinds is read with the first payment that needs it.
	kinds moneyback.Kinds
	// taken is how many payments lost a category.
	taken int
}

func (f *moneyBackFollower) ready() error {
	if f.kinds != nil {
		return nil
	}
	var err error
	f.kinds, err = moneyBackKinds(f.tx)
	return err
}

func moneyBackKinds(r kernel.Reader) (moneyback.Kinds, error) {
	all, err := kernel.List(r, kernel.Categories)
	return moneyback.KindsOf(all), err
}

// mend takes income categories off a payment that is money back. before is what a payment was that has just
// been marked: the command may have taken its category off already.
func (f *moneyBackFollower) mend(t domain.Transaction, before *domain.Transaction) error {
	if err := f.ready(); err != nil {
		return err
	}
	raw, _, err := kernel.Value(f.tx, kernel.Values, moneyback.Key(t.ID))
	if err != nil {
		return err
	}
	was, err := moneyback.Read(raw)
	if err != nil {
		return err
	}
	if before != nil && t.CategoryID == "" && !t.HasSplits() {
		if income, _ := f.kinds(before.CategoryID); income {
			was.Category = before.CategoryID
		}
	}
	next, aside := moneyback.Mend(t, was, f.kinds)
	if moneyback.Wrong(t, f.kinds) {
		f.taken++
	}
	if err := f.keep(t.ID, raw, aside); err != nil || moneyback.Same(t, next) {
		return err
	}
	return kernel.Put(f.tx, kernel.Transactions, next)
}

func (f *moneyBackFollower) keep(id, raw string, aside moneyback.Aside) error {
	switch text := aside.String(); {
	case text == raw:
		return nil
	case text == "":
		return kernel.ClearValue(f.tx, kernel.Values, moneyback.Key(id))
	default:
		return kernel.SetValue(f.tx, kernel.Values, moneyback.Key(id), text)
	}
}

// restore puts the categories back once the mark is gone. After is nil when the payment is gone.
func (f *moneyBackFollower) restore(id string, after *domain.Transaction) error {
	raw, ok, err := kernel.Value(f.tx, kernel.Values, moneyback.Key(id))
	if err != nil || !ok {
		return err
	}
	if err := f.keep(id, raw, moneyback.Aside{}); err != nil || after == nil {
		return err
	}
	was, err := moneyback.Read(raw)
	if err != nil {
		return err
	}
	if err := f.ready(); err != nil {
		return err
	}
	next := moneyback.Restore(*after, was, f.kinds)
	if moneyback.Same(*after, next) {
		return nil
	}
	return kernel.Put(f.tx, kernel.Transactions, next)
}

// RuleMoneyBack says that money back, whose payment and day it has, would be in a category for income.
const RuleMoneyBack = "transactions.rule.moneyBack"

// noIncomeOnMoneyBack finds what no reaction can mend: an Undo after which money back would be under a category
// that is for income by now.
func noIncomeOnMoneyBack(r kernel.Reader, touched kernel.Touched) ([]kernel.Breach, error) {
	categories, err := kernel.ByID(r, kernel.Categories)
	if err != nil {
		return nil, err
	}
	kinds := func(id string) (income, exists bool) {
		category, exists := categories[id]
		return category.Kind == domain.KindIncome, exists
	}
	turned, payments := touched.IDs(kernel.Categories.Table()), touched.IDs(kernel.Transactions.Table())
	var out []kernel.Breach
	look := func(t domain.Transaction) {
		for _, id := range moneyback.Unfit(t, kinds) {
			if slices.Contains(payments, t.ID) || slices.Contains(turned, id) {
				out = append(out, kernel.Breach{
					Problem: kernel.Problem{Field: "category", Code: RuleMoneyBack, Args: append(called(t), categories[id].Name)},
					Records: []kernel.RecordRef{kernel.RefOf(kernel.Transactions, t.ID), kernel.RefOf(kernel.Categories, id)},
				})
			}
		}
	}
	if len(turned) > 0 {
		err := kernel.Each(r, kernel.Transactions, func(t domain.Transaction) error { look(t); return nil })
		return out, err
	}
	for _, id := range payments {
		if t, there, err := kernel.Get(r, kernel.Transactions, id); err != nil {
			return nil, err
		} else if there {
			look(t)
		}
	}
	return out, nil
}

// called is how a message names a payment: by who it was to or from, and its day.
func called(t domain.Transaction) []any {
	return []any{cmp.Or(t.Payee, t.Desc), dateutil.CalendarDayUTC(t.Date)}
}
