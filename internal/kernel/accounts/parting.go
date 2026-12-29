// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
)

// An account has one currency, and its balance can only count what is in it. On one device the form sees to that. This
// file is for an account that holds something in two currencies all the same, because two devices used it before they
// met: what is in the other currency gets an account of its own. No amount is converted and none is dropped.

func (s service) SeparateCurrencies(ctx context.Context, accountID string) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.separate-currencies", func(tx *kernel.Tx) error {
		account, err := kernel.Require(tx, kernel.Accounts, accountID)
		if err != nil {
			return err
		}
		all, err := kernel.List(tx, kernel.Transactions)
		if err != nil {
			return err
		}
		var others []string
		for _, t := range all {
			if !strays(&t, account) {
				continue
			}
			if tidy := wellSpelled(t); tidy.Amount != t.Amount {
				if err := kernel.Put(tx, kernel.Transactions, tidy); err != nil {
					return err
				}
				t = tidy
			}
			if strays(&t, account) && !slices.Contains(others, t.Amount.Currency) {
				others = append(others, t.Amount.Currency)
			}
		}
		slices.Sort(others)
		for _, currency := range others {
			// Nobody knows any more what the account began with in that currency, so it begins with nothing.
			was := domain.Account{
				ID: account.ID, Type: account.Type, Class: account.Class, LiabilitySign: account.LiabilitySign,
				Currency: currency, OpeningBalance: money.Zero(currency),
			}
			if err := Part(tx, was, nil, nil); err != nil {
				return err
			}
		}
		return nil
	})
}

// strays reports whether an entry is booked on the account in a currency that its balance leaves out.
func strays(t *domain.Transaction, account domain.Account) bool {
	return t.AccountID == account.ID && t.Amount.Currency != account.Currency && t.Amount.Currency != ""
}

// wellSpelled returns an entry with its currency written as the app writes it. A file that somebody changed by hand can
// have "usd", which is no other currency than USD.
func wellSpelled(t domain.Transaction) domain.Transaction {
	t.Amount = money.New(t.Amount.Amount, t.Amount.Currency)
	t.Splits = slices.Clone(t.Splits)
	for i, line := range t.Splits {
		t.Splits[i].Amount = money.New(line.Amount.Amount, line.Amount.Currency)
	}
	return t
}

// Part moves what is recorded on an account in the currency of was into an account of its own, which begins as was did.
// was is the account as it was in that currency, with the id that it still has, and history are the points of its balance
// history. uses are records that belong to was although they do not say their currency, see UsesOf. It does nothing
// without anything to move. The account that takes it has the same id on every device, and one that is there already is
// used again.
func Part(tx *kernel.Tx, was domain.Account, history []domain.BalanceSnapshot, uses map[kernel.RecordRef]bool) error {
	parts, err := partsOf(tx, was.ID)
	if err != nil {
		return err
	}
	parts = slices.DeleteFunc(parts, func(p part) bool { return p.currency != was.Currency && (p.currency != "" || !uses[p.ref]) })
	if len(parts) == 0 {
		return nil
	}
	into, err := accountFor(tx, was, history)
	if err != nil {
		return err
	}
	for _, p := range parts {
		if err := p.move(into); err != nil {
			return err
		}
	}
	return nil
}

// UsesOf returns what is recorded on an account and would mean something else in another currency. It is the list of
// accountedit.Holders.
func UsesOf(tx *kernel.Tx, accountID string) (map[kernel.RecordRef]bool, error) {
	parts, err := partsOf(tx, accountID)
	out := make(map[kernel.RecordRef]bool, len(parts))
	for _, p := range parts {
		out[p.ref] = true
	}
	return out, err
}

const partedMark = "-in-"

// PartedFrom returns the account from which Part made another one, and whether it did.
func PartedFrom(accountID string) (string, bool) {
	at := strings.LastIndex(accountID, partedMark)
	if at <= 0 {
		return "", false
	}
	return accountID[:at], true
}

