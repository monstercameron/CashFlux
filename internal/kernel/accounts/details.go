// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/accountflow"
	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/accountview"
	"github.com/monstercameron/CashFlux/internal/carduse"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

// soonest is how many coming payments of an account are listed.
const soonest = 3

// Details is everything to know about one account. Amounts of a debt are what is owed, so they are
// positive, and going up is owing more.
type Details struct {
	Row
	// Debt is set when the account is money owed.
	Debt bool
	// Standing says in what sense the account holds its amount, or nil when that is not known.
	Standing *Standing
	Form     Form
	// Concerns are what needs attention in this account, worst first.
	Concerns []Concern

	Archived bool
	// CanMatch and CanTransfer say what the person can do besides editing, for which there is Form.CanEdit.
	CanMatch    bool
	CanTransfer bool
	// IsMember is set for somebody of the household. Only they can have an account of their own to start with.
	IsMember bool
	// Mine and Everyones say whether new transactions of the person and of the household start on
	// this account.
	Mine      bool
	Everyones bool

	// Past is the balance at the end of each day up to today, the last one. Ahead goes on from there with
	// what is expected of a cash account. It is empty when nothing is known, and starts today without a Past.
	Past  []DayBalance
	Ahead []DayBalance
	// Low is the lowest day ahead, or nil when the balance never goes below that of today.
	Low *LowPoint
	// AheadMissing are the currencies of payments that Ahead and Low leave out, because they have no exchange rate.
	AheadMissing []string
	// In and Out are the money that came in and went out this month, without transfers. For
	// property and investments Change is what they gained since the end of last month, nil when their
	// records began later.
	In     money.Money
	Out    money.Money
	Change *money.Money
	// Brought and Took are what transfers brought and took this month, and LeftOut is how many entries are left out
	// of reports. None of it is in In and Out.
	Brought, Took money.Money
	LeftOut       int
	// Corrected is what corrections made of the balance this month: below zero they left less in the account, or more
	// to pay on a debt.
	Corrected money.Money
	// LimitUsed is how much of the credit limit is used, in percent, or nil without a limit.
	LimitUsed *int
	// Matched is the day through which the account was matched with statements, or zero.
	Matched time.Time
	// Soon are the next payments of a cash account.
	Soon []Coming
	// Aside is what is set aside in the account.
	Aside     []Aside
	Documents []DocumentRow
}

// Ways says in which directions money went.
type Ways string

// The directions.
const (
	NoWay    Ways = ""
	InOnly   Ways = "in"
	OutOnly  Ways = "out"
	BothWays Ways = "both"
)

func waysOf(in, out money.Money) Ways {
	switch {
	case in.IsZero() && out.IsZero():
		return NoWay
	case out.IsZero():
		return InOnly
	case in.IsZero():
		return OutOnly
	}
	return BothWays
}

// Flow says whether money came in or went out this month, besides transfers.
func (d Details) Flow() Ways { return waysOf(d.In, d.Out) }

// Transfers says whether transfers brought or took money this month.
func (d Details) Transfers() Ways { return waysOf(d.Brought, d.Took) }

// Standing is what an account comes to in the words of a person. Kind says which side of zero is meant, so
// Amount is never below it.
type Standing struct {
	Kind   StandingKind
	Amount money.Money
}

// StandingKind is the sense in which an account holds an amount.
type StandingKind string

// What an account can come to. A thing with a value is worth something, and a debt paid too far is in favor.
const (
	Holds     StandingKind = "holds"
	Worth     StandingKind = "worth"
	Owes      StandingKind = "owes"
	InFavor   StandingKind = "favor"
	BelowZero StandingKind = "overdrawn"
)

// DayBalance is a balance at the end of a day.
type DayBalance struct {
	Day    time.Time
	Amount money.Money
}

// LowPoint is the lowest balance ahead. Cause is the largest payment of that day, if it has a name.
type LowPoint struct {
	DayBalance
	Cause string
}

// Coming is money that is expected to come in, or to go out when it is negative.
type Coming struct {
	Name   string
	Day    time.Time
	Amount money.Money
	// Late is set when the day is past. The payment is still expected, because it has not come.
	Late bool
}

