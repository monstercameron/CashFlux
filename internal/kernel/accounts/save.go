// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/validate"
	"github.com/monstercameron/CashFlux/internal/workflow"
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
		if draft.Start != nil && draft.Start.Now {
			if account, err = begun(account, tx.Today(), draft.Start.Text); err != nil {
				return err
			}
		}
		undated := func(a *domain.Account) { a.BalanceAsOf, a.KnownSince, a.SaidBalances = tx.Now(), time.Time{}, nil }
		if err := kernel.Create(tx, kernel.Accounts, account, undated); err != nil || exists {
			return err
		}
		return recordOpening(tx, account, 0)
	})
}

func (s service) PreviewEdit(ctx context.Context, edit Edit) (EditPreview, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (EditPreview, error) {
		prior, err := kernel.Require(r, kernel.Accounts, edit.ID)
		if err != nil {
			return EditPreview{}, err
		}
		all, err := kernel.List(r, kernel.Transactions)
		if err != nil {
			return EditPreview{}, err
		}
		now, today := s.k.Now(), s.k.Today()
		past := repay.PastInterestOf(prior, all)
		if !past.AsksAboutRate() {
			return EditPreview{OwedChange: money.Zero(prior.Currency)}, nil
		}
		if past.HasBookedInterest && edit.RateKind == RateUnchosen && repay.RateDiffers(prior, edit.APR, today) {
			return EditPreview{NeedsRateChoice: true, OwedChange: money.Zero(prior.Currency)}, nil
		}
		updated, err := edit.prepare(r, prior, today, past.HasBookedInterest)
		if err != nil {
			return EditPreview{OwedChange: money.Zero(prior.Currency)}, err
		}
		updated = begunOtherwise(prior, updated, all)
		simPrior := prior
		if edit.Balance != nil {
			var rowsChanged bool
			updated, all, rowsChanged, err = simulateCorrection(r, updated, all, *edit.Balance, now, today)
			if err != nil {
				return EditPreview{OwedChange: money.Zero(prior.Currency)}, err
			}
			if rowsChanged && simPrior.BalanceAsOf.Equal(updated.BalanceAsOf) {
				simPrior.BalanceAsOf = time.Time{}
			}
		}
		home, err := kernelread.PayableFor(r, updated, now)
		if err != nil {
			return EditPreview{OwedChange: money.Zero(prior.Currency)}, err
		}
		months, delta, err := repay.PreviewTermsChangeIn(simPrior, updated, all, now, home)
		return EditPreview{Months: months, OwedChange: money.New(delta, prior.Currency)}, err
	})
}

