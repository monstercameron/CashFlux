// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
)

func readTemplates(r kernel.Reader) (txntemplate.Store, error) {
	raw, _, err := kernel.Value(r, kernel.Values, txntemplate.Key)
	if err != nil {
		return txntemplate.Store{}, err
	}
	var out txntemplate.Store
	if raw == "" {
		return out, nil
	}
	// txntemplate.Unmarshal takes a list that cannot be read for an empty one. Saving would replace it.
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return out, fmt.Errorf("transactions: read the templates: %w", err)
	}
	return out, nil
}

func writeTemplates(tx *kernel.Tx, templates txntemplate.Store) error {
	raw, err := txntemplate.Marshal(templates)
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, txntemplate.Key, raw)
}

func (s service) Templates(ctx context.Context) ([]Template, error) {
	return query(ctx, s, func(b *books) ([]Template, error) {
		saved, err := readTemplates(b.r)
		if err != nil {
			return nil, err
		}
		var out []Template
		for _, t := range byName(saved.Items, func(t domain.TxnTemplate) (string, string) { return t.Name, t.ID }) {
			out = append(out, Template{ID: t.ID, Name: t.Name, Amount: b.templateAmount(t), ComesIn: !t.IsExpense(), Category: b.category[t.CategoryID].Name})
		}
		return out, nil
	})
}

func (b *books) templateAmount(t domain.TxnTemplate) *money.Money {
	size := t.AmountMinor
	if size < 0 {
		size = -size
	}
	return sized(size, cmp.Or(t.Currency, b.account[t.AccountID].Currency, b.rates.Base))
}

// fromTemplate fills a draft in with a template. One that is gone fills nothing in.
func (b *books) fromTemplate(draft *Draft, id string) error {
	saved, err := readTemplates(b.r)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(saved.Items, func(t domain.TxnTemplate) bool { return t.ID == id })
	if id == "" || at < 0 {
		return nil
	}
	t := saved.Items[at]
	draft.Payee = cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Note), t.Name)
	if note := strings.TrimSpace(t.Note); note != draft.Payee {
		draft.Note = note
	}
	draft.CategoryID, draft.ComesIn, draft.Tags = b.categoryInUse(t.CategoryID), !t.IsExpense(), slices.Clone(t.Tags)
	draft.Amount = b.templateAmount(t)
	if a, ok := b.account[t.AccountID]; ok && !a.Archived {
		draft.AccountID = a.ID
	}
	return nil
}

func (s service) SaveTemplate(ctx context.Context, templateID, transactionID string) (kernel.Receipt, error) {
	return s.change(ctx, "saveTemplate", func(tx *kernel.Tx, b *books) error {
		t, err := b.one(transactionID)
		if err != nil {
			return err
		}
		if t.IsTransfer() || t.IsBalanceCheckpoint() {
			return problem("transaction", ProblemTemplateTransfer)
		}
		size, err := t.Amount.AbsChecked()
		if err != nil {
			return err
		}
		direction := domain.DirectionExpense
		if t.Amount.IsPositive() {
			direction = domain.DirectionIncome
		}
		name := cmp.Or(b.payee(t), b.category[t.CategoryID].Name)
		saved, err := readTemplates(tx)
		if err != nil {
			return err
		}
		saved.Upsert(domain.TxnTemplate{ID: templateID, Name: name, Payee: name, CategoryID: t.CategoryID, AccountID: t.AccountID,
			AmountMinor: size.Amount, Currency: size.Currency, Direction: direction, Note: t.Note, Tags: t.Tags})
		return writeTemplates(tx, saved)
	})
}

func (s service) RemoveTemplate(ctx context.Context, templateID string) (kernel.Receipt, error) {
	return s.change(ctx, "removeTemplate", func(tx *kernel.Tx, _ *books) error {
		saved, err := readTemplates(tx)
		if err != nil {
			return err
		}
		before := len(saved.Items)
		if saved.Delete(templateID); len(saved.Items) == before {
			return kernel.ErrNotFound
		}
		return writeTemplates(tx, saved)
	})
}