// Aside is money set aside in an account for a goal. Without a GoalID it is a transfer to the account that waits to be
// made, for the purpose in Name if it has one: no goal has set it aside. NoRate is set when Amount is in another currency and no exchange rate exists to convert it
// to the account's currency.
type Aside struct {
	GoalID string
	Name   string
	Amount money.Money
	NoRate bool
}

func (s service) Details(ctx context.Context, accountID string, months int) (Details, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Details, error) {
		account, err := kernel.Require(r, kernel.Accounts, accountID)
		if err != nil {
			return Details{}, err
		}
		if account, err = kernelread.KnownSince(r, account); err != nil {
			return Details{}, err
		}
		b, own, err := readDetailsBooks(r, s.k.Now(), s.k.Today(), account)
		if err != nil {
			return Details{}, err
		}
		out, err := b.details(account, own, months)
		if err != nil {
			return Details{}, err
		}
		if out.Form, err = detailsForm(r, b, account, s.k.Allows(kernel.EditRecords)); err != nil {
			return Details{}, err
		}
		out.Concerns = toldTo(out.Concerns, out.Form.CanEdit)
		free := out.Form.CanEdit && !account.Archived
		out.CanMatch = free && account.Type.IsReconcilable() && !account.Type.IsValuation()
		out.CanTransfer = free && transfer.CanReceive(account) && b.canTransfer()
		for _, m := range b.members {
			if m.ID == s.k.Actor().MemberID {
				out.IsMember, out.Mine = true, m.Prefs.DefaultAccountID == accountID
			}
		}
		return out, nil
	})
}

// readDetailsBooks loads only what one account's drawer needs: skipping AccountGroups,
// all-account balances, full institution listings, dues for non-cash accounts, and sweep
// suggestions when no rule targets this account.
func readDetailsBooks(r kernel.Reader, now, today time.Time, account domain.Account) (*books, []domain.Transaction, error) {
	b := &books{r: r, now: now, today: today}
	settings, err := kernel.Settings(r)
	if err != nil {
		return nil, nil, err
	}
	b.windows = kernelread.FreshnessWindows(settings)
	if b.holdings, err = readHoldings(r, b.today); err != nil {
		return nil, nil, err
	}
	b.stored = map[string]money.Money{}
	own := ownEntries(account.ID, b.transactions)
	if bal, err := ledger.BalanceThrough(account, own, b.today); err == nil && money.Keepable(bal.Amount) {
		b.stored[account.ID] = bal
	}
	b.split(b.accountList)
	if err := load(r, kernel.Members, &b.members); err != nil {
		return nil, nil, err
	}
	b.strays = straying(map[string]domain.Account{account.ID: account}, own)
	if account.InstitutionID != "" || account.Institution != "" {
		if b.banks, err = readBankbook(r); err != nil {
			return nil, nil, err
		}
	}
	if !account.Archived && transfer.CanSend(account) {
		if b.dues, err = b.readDues(r, now); err != nil {
			return nil, nil, err
		}
	}
	if !account.Archived {
		rules, err := kernel.List(r, kernel.SweepRules)
		if err != nil {
			return nil, nil, err
		}
		rules = slices.DeleteFunc(rules, func(rule domain.SweepRule) bool { return rule.SourceAccountID != account.ID })
		if b.sweeps, err = suggest(rules, b.holdings, b.today); err != nil {
			return nil, nil, err
		}
	}
	return b, own, nil
}