func (s service) Edit(ctx context.Context, edit Edit) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.edit", func(tx *kernel.Tx) error {
		prior, err := kernel.RequireStamp(tx, kernel.Accounts, edit.ID, edit.Stamp)
		if err != nil {
			return err
		}
		all, err := kernel.List(tx, kernel.Transactions)
		if err != nil {
			return err
		}
		account, err := edit.prepare(tx, prior, dateutil.CalendarDayUTC(tx.Now()), repay.PastInterestOf(prior, all).HasBookedInterest)
		if err != nil {
			return err
		}
		if err := changeCurrency(tx, prior, &account); err != nil {
			return err
		}
		account = begunOtherwise(prior, account, all)
		uniqueName := false
		if prior.Name != account.Name && prior.Name != "" {
			if accts, err := kernel.List(tx, kernel.Accounts); err != nil {
				return err
			} else {
				count := 0
				for _, a := range accts {
					if a.Name == prior.Name {
						count++
					}
				}
				uniqueName = count == 1
			}
		}
		if err := kernel.Put(tx, kernel.Accounts, account); err != nil {
			return err
		}
		if uniqueName {
			if err := renameWorkflowAccountConditions(tx, prior.Name, account.Name); err != nil {
				return err
			}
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

func renameWorkflowAccountConditions(tx *kernel.Tx, oldName, newName string) error {
	all, err := kernel.List(tx, kernel.Workflows)
	if err != nil {
		return err
	}
	for _, w := range all {
		cond, changed := workflow.RenameCondition(w.Condition, "txn_account", oldName, newName)
		if !changed {
			continue
		}
		w.Condition = cond
		if err := kernel.Put(tx, kernel.Workflows, w); err != nil {
			return err
		}
	}
	return nil
}

// prepare applies edit onto prior, including dated rate-history rules and opening sign, and checks
// the result without writing anything.
func (e Edit) prepare(r kernel.Reader, prior domain.Account, today time.Time, hasBooked bool) (domain.Account, error) {
	account, problems, aprBad, err := e.Draft.build(r, prior)
	if err != nil {
		return domain.Account{}, err
	}
	if !aprBad {
		_, needChoice, needRate := repay.ApplyRate(prior, &account, e.APR, repay.RateKind(e.RateKind), e.RateFrom, today, hasBooked)
		if needChoice {
			problems.Add("rateKind", ProblemRateKind)
		}
		if e.RateKind == RateChanged {
			problems.CheckDay("rateFrom", e.RateFrom)
		}
		if needRate {
			problems.Add(string(accountedit.FieldAPR), ProblemMissing)
		}
	}
	if err := sound(account, problems); err != nil {
		return domain.Account{}, err
	}
	if account, err = signAfter(prior, account); err != nil {
		return domain.Account{}, err
	}
	return e.Start.on(account)
}

// signAfter gives an account the sign of its debt after an edit. A debt keeps its own. An account that
// becomes a debt is a new one, whatever its opening amount was. A debt that becomes something owned
// starts with what it said before: what was owed is still missing.
func signAfter(prior, account domain.Account) (domain.Account, error) {
	switch {
	case account.IsLiability() && !prior.IsLiability():
		return newDebt(account)
	case !account.IsLiability() && prior.IsLiability():
		account.OpeningBalance.Amount = reconcile.Stated(account.OpeningBalance.Amount, reconcile.ConventionFor(prior))
		account.LiabilitySign = ""
		return account, nil
	}
	return accountedit.KeepSign(prior, account), nil
}

// account writes the draft onto base and checks the result.
func (d Draft) account(r kernel.Reader, base domain.Account) (domain.Account, error) {
	account, problems, _, err := d.build(r, base)
	if err != nil {
		return domain.Account{}, err
	}
	return account, sound(account, problems)
}

// sound says what is wrong with an account: what its form was told already, and else what no account may be.
func sound(account domain.Account, problems kernel.Problems) error {
	if err := problems.Err(); err != nil {
		return err
	}
	for _, issue := range validate.ValidateAccount(account) {
		problems.Add(issue.Field, ProblemUnusable)
	}
	return problems.Err()
}

// build writes the draft onto base and collects field problems without checking the final account.
func (d Draft) build(r kernel.Reader, base domain.Account) (domain.Account, kernel.Problems, bool, error) {
	members, err := kernel.List(r, kernel.Members)
	if err != nil {
		return domain.Account{}, kernel.Problems{}, false, err
	}
	ids := make([]string, len(members))
	for i, m := range members {
		ids[i] = m.ID
	}
	var problems kernel.Problems
	aprBad := false
	if d.Start != nil {
		d.Details.Opening = money.Money{} // Start takes its place, also when damage left one that nothing can use
	}
	if !currencyCode(base.Currency) && currencyCode(strings.ToUpper(strings.TrimSpace(d.Currency))) {
		code := strings.ToUpper(strings.TrimSpace(d.Currency))
		if !currencyCode(base.OpeningBalance.Currency) {
			base.OpeningBalance.Currency = code
		}
		if !currencyCode(d.Opening.Currency) {
			d.Opening.Currency = code
		}
	}
	account, issues := d.Details.Account(base, ids)
	for _, issue := range issues {
		if issue.Field == accountedit.FieldAPR {
			aprBad = true
		}
		reject(&problems, issue)
	}
	opening := account.OpeningBalance
	if d.Start != nil {
		opening = d.Start.Amount
	}
	switch {
	case d.Start != nil && opening.Currency != "" && opening.Currency != account.Currency:
		problems.Add(string(accountedit.FieldOpening), ProblemUnusable)
	case opening.ExceedsMax():
		problems.Add(string(accountedit.FieldOpening), ProblemTooLarge)
	case d.Start != nil && d.Start.Owed && opening.IsNegative():
		problems.Add(string(accountedit.FieldOpening), ProblemNegative)
	}
	if account.CreditLimit.ExceedsMax() {
		problems.Add(string(accountedit.FieldCreditLimit), ProblemTooLarge)
	}
	if account.MinPayment.ExceedsMax() {
		problems.Add(string(accountedit.FieldMinPayment), ProblemTooLarge)
	}
	if !account.LockUntil.Equal(base.LockUntil) {
		problems.CheckDay(string(accountedit.FieldLockUntil), account.LockUntil)
	}
	if err := d.checkHandle(r, base, &problems); err != nil {
		return domain.Account{}, kernel.Problems{}, false, err
	}
	if err := d.checkCustom(r, base.Custom, &problems); err != nil {
		return domain.Account{}, kernel.Problems{}, false, err
	}
	if err := checkBank(r, base, account, &problems); err != nil {
		return domain.Account{}, kernel.Problems{}, false, err
	}
	account.Custom = d.Custom
	return account, problems, aprBad, nil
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
			return domain.Account{}, refuse(string(accountedit.FieldOpening), ProblemTooLarge)
		}
	}
	account.OpeningBalance = money.New(reconcile.Stored(stated, reconcile.ConventionFor(account)), account.Currency)
	return account, nil
}

