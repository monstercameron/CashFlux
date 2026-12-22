// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Draft is a new account as filled in on a form.
type Draft struct {
	// ID comes from kernel.NewID when the form opens.
	ID string
	accountedit.Details
	// Custom holds the values of the household's own fields.
	Custom map[string]any
	// Start is the balance before the first transaction as a person types it. Without it
	// Details.Opening counts, which is as the account stores it.
	Start *Start
}

// Start is a balance typed without a sign.
type Start struct {
	Amount money.Money
	// Owed says that the amount is owed.
	Owed bool
}

// Edit is a changed account. Stamp is the one the form was opened with.
type Edit struct {
	Draft
	Stamp kernel.Stamp
	// Balance corrects the balance in the same step. Nil leaves it as it is.
	Balance *BalanceUpdate
}

// Form is what the form for an account shows.
type Form struct {
	Edit
	// Opened is the starting balance on record, to send back as Draft.Start.
	Opened Start
	// CurrencyFixed is set once something is recorded in the currency of the account.
	CurrencyFixed bool
	// KindFixed is set once transactions are booked, which would read the other way round if the
	// account turned from something owned into a debt.
	KindFixed bool
	// Currencies are the ones to choose from: the household's own first, then the rest by code.
	Currencies   []string
	Owners       []Owner
	Institutions []InstitutionDraft
	// Fields are the household's own fields for accounts.
	Fields  []customfields.Def
	CanEdit bool
}

// Owner is somebody an account can belong to. The household as a whole has domain.GroupOwnerID and
// no name.
type Owner struct {
	ID   string
	Name string
}

func (s service) Form(ctx context.Context, accountID string) (Form, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Form, error) {
		return form(r, accountID, s.k.Allows(kernel.EditRecords))
	})
}

func form(r kernel.Reader, accountID string, canEdit bool) (Form, error) {
	out := Form{CanEdit: canEdit, Owners: []Owner{{ID: domain.GroupOwnerID}}}
	settings, err := kernel.Settings(r)
	if err != nil {
		return Form{}, err
	}
	base := accountedit.BaseCurrencyOrDefault(settings.BaseCurrency)
	if accountID == "" {
		out.Type, out.OwnerID, out.Currency = domain.TypeChecking, domain.GroupOwnerID, base
	} else {
		account, err := kernel.Require(r, kernel.Accounts, accountID)
		if err != nil {
			return Form{}, err
		}
		if out.Stamp, err = kernel.StampOf(r, kernel.Accounts, accountID); err != nil {
			return Form{}, err
		}
		out.ID, out.Details, out.Custom = account.ID, accountedit.DetailsOf(account), account.Custom
		out.Opened = startOf(account)
		if out.Currency == "" {
			out.Currency = base
		}
		recorded, err := holders(r)
		if err != nil {
			return Form{}, err
		}
		out.CurrencyFixed, out.KindFixed = recorded.Hold(accountID), recorded.Booked(accountID)
	}
	out.Currencies = currencyChoices(base, settings.FXRates, out.Currency)

	members, err := kernel.List(r, kernel.Members)
	if err != nil {
		return Form{}, err
	}
	for _, m := range members {
		out.Owners = append(out.Owners, Owner{ID: m.ID, Name: m.Name})
	}
	directory, err := buildInstitutions(r)
	if err != nil {
		return Form{}, err
	}
	for _, row := range directory.Rows {
		out.Institutions = append(out.Institutions, row.InstitutionDraft)
	}
	out.Fields, err = ownFields(r)
	return out, err
}

// currencyChoices puts the household's currency first, then the common ones, those the household
// keeps a rate for and the account's own.
func currencyChoices(base string, rates map[string]float64, current string) []string { // float: rates as the settings store them; only the codes are read
	others := []string{current}
	for code := range rates {
		others = append(others, strings.ToUpper(strings.TrimSpace(code)))
	}
	others = append(others, currency.Codes()...)
	slices.Sort(others)
	others = slices.DeleteFunc(slices.Compact(others), func(code string) bool { return code == "" || code == base })
	return append([]string{base}, others...)
}

// ownFields returns the household's own fields for accounts.
func ownFields(r kernel.Reader) ([]customfields.Def, error) {
	defs, err := kernel.List(r, kernel.CustomFields)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(defs), func(d customfields.Def) bool { return d.EntityType != "account" }), nil
}

// holders reads the records that keep an account in its currency.
func holders(r kernel.Reader) (accountedit.Holders, error) {
	var h accountedit.Holders
	err := errors.Join(
		load(r, kernel.Transactions, &h.Transactions),
		load(r, kernel.Holdings, &h.Holdings),
		load(r, kernel.RealizedSales, &h.Sales),
		load(r, kernel.Recurring, &h.Recurring),
		load(r, kernel.Goals, &h.Goals),
		load(r, kernel.Earmarks, &h.Earmarks),
		load(r, kernel.DebtPayments, &h.DebtPayments),
		load(r, kernel.SweepRules, &h.Sweeps),
	)
	return h, err
}

// load reads a whole collection into a list.
func load[T any](r kernel.Reader, from kernel.Collection[T], into *[]T) error {
	list, err := kernel.List(r, from)
	*into = list
	return err
}