// detailsForm populates the subset of Form that Details displays and callers check
// (CanEdit, ID, Stamp, Details, Custom, Owners, matching Institution, Fields),
// skipping holders() (8 table loads), buildInstitutions(), currencyChoices(), and
// duplicate Members reads that are only needed by the Edit form drawer.
func detailsForm(r kernel.Reader, b *books, account domain.Account, canEdit bool) (Form, error) {
	stamp, err := kernel.StampOf(r, kernel.Accounts, account.ID)
	if err != nil {
		return Form{}, err
	}
	settings, err := kernel.Settings(r)
	if err != nil {
		return Form{}, err
	}
	opened := startOf(account)
	out := Form{
		Today:   b.today,
		CanEdit: canEdit,
		Owners:  owners(b.members),
		Edit: Edit{
			Stamp: stamp,
			Draft: Draft{ID: account.ID, Details: accountedit.DetailsOfOn(account, b.today), Custom: account.Custom},
		},
		Opened: opened,
	}
	if out.Currency == "" {
		out.Currency = accountedit.BaseCurrencyOrDefault(settings.BaseCurrency)
	}
	b.banks.point(&out.Details, account)
	if bank := b.banks.of(account); bank.ID != "" {
		out.Institutions = []InstitutionDraft{draftOf(bank)}
	}
	out.Fields, err = ownFields(r)
	return out, err
}

func (b *books) details(account domain.Account, own []domain.Transaction, months int) (Details, error) {
	out := Details{Archived: account.Archived, Debt: account.IsLiability()}
	var err error
	if !account.Archived {
		// The concerns look at fewer days than the course, and get the first part of what is worked out for it.
		if transfer.CanSend(account) {
			if _, _, err = b.ahead(account, dues.CourseDays); err != nil {
				return Details{}, err
			}
		}
		if out.Concerns, err = b.concerns([]domain.Account{account}); err != nil {
			return Details{}, err
		}
	} else if c, ok := b.strays[account.ID]; ok {
		out.Concerns = []Concern{c}
	}
	out.Row = b.row(account, out.Concerns)
	if out.Debt {
		if out.Row, err = owed(out.Row); err != nil {
			return Details{}, err
		}
	}
	if out.Standing, err = standing(out.Row, out.Debt); err != nil {
		return Details{}, err
	}
	settings, err := kernel.Settings(b.r)
	if err != nil {
		return Details{}, err
	}
	out.Everyones = settings.DefaultAccountID == account.ID
	if through, ok := reconcile.Through(account.Reconciliations); ok {
		out.Matched = through
	}
	if out.Row.Amount != nil {
		if err := b.course(account, own, months, &out); err != nil {
			return Details{}, err
		}
	}
	if limit := account.CreditLimit; out.Debt && out.Row.Amount != nil && limit.Currency == account.Currency {
		if percent, ok, err := carduse.Percent(max(0, out.Row.Amount.Amount), limit.Amount); err != nil {
			return Details{}, err
		} else if ok {
			out.LimitUsed = &percent
		}
	}
	if err := b.month(account, own, &out); err != nil {
		return Details{}, err
	}
	out.Aside = b.aside(account)
	out.Documents, err = documentRows(b.r, account, b.now)
	return out, err
}

// standing reads the amount of an account, which is above zero for what is owed.
func standing(row Row, debt bool) (*Standing, error) {
	if row.Amount == nil {
		return nil, nil
	}
	amount, err := row.Amount.AbsChecked()
	if err != nil {
		return nil, err
	}
	out := &Standing{Kind: Holds, Amount: amount}
	switch below := row.Amount.IsNegative(); {
	case below && debt:
		out.Kind = InFavor
	case below:
		out.Kind = BelowZero
	case debt:
		out.Kind = Owes
	case row.Kind == accountkind.Property:
		out.Kind = Worth
	}
	return out, nil
}

