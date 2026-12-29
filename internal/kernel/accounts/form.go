// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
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
	// Now says that it is what a new account holds today, as its bank shows it, and not what it held before its first
	// transaction. Older payments that come later were in it, and Text is what the correction that says so is called.
	Now  bool
	Text string
}

// Signed is the balance with a minus for what is owed, for a form that does not ask which way it is meant.
func (s Start) Signed() (money.Money, error) {
	if s.Owed {
		return s.Amount.NegChecked()
	}
	return s.Amount, nil
}

// RateKind says why a loan's interest rate is being changed when interest has already been booked.
type RateKind string

// The reasons a loan's rate can change.
const (
	// RateUnchosen means nobody has said whether the old rate was wrong or the rate changed.
	RateUnchosen RateKind = RateKind(repay.RateUnchosen)
	// RateWasWrong means the recorded rate was a mistake, so every booked month that a person did
	// not correct or clear is recalculated at the new rate.
	RateWasWrong RateKind = RateKind(repay.RateWasWrong)
	// RateChanged means the lender changed the rate starting on RateFrom, leaving booked interest
	// before that day as it is.
	RateChanged RateKind = RateKind(repay.RateChanged)
)

// EditPreview says what saving account edits would change in already-booked loan interest and
// escrow entries.
type EditPreview struct {
	// NeedsRateChoice is true when the loan has booked interest and the rate changed, so the
	// person must choose whether the old rate was wrong or the rate changed on a day.
	NeedsRateChoice bool
	// Months is how many already-booked months would change or be removed.
	Months int
	// OwedChange is how much what is owed would change, in the loan's currency: positive means
	// more is owed, negative means less is owed, zero means what is owed stays the same.
	OwedChange money.Money
}

// Edit is a changed account. Stamp is the one the form was opened with.
type Edit struct {
	Draft
	Stamp kernel.Stamp
	// RateKind says whether a changed rate replaces a mistaken one or took effect on RateFrom.
	// Required when the account is a loan with booked interest and APR differs from today's rate.
	RateKind RateKind
	// RateFrom is the first day of the new rate when RateKind is RateChanged. Zero defaults to
	// today.
	RateFrom time.Time
	// Balance corrects the balance in the same step. Nil leaves it as it is.
	Balance *BalanceUpdate
}

// Form is what the form for an account shows.
type Form struct {
	Edit
	// Today is the household's day, used as the starting day when a rate changes.
	Today time.Time
	// PastInterest says whether another rate asks since when it counts.
	repay.PastInterest
	// NextRate is a rate for a year that is saved and begins after today, on RateBegins. It is nil when
	// there is none; APR is the rate until then.
	NextRate   *money.Rate
	RateBegins time.Time
	// Opened is the starting balance on record, to send back as Draft.Start.
	Opened Start
	// CurrencyFixed is set once something is recorded in the currency of the account.
	CurrencyFixed bool
	// KindFixed is set once transactions are booked, which would read the other way round if the
	// account turned from something owned into a debt.
	KindFixed bool
	// Types are what the account can be, by kind.
	Types []TypeChoice
	// Currencies are the ones to choose from: the household's own first, then the rest by code.
	Currencies   []string
	Owners       []Owner
	Institutions []InstitutionDraft
	// Fields are the household's own fields for accounts.
	Fields  []customfields.Def
	CanEdit bool
}

// Bank reads what was typed or chosen for the bank: one of Institutions by its id or its name, or else a name of its own.
func (f Form) Bank(text string) (institutionID, name string) {
	name = strings.TrimSpace(text)
	for _, known := range f.Institutions {
		if known.ID != "" && name != "" && (known.ID == name || bankGroupID(strings.TrimSpace(known.Name)) == bankGroupID(name)) {
			return known.ID, ""
		}
	}
	return "", name
}

// RateDiffers reports whether a rate is another one than the account has now. No rate is not a rate of zero.
func (f Form) RateDiffers(apr *float64) bool { // float: Draft keeps rates as they are stored
	if apr == nil || f.APR == nil {
		return apr != f.APR
	}
	return *apr != *f.APR
}

// Household is the owner of what belongs to everyone.
const Household = domain.GroupOwnerID

// Owner is somebody an account can belong to. The household as a whole is Household and has no name.
type Owner struct {
	ID   string
	Name string
}

func (s service) Form(ctx context.Context, accountID string) (Form, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Form, error) {
		return form(r, accountID, s.k.Allows(kernel.EditRecords), s.k.Today())
	})
}