// accountFor returns the id of the account that takes what was holds, and makes it when it is not there.
func accountFor(tx *kernel.Tx, was domain.Account, history []domain.BalanceSnapshot) (string, error) {
	now, err := kernel.Require(tx, kernel.Accounts, was.ID)
	if err != nil {
		return "", err
	}
	all, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return "", err
	}
	mark := partedMark + strings.ToLower(was.Currency)
	id := now.ID + mark
	for n := 2; ; n++ {
		there, ok := domain.AccountByID(all, id)
		if !ok {
			break
		}
		if there.Currency == was.Currency {
			return id, nil
		}
		id = fmt.Sprintf("%s%s-%d", now.ID, mark, n) // somebody has turned that one too
	}
	account := described(was, now)
	account.ID, account.VarName, account.DocRefs = id, "", nil
	name := roomFor(now.Name, len(was.Currency)+roomForNumber)
	account.Name = fmt.Sprintf("%s (%s)", name, was.Currency)
	for n := 2; slices.ContainsFunc(all, func(a domain.Account) bool { return sameHandle(a, account) }); n++ {
		account.Name = fmt.Sprintf("%s (%s %d)", name, was.Currency, n)
	}
	if err := kernel.Put(tx, kernel.Accounts, account); err != nil {
		return "", err
	}
	for _, point := range history {
		if point.AccountID != was.ID {
			continue
		}
		point.ID, point.AccountID = point.ID+mark, id
		if err := kernel.Put(tx, kernel.BalanceSnapshots, point); err != nil {
			return "", err
		}
	}
	return id, nil
}

// roomForNumber is what stands around the currency in a name: a space, two brackets, and a space with a number.
const roomForNumber = 10

// roomFor cuts a name so that more letters fit behind it. A name that fills all its room would else stop a sync.
func roomFor(name string, more int) string {
	letters := []rune(name)
	return string(letters[:min(len(letters), max(domain.LongestText-more, 0))])
}

// part is one record that belongs to an account.
type part struct {
	ref kernel.RecordRef
	// currency is the one that the record has on the account, or "" when it does not say.
	currency string
	// move puts another account in the place of this one.
	move func(into string) error
}

// partsOf returns every record that keeps an account in its currency.
func partsOf(tx *kernel.Tx, accountID string) ([]part, error) {
	h, err := holders(tx, tx.Today())
	if err != nil {
		return nil, err
	}
	var out []part
	for _, find := range []func() ([]part, error){
		func() ([]part, error) { return entriesOn(tx, h.Transactions, accountID), nil },
		func() ([]part, error) {
			return naming(tx, kernel.Holdings, h.Holdings, accountID, putIn(kernel.Holdings))
		},
		func() ([]part, error) {
			return naming(tx, kernel.RealizedSales, h.Sales, accountID, putIn(kernel.RealizedSales))
		},
		func() ([]part, error) {
			return naming(tx, kernel.Recurring, h.Recurring, accountID, putIn(kernel.Recurring))
		},
		func() ([]part, error) {
			return naming(tx, kernel.Earmarks, h.Earmarks, accountID, putIn(kernel.Earmarks))
		},
		func() ([]part, error) {
			return naming(tx, kernel.SweepRules, h.Sweeps, accountID, putIn(kernel.SweepRules))
		},
		func() ([]part, error) {
			return naming(tx, kernel.Workflows, h.Workflows, accountID, putIn(kernel.Workflows))
		},
		func() ([]part, error) {
			return naming(tx, kernel.DebtPayments, h.DebtPayments, accountID, putIn(kernel.DebtPayments))
		},
		func() ([]part, error) { return naming(tx, kernel.Goals, h.Goals, accountID, goalbook.Put) },
	} {
		found, err := find()
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	return slices.Concat(out, rulesOn(tx, h.Rules, accountID), templatesOn(tx, h.Templates, accountID), roundUpOf(tx, h.RoundUps, accountID)), nil
}

func putIn[T any](in kernel.Collection[T]) func(*kernel.Tx, T) error {
	return func(tx *kernel.Tx, value T) error { return kernel.Put(tx, in, value) }
}
