// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/validate"
)

func (s service) Add(ctx context.Context, draft Draft) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.add", func(tx *kernel.Tx) error {
		account, err := draft.account(tx, domain.Account{ID: draft.ID})
		if err != nil {
			return err
		}
		account, err = draft.Start.on(account)
		if err != nil {
			return err
		}
		if account.LiabilitySign == "" {
			if account, err = newDebt(account); err != nil {
				return err
			}
		}
		_, exists, err := kernel.Get(tx, kernel.Accounts, draft.ID)
		if err != nil {
			return err
		}
		account.BalanceAsOf = tx.Now()
		undated := func(a *domain.Account) { a.BalanceAsOf = tx.Now() }
		if err := kernel.Create(tx, kernel.Accounts, account, undated); err != nil || exists {
			return err
		}
		return recordOpening(tx, account, 0)
	})
}

func (s service) Edit(ctx context.Context, edit Edit) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.edit", func(tx *kernel.Tx) error {
		prior, err := kernel.RequireStamp(tx, kernel.Accounts, edit.ID, edit.Stamp)
		if err != nil {
			return err
		}
		account, err := edit.account(tx, prior)
		if err != nil {
			return err
		}
		account = accountedit.KeepSign(prior, account)
		if edit.Start != nil {
			if account, err = edit.Start.on(account.WithLiabilitySign()); err != nil {
				return err
			}
		}
		if err := changeCurrency(tx, prior, account); err != nil {
			return err
		}
		if err := kernel.Put(tx, kernel.Accounts, account); err != nil {
			return err
		}
		if err := recordOpening(tx, account, prior.OpeningBalance.Amount); err != nil {
			return err
		}
		if edit.Balance == nil {
			return nil
		}
		return correct(tx, account, *edit.Balance)
	})
}

// account writes the draft onto base and checks the result.
func (d Draft) account(tx *kernel.Tx, base domain.Account) (domain.Account, error) {
	members, err := kernel.List(tx, kernel.Members)
	if err != nil {
		return domain.Account{}, err
	}
	ids := make([]string, len(members))
	for i, m := range members {
		ids[i] = m.ID
	}
	var problems kernel.Problems
	account, issues := d.Details.Account(base, ids)
	for _, issue := range issues {
		reject(&problems, issue)
	}
	if d.Start != nil && d.Start.Amount.Currency != "" && d.Start.Amount.Currency != account.Currency {
		problems.Add(string(accountedit.FieldOpening), ProblemUnusable)
	} else if d.Start != nil && d.Start.Amount.ExceedsMax() {
		problems.Add(string(accountedit.FieldOpening), ProblemUnusable)
	} else if d.Start == nil && account.OpeningBalance.ExceedsMax() {
		problems.Add(string(accountedit.FieldOpening), ProblemUnusable)
	}
	if account.CreditLimit.ExceedsMax() {
		problems.Add(string(accountedit.FieldCreditLimit), ProblemUnusable)
	}
	if account.MinPayment.ExceedsMax() {
		problems.Add(string(accountedit.FieldMinPayment), ProblemUnusable)
	}
	if err := d.checkHandle(tx, base, &problems); err != nil {
		return domain.Account{}, err
	}
	if err := d.checkCustom(tx, &problems); err != nil {
		return domain.Account{}, err
	}
	account.Custom = d.Custom
	if err := problems.Err(); err != nil {
		return domain.Account{}, err
	}
	for _, issue := range validate.ValidateAccount(account) {
		problems.Add(issue.Field, ProblemUnusable)
	}
	return account, problems.Err()
}

// newDebt gives a debt its sign: what is owed is negative and a charge is negative, as on every other
// account, so that a purchase raises the debt and is spending (#530). An opening amount of either sign
// is one that is owed; Start can say otherwise.
func newDebt(account domain.Account) (domain.Account, error) {
	if account.IsLiability() {
		account.LiabilitySign = domain.LiabilityNegativeOwed
		if account.OpeningBalance.IsPositive() {
			negated, err := account.OpeningBalance.NegChecked()
			if err != nil {
				return domain.Account{}, err
			}
			account.OpeningBalance = negated
		}
	}
	return account, nil
}

// on writes a starting balance onto an account.
func (s *Start) on(account domain.Account) (domain.Account, error) {
	if s == nil {
		return account, nil
	}
	if account.IsLiability() && account.LiabilitySign == "" {
		account.LiabilitySign = domain.LiabilityNegativeOwed
	}
	stated := s.Amount.Amount
	if s.Owed {
		var err error
		if stated, err = money.Neg(stated); err != nil {
			var problems kernel.Problems
			problems.Add(string(accountedit.FieldOpening), ProblemUnusable)
			return domain.Account{}, problems.Err()
		}
	}
	account.OpeningBalance = money.New(reconcile.Stored(stated, reconcile.ConventionFor(account)), account.Currency)
	return account, nil
}