func form(r kernel.Reader, accountID string, canEdit bool, today time.Time) (Form, error) {
	out := Form{Today: today, CanEdit: canEdit}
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
		out.ID, out.Details, out.Custom = account.ID, accountedit.DetailsOfOn(account, today), account.Custom
		out.Opened = startOf(account)
		if next, found := account.NextRateAfter(today); found {
			rate, err := money.Percent(next.APR)
			if err != nil {
				return Form{}, err
			}
			out.NextRate, out.RateBegins = &rate, next.From
		}
		if !currencyCode(out.Currency) {
			out.Currency = base
			out.Opening.Currency = base
			out.Opened.Amount.Currency = base
			if out.CreditLimit.Currency != "" {
				out.CreditLimit.Currency = base
			}
			if out.MinPayment.Currency != "" {
				out.MinPayment.Currency = base
			}
		}
		recorded, err := holders(r, today)
		if err != nil {
			return Form{}, err
		}
		out.CurrencyFixed, out.KindFixed = currencyCode(account.Currency) && recorded.Hold(accountID), recorded.Booked(accountID)
		out.PastInterest = repay.PastInterestOf(account, recorded.Transactions)
	}
	out.Types = typeChoices(out.Draft, out.KindFixed)
	out.Currencies = currencyChoices(base, settings.FXRates, out.Currency)

	members, err := kernel.List(r, kernel.Members)
	if err != nil {
		return Form{}, err
	}
	out.Owners = owners(members)
	directory, err := buildInstitutions(r)
	if err != nil {
		return Form{}, err
	}
	banks, err := kernelread.ReadBankBook(r)
	if err != nil {
		return Form{}, err
	}
	pointBank(banks, &out.Details, domain.Account{InstitutionID: out.InstitutionID, Institution: out.Institution})
	for _, row := range directory.Rows {
		out.Institutions = append(out.Institutions, row.InstitutionDraft)
	}
	out.Fields, err = ownFields(r)
	return out, err
}

// owners are the household as a whole and each of its members.
func owners(members []domain.Member) []Owner {
	out := []Owner{{ID: domain.GroupOwnerID}}
	for _, m := range members {
		out = append(out, Owner{ID: m.ID, Name: m.Name})
	}
	return out
}

// currencyChoices puts the household's currency first, then the common ones, those the household
// keeps a rate for and the account's own.
func currencyChoices(base string, rates map[string]money.Rate, current string) []string {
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
	return customfields.Of(defs, "account"), nil
}

// holders reads the records that keep an account in its currency.
func holders(r kernel.Reader, today time.Time) (accountedit.Holders, error) {
	var h accountedit.Holders
	var err error
	if h.Goals, err = goalbook.All(r, today); err != nil {
		return h, err
	}
	err = errors.Join(
		load(r, kernel.Transactions, &h.Transactions),
		load(r, kernel.Holdings, &h.Holdings),
		load(r, kernel.RealizedSales, &h.Sales),
		load(r, kernel.Recurring, &h.Recurring),
		load(r, kernel.Earmarks, &h.Earmarks),
		load(r, kernel.DebtPayments, &h.DebtPayments),
		load(r, kernel.SweepRules, &h.Sweeps),
		load(r, kernel.Workflows, &h.Workflows),
		load(r, kernel.Rules, &h.Rules),
	)
	if err != nil {
		return h, err
	}
	h.Recurring = slices.DeleteFunc(h.Recurring, func(item domain.Recurring) bool { return !item.RemovedOn.IsZero() })
	raw, _, err := kernel.Value(r, kernel.Values, txntemplate.Key)
	if err != nil {
		return h, err
	}
	saved, err := txntemplate.Unmarshal(raw)
	if err != nil {
		return h, err
	}
	h.Templates = saved.Items
	if raw, _, err = kernel.Value(r, kernel.SettingValues, kernelread.PreferencesKey); err != nil || raw == "" {
		return h, err
	}
	var monthly prefs.Prefs
	if json.Unmarshal([]byte(raw), &monthly) == nil { // the pages that need them say when nobody can read them
		h.RoundUps = []accountedit.MonthlyRoundUp{{AccountID: monthly.RoundUpFromAccountID, StepMinor: monthly.RoundUpGranularityMinor}}
	}
	return h, nil
}

// load reads a whole collection into a list.
func load[T any](r kernel.Reader, from kernel.Collection[T], into *[]T) error {
	list, err := kernel.List(r, from)
	*into = list
	return err
}