// course fills in how the balance came about and where it goes. Six months begin on the day of the same number six
// months ago, or on the last day of a shorter month, and without months it is everything since the account is known.
func (b *books) course(account domain.Account, own []domain.Transaction, months int, out *Details) error {
	history := accountview.PrepareHistory(account, own)
	if !history.Overflowed() {
		first := ledger.Begins([]domain.Account{account}, own, b.now)
		if from := dateutil.AddMonthsClamped(b.today, -months); months > 0 && from.After(first) {
			first = from
		}
		days := dateutil.DaysBetween(first, b.today) + 1
		for i, minor := range history.Series(b.today, days) {
			amount, err := b.listed(account, minor)
			if err != nil {
				return err
			}
			out.Past = append(out.Past, DayBalance{Day: b.today.AddDate(0, 0, i+1-days), Amount: amount})
		}
	}
	if !transfer.CanSend(account) {
		return nil
	}
	expected, known, err := b.ahead(account, dues.CourseDays)
	if err != nil || !known {
		return err
	}
	coming := expected.Days
	if len(out.Past) > 0 {
		coming = coming[1:] // the past ends with today
	}
	for _, day := range coming {
		out.Ahead = append(out.Ahead, DayBalance(day))
	}
	out.AheadMissing = slices.Compact(slices.Sorted(slices.Values(slices.Concat(expected.In.Missing, expected.Out.Missing))))
	now, err := expected.Start.Amount.Sub(expected.Overdrawn.Amount) // the first of the days is without what is late
	if err != nil {
		return err
	}
	if below, err := expected.Low.Amount.Cmp(now); err != nil {
		return err
	} else if below < 0 {
		out.Low = &LowPoint{DayBalance: DayBalance(expected.Low), Cause: expected.Largest(expected.Low.Day)}
	}
	for _, d := range expected.Events[:min(soonest, len(expected.Events))] {
		coming := Coming{Name: d.Name, Day: d.Day, Amount: d.Amount, Late: d.Day.Before(b.today)}
		if d.Value != nil {
			coming.Amount = *d.Value
		}
		out.Soon = append(out.Soon, coming)
	}
	return nil
}

// month fills in what happened since the end of last month.
func (b *books) month(account domain.Account, own []domain.Transaction, out *Details) error {
	out.In, out.Out = money.Zero(account.Currency), money.Zero(account.Currency)
	first := dateutil.MonthStart(b.today)
	flow, err := accountflow.PeriodFlowChecked(account, own, first, b.today.AddDate(0, 0, 1))
	if err != nil {
		return err
	}
	out.In, out.Out, out.Brought, out.Took, out.LeftOut, out.Corrected = flow.In, flow.Out, flow.Brought, flow.Took, flow.LeftOut, flow.Corrected
	if account.InflowSign() < 0 {
		out.In, out.Out, out.Brought, out.Took = flow.Out, flow.In, flow.Took, flow.Brought
		if out.Corrected, err = flow.Corrected.NegChecked(); err != nil {
			return err
		}
	}
	if !account.Type.IsValuation() {
		return nil
	}
	if ledger.Begins([]domain.Account{account}, own, b.now).After(first) {
		return nil // nobody knows what it was worth when the month began
	}
	before, err := ledger.BalanceThrough(account, own, first.AddDate(0, 0, -1))
	if err != nil {
		return err
	}
	if out.Row.Amount == nil {
		return nil
	}
	prior, err := b.listed(account, before.Amount)
	if err != nil {
		return err
	}
	change, err := out.Row.Amount.Sub(prior)
	if err != nil {
		return err
	}
	out.Change = &change
	return nil
}

// aside lists what is set aside in an account, also for finished goals that still hold money, as Goals does, and the
// transfers to it that wait. Amounts in another currency are kept as they are
// and marked NoRate when there is no exchange rate to convert them.
func (b *books) aside(account domain.Account) []Aside {
	here := func(amount money.Money) (money.Money, bool) {
		if amount.Currency == "" || amount.Currency == account.Currency {
			return amount, false
		}
		if converted, err := b.rates.Convert(amount, account.Currency); err == nil {
			return converted, false
		}
		return amount, true
	}
	var out []Aside
	for _, goal := range b.goals {
		for _, a := range goal.Allocations {
			if a.AccountID == account.ID && !a.Amount.IsZero() {
				converted, noRate := here(a.Amount)
				out = append(out, Aside{GoalID: goal.ID, Name: goal.Name, Amount: converted, NoRate: noRate})
			}
		}
	}
	for _, e := range b.earmarks {
		if e.DestinationID != account.ID {
			continue
		}
		amount := waiting.Amount(e)
		if e.Arrives != nil {
			amount = *e.Arrives
		}
		if amount.IsZero() {
			continue
		}
		converted, noRate := here(amount)
		out = append(out, Aside{Name: e.Note, Amount: converted, NoRate: noRate})
	}
	return out
}
