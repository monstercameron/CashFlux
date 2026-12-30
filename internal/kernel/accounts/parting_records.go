// SPDX-License-Identifier: MIT

package accounts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/transferpair"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
)

// entriesOn returns the entries of an account. The other side of a transfer names the account too, and goes where the
// side on the account goes.
func entriesOn(tx *kernel.Tx, all []domain.Transaction, accountID string) []part {
	var out []part
	for _, t := range all {
		if t.AccountID != accountID && t.TransferAccountID != accountID && t.BillAccountID != accountID {
			continue
		}
		p := part{ref: kernel.RefOf(kernel.Transactions, t.ID), move: func(into string) error {
			for _, field := range []*string{&t.AccountID, &t.TransferAccountID, &t.BillAccountID} {
				if *field == accountID {
					*field = into
				}
			}
			return kernel.Put(tx, kernel.Transactions, t)
		}}
		if t.AccountID == accountID {
			p.currency = t.Amount.Currency
		} else if t.TransferAccountID == accountID {
			if side, ok := transferpair.Declared(t, all); ok {
				p.currency = side.Amount.Currency
			}
		}
		out = append(out, p)
	}
	return out
}

// naming returns the records of a collection that name the account anywhere. put saves one.
func naming[T any](tx *kernel.Tx, in kernel.Collection[T], all []T, accountID string, put func(*kernel.Tx, T) error) ([]part, error) {
	var out []part
	for _, value := range all {
		next, named, err := renamed(kernel.Pointers(in.Table()), value, accountID, accountID)
		if err != nil {
			return nil, err
		}
		if !named {
			continue
		}
		p := part{ref: kernel.RefOf(in, in.ID(value)), move: func(into string) error {
			if next, _, err = renamed(kernel.Pointers(in.Table()), value, accountID, into); err != nil {
				return err
			}
			return put(tx, next)
		}}
		switch v := any(value).(type) {
		case domain.DebtPaymentLink:
			p.currency = v.Currency
		case domain.Goal:
			p.currency = setAsideIn(v, accountID)
		}
		out = append(out, p)
	}
	return out, nil
}

// renamed returns a record with another account wherever it names this one, and whether it does.
func renamed[T any](fields []kernel.Pointer, value T, accountID, into string) (next T, named bool, err error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return value, false, fmt.Errorf("accounts: move a record to another account: %w", err)
	}
	if !bytes.Contains(raw, []byte(accountID)) {
		return value, false, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var record any
	if err := decoder.Decode(&record); err != nil {
		return value, false, fmt.Errorf("accounts: move a record to another account: %w", err)
	}
	kernel.Follow(fields, record, func(table, id string) string {
		if table == kernel.Accounts.Table() && id == accountID {
			named = true
			return into
		}
		return id
	})
	if raw, err = json.Marshal(record); err == nil {
		err = json.Unmarshal(raw, &next)
	}
	if err != nil {
		return value, false, fmt.Errorf("accounts: move a record to another account: %w", err)
	}
	return next, named, nil
}

// setAsideIn returns the currency of what a goal has set aside in the account.
func setAsideIn(g domain.Goal, accountID string) string {
	for _, a := range g.Allocations {
		if a.AccountID == accountID {
			return a.Amount.Currency
		}
	}
	return ""
}

// rulesOn returns the rules that ask for the account or link a bill to it.
func rulesOn(tx *kernel.Tx, all []rules.Rule, accountID string) []part {
	asks := func(c rules.RuleCondition) bool {
		return c.Field == rules.ConditionFieldAccount && strings.TrimSpace(c.Value) == accountID
	}
	var out []part
	for _, rule := range all {
		if rule.SetBillAccountID != accountID && !slices.ContainsFunc(rule.Conditions, asks) {
			continue
		}
		out = append(out, part{ref: kernel.RefOf(kernel.Rules, rule.ID), move: func(into string) error {
			if rule.SetBillAccountID == accountID {
				rule.SetBillAccountID = into
			}
			rule.Conditions = slices.Clone(rule.Conditions)
			for i := range rule.Conditions {
				if asks(rule.Conditions[i]) {
					rule.Conditions[i].Value = into
				}
			}
			return kernel.Put(tx, kernel.Rules, rule)
		}})
	}
	return out
}

// templatesOn returns the templates for transactions on the account, which are all in one value.
func templatesOn(tx *kernel.Tx, all []domain.TxnTemplate, accountID string) []part {
	var out []part
	for _, template := range all {
		if template.AccountID != accountID {
			continue
		}
		out = append(out, part{ref: kernel.RecordRef{Table: kernel.Values.Table(), ID: txntemplate.Key + "/" + template.ID}, move: func(into string) error {
			raw, _, err := kernel.Value(tx, kernel.Values, txntemplate.Key)
			if err != nil {
				return err
			}
			saved, err := txntemplate.Unmarshal(raw)
			if err != nil {
				return err
			}
			template.AccountID = into
			saved.Upsert(template)
			if raw, err = txntemplate.Marshal(saved); err != nil {
				return err
			}
			return kernel.SetRead(tx, kernel.Values, txntemplate.Key, raw)
		}})
	}
	return out
}

// roundUpOf returns the preference that rounds up what is spent from the account.
func roundUpOf(tx *kernel.Tx, all []accountedit.MonthlyRoundUp, accountID string) []part {
	if !slices.ContainsFunc(all, func(m accountedit.MonthlyRoundUp) bool { return m.AccountID == accountID && m.StepMinor != 0 }) {
		return nil
	}
	return []part{{ref: kernel.RecordRef{Table: kernel.SettingValues.Table(), ID: kernelread.PreferencesKey}, move: func(into string) error {
		raw, _, err := kernel.Value(tx, kernel.SettingValues, kernelread.PreferencesKey)
		if err != nil {
			return err
		}
		stored := map[string]json.RawMessage{} // what this version does not know stays as it is
		if err := json.Unmarshal([]byte(raw), &stored); err != nil {
			return fmt.Errorf("accounts: read the preferences: %w", err)
		}
		if stored["roundUpFromAccountId"], err = json.Marshal(into); err != nil {
			return err
		}
		next, err := json.Marshal(stored)
		if err != nil {
			return err
		}
		return kernel.SetRead(tx, kernel.SettingValues, kernelread.PreferencesKey, string(next))
	}}}
}