// startOf is the starting balance of an account.
func startOf(account domain.Account) Start {
	stated := money.New(reconcile.Stated(account.OpeningBalance.Amount, reconcile.ConventionFor(account)), account.Currency)
	if stated.IsNegative() || stated.IsZero() && account.IsLiability() {
		negated, err := stated.NegChecked()
		if err != nil { // damage: the form opens, so that somebody can put a right one in its place
			negated = money.New(math.MaxInt64, account.Currency)
		}
		return Start{Amount: negated, Owed: true}
	}
	return Start{Amount: stated}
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
		if issue.Field == accountedit.FieldDueDay || issue.Field == accountedit.FieldStatementDay {
			problems.Add(field, ProblemDayOfMonth)
			return
		}
		if lo, hi, known := accountedit.RangeOf(issue.Field); known {
			problems.Add(field, ProblemRange, lo, hi)
			return
		}
		problems.Add(field, ProblemNegative)
	default:
		problems.Add(field, ProblemUnusable)
	}
}

// checkHandle refuses a name that formulas could not tell from another account's. base is the account as
// it is stored, and empty for a new one.
func (d Draft) checkHandle(r kernel.Reader, base domain.Account, problems *kernel.Problems) error {
	next := domain.Account{ID: d.ID, Name: strings.TrimSpace(d.Name), VarName: strings.TrimSpace(d.VarName)}
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return err
	}
	if other, taken := kernel.Twin(kernel.Accounts, base, next, accounts, sameHandle); taken {
		if next.VarName == "" { // only a name was typed, so nothing is said about formulas
			problems.Add(string(accountedit.FieldName), ProblemNameTaken, other.Name)
		} else {
			problems.Add(string(accountedit.FieldVarName), ProblemHandleTaken, other.Name)
		}
	}
	return nil
}

// sameHandle reports whether formulas cannot tell two accounts apart.
func sameHandle(a, b domain.Account) bool {
	name := engineenv.AccountVarSlug(cmp.Or(strings.TrimSpace(a.VarName), a.Name))
	return name != "" && name == engineenv.AccountVarSlug(cmp.Or(strings.TrimSpace(b.VarName), b.Name))
}

// checkCustom checks the values of the household's own fields.
func (d Draft) checkCustom(r kernel.Reader, prior map[string]any, problems *kernel.Problems) error {
	fields, err := ownFields(r)
	for _, field := range fields {
		if len(customfields.ValidateChanged([]customfields.Def{field}, d.Custom, prior)) > 0 {
			problems.Add("custom."+field.Key, ProblemCustom, field.Label)
		}
	}
	return err
}

// checkBank refuses an institution that is not in the directory, and a name of one that shows nothing. What an
// account names already does not stop any other change of it.
func checkBank(r kernel.Reader, base, account domain.Account, problems *kernel.Problems) error {
	if name := account.Institution; name != "" && name != base.Institution && !kernel.Seen(name) {
		problems.Add("institution", kernel.ProblemUnseen)
	}
	if account.InstitutionID == "" || account.InstitutionID == base.InstitutionID {
		return nil
	}
	_, known, err := kernel.Get(r, kernel.Institutions, account.InstitutionID)
	if !known {
		problems.Add("institution", ProblemBankGone)
	}
	return err
}

// changeCurrency refuses a new currency or a new meaning for amounts that are already recorded, and
// otherwise carries the balance history over to the new currency.
func changeCurrency(tx *kernel.Tx, prior domain.Account, next *domain.Account) error {
	switched, turned, taxTurned := turns(prior, *next)
	if !switched && !turned && !taxTurned {
		return nil
	}
	recorded, err := holders(tx, tx.Today())
	if err != nil {
		return err
	}
	if found := fixed(prior, *next, recorded); len(found) > 0 {
		return &kernel.InvalidError{Problems: found}
	}
	if !switched {
		return nil
	}
	next.SaidBalances = nil // they were in the other currency
	if err := nextForm(tx, next); err != nil {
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