// startOf is the starting balance of an account.
func startOf(account domain.Account) (Start, error) {
	stated := money.New(reconcile.Stated(account.OpeningBalance.Amount, reconcile.ConventionFor(account)), account.Currency)
	if stated.IsNegative() || stated.IsZero() && account.IsLiability() {
		negated, err := stated.NegChecked()
		if err != nil {
			return Start{}, err
		}
		return Start{Amount: negated, Owed: true}, nil
	}
	return Start{Amount: stated}, nil
}

// reject turns what is wrong with a field into a problem the form can word.
func reject(problems *kernel.Problems, issue accountedit.Issue) {
	field := string(issue.Field)
	switch issue.Reason {
	case accountedit.Required:
		problems.Add(field, ProblemMissing)
	case accountedit.Total:
		problems.Add(field, ProblemShares, issue.Sum)
	case accountedit.Range:
		if lo, hi, known := accountedit.RangeOf(issue.Field); known {
			problems.Add(field, ProblemRange, lo, hi)
			return
		}
		problems.Add(field, ProblemNegative)
	default:
		problems.Add(field, ProblemUnusable)
	}
}

// checkHandle refuses a name that formulas could not tell from another account's. A name the
// account already had is left alone.
func (d Draft) checkHandle(tx *kernel.Tx, base domain.Account, problems *kernel.Problems) error {
	name, handle := strings.TrimSpace(d.Name), strings.TrimSpace(d.VarName)
	if name == strings.TrimSpace(base.Name) && handle == strings.TrimSpace(base.VarName) {
		return nil
	}
	if handle == "" {
		handle = name
	}
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	slug := engineenv.AccountVarSlug(handle)
	for _, other := range accounts {
		theirs := other.VarName
		if theirs == "" {
			theirs = other.Name
		}
		if slug != "" && other.ID != d.ID && engineenv.AccountVarSlug(theirs) == slug {
			problems.Add(string(accountedit.FieldVarName), ProblemHandleTaken, other.Name)
			return nil
		}
	}
	return nil
}

// checkCustom checks the values of the household's own fields.
func (d Draft) checkCustom(tx *kernel.Tx, problems *kernel.Problems) error {
	fields, err := ownFields(tx)
	for _, field := range fields {
		if len(customfields.Validate([]customfields.Def{field}, d.Custom)) > 0 {
			problems.Add("custom."+field.Key, ProblemCustom, field.Label)
		}
	}
	return err
}

// changeCurrency refuses a new currency or a new meaning for amounts that are already recorded, and
// otherwise carries the balance history over to the new currency.
func changeCurrency(tx *kernel.Tx, prior, next domain.Account) error {
	turned, switched := accountedit.SignChanged(prior, next), prior.Currency != next.Currency
	if !turned && !switched {
		return nil
	}
	recorded, err := holders(tx)
	if err != nil {
		return err
	}
	var problems kernel.Problems
	if switched && recorded.Hold(next.ID) {
		problems.Add(string(accountedit.FieldCurrency), ProblemCurrencyFixed)
	}
	if turned && recorded.Booked(next.ID) {
		problems.Add(string(accountedit.FieldType), ProblemKindFixed)
	}
	if err := problems.Err(); err != nil || !switched {
		return err
	}
	history, err := kernel.List(tx, kernel.BalanceSnapshots)
	if err != nil {
		return err
	}
	for _, point := range history {
		if point.AccountID != next.ID {
			continue
		}
		point.Currency = next.Currency
		if err := kernel.Put(tx, kernel.BalanceSnapshots, point); err != nil {
			return err
		}
	}
	return nil
}

// recordOpening adds a point to the balance history when the opening balance is a new one.
func recordOpening(tx *kernel.Tx, account domain.Account, before int64) error {
	if account.OpeningBalance.Amount == before {
		return nil
	}
	day := account.BalanceAsOf
	if day.IsZero() {
		day = tx.Now()
	}
	return kernel.Put(tx, kernel.BalanceSnapshots, domain.BalanceSnapshot{
		ID: fmt.Sprintf("%s@%d", account.ID, tx.Now().UnixNano()), AccountID: account.ID,
		BalanceMinor: account.OpeningBalance.Amount, Currency: account.Currency, AsOf: day,
	})
}
