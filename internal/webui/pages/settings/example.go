// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Example answers with made-up records, so that the page can be built and looked at before the
// kernel has the area. Only the preview shows it, and it goes away with the first real answer.
// Commands change its own memory, never a household. What this version of the app cannot do yet is
// answered with that, so that the page promises nothing.
func Example() settings.API {
	return newExample()
}

func newExample() *example {
	return &example{
		cur: settings.Currencies{Today: exampleToday, CanEdit: true, Base: "USD", Choices: exampleCodes(), Rates: []settings.Rate{
			{Code: "CHF", Accounts: 2},
			{Code: "EUR", Worth: exampleRate("1.08"), Day: exampleDay(time.December, 19), Accounts: 3},
			{Code: "GBP", Worth: exampleRate("1.27"), Day: exampleDay(time.November, 2), Old: true, Accounts: 1},
			{Code: "JPY", Worth: exampleRate("0.0064"), Day: exampleDay(time.December, 19)},
		}},
		cal: settings.Calendar{
			Today: exampleToday, CanEdit: true, WeekStart: settings.WeekSunday, Payday: exampleDay(time.December, 11),
			DateStyle: "long",
			DateStyles: []settings.DateExample{
				{Style: "long", Example: "Dec 21, 2026"},
				{Style: "us", Example: "12/21/2026"},
				{Style: "eu", Example: "21/12/2026"},
				{Style: "iso", Example: "2026-12-21"},
			},
		},
		fields: settings.Fields{CanEdit: true, Records: []string{"transaction", "account", "budget", "goal", "task"}, Groups: []settings.FieldGroup{
			{For: "transaction", Fields: []settings.Field{
				{FieldDraft: settings.FieldDraft{ID: "tax", For: "transaction", Name: "Tax year", Key: "tax_year", Kind: settings.FieldNumber, Required: true}, Used: 214, InFormula: true},
				{FieldDraft: settings.FieldDraft{ID: "claim", For: "transaction", Name: "Can be claimed back from the employer or the insurance", Key: "claim", Kind: settings.FieldChoice, Choices: []string{"No", "Employer", "Insurance"}}, Used: 31},
			}},
			{For: "account", Fields: []settings.Field{{FieldDraft: settings.FieldDraft{ID: "card", For: "account", Name: "Card runs out", Key: "card_until", Kind: settings.FieldDate}, Used: 1}}},
		}},
		rules: exampleAlerts(),
	}
}

type example struct {
	// API is nil. It stands for the commands of the sections that are not here.
	settings.API
	mu     sync.Mutex
	cur    settings.Currencies
	cal    settings.Calendar
	fields settings.Fields
	rules  settings.Alerts
}

// Unusable finds nothing: the example has no household.
func (e *example) Unusable(context.Context) ([]settings.Wrong, error) { return nil, nil }

// Appearance is not here, because the made-up look would change nothing on the screen.
func (e *example) Appearance(context.Context) (settings.Appearance, error) {
	return settings.Appearance{}, refused("", notHere)
}

func (e *example) Service(context.Context) (settings.Service, error) {
	return settings.Service{}, refused("", notHere)
}

func (e *example) Safety(context.Context) (settings.Safety, error) {
	return settings.Safety{}, refused("", notHere)
}

func (e *example) SyncStatus(context.Context) (settings.SyncStatus, error) {
	return settings.SyncStatus{}, refused("", notHere)
}

func (e *example) LockStatus(context.Context) (settings.LockStatus, error) {
	return settings.LockStatus{}, refused("", notHere)
}

func (e *example) Books(context.Context) (settings.Books, error) {
	return settings.Books{}, refused("", notHere)
}

var exampleToday = exampleDay(time.December, 21)

func exampleDay(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

// exampleRate reads "1.08", or returns nil for what is no rate.
func exampleRate(text string) *money.Rate {
	rate, err := currency.ParseQuote(text)
	if err != nil {
		return nil
	}
	return &rate
}

func exampleCodes() []string {
	first := []string{"USD", "CHF", "EUR", "GBP", "JPY"}
	return append(first, slices.DeleteFunc(currency.Codes(), func(code string) bool { return slices.Contains(first, code) })...)
}

func exampleAlerts() settings.Alerts {
	dollars := func(cents int64) *money.Money { m := money.New(cents, "USD"); return &m }
	return settings.Alerts{
		CanEdit: true, Base: "USD", Outside: settings.PermissionNone, Quiet: settings.Quiet{On: true, From: 22 * 60, Until: 7 * 60}, Members: []settings.Member{{ID: "ana", Name: "Ana"}, {ID: "ben", Name: "Ben"}},
		Rules: []settings.AlertRule{
			{Kind: settings.AlertBills, On: true, Asks: settings.AsksDays, Days: 3},
			{Kind: settings.AlertBudgets, On: true},
			{Kind: settings.AlertLow, On: true, Asks: settings.AsksAmount, Limit: dollars(10000), MemberID: "ana", Member: "Ana"},
			{Kind: settings.AlertShort, On: true}, {Kind: settings.AlertLimit, On: true},
			{Kind: settings.AlertLarge, On: true, Asks: settings.AsksAmount, Limit: dollars(50000)},
			{Kind: settings.AlertUnusual, On: true, Asks: settings.AsksAmount, Limit: dollars(5000), Doubt: dollars(500000)},
			{Kind: settings.AlertPay, On: true, Asks: settings.AsksAmount, Limit: dollars(50000)},
			{Kind: settings.AlertPayLate, On: true}, {Kind: settings.AlertBalances, On: true}, {Kind: settings.AlertTasks},
			{Kind: settings.AlertSummary, On: true, Asks: settings.AsksRhythm, Rhythm: settings.Weekly},
			{Kind: settings.AlertMissing, On: true, Fixed: true},
		},
		Ages: []settings.Age{{AccountType: "checking", Days: 7}, {AccountType: "savings", Days: 30}, {AccountType: "credit_card", Days: 14}, {AccountType: "property", Days: settings.AgeNever}},
	}
}

// refused is what the kernel says to an input it does not take.
func refused(field, code string, args ...any) error {
	return &kernel.InvalidError{Problems: []kernel.Problem{{Field: field, Code: code, Args: args}}}
}

// change runs a command alone.
func (e *example) change(command func() error) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return command()
}

// set is change for the settings of the household.
func (e *example) set(command func() error) (kernel.Receipt, error) {
	return kernel.Receipt{Command: "settings.example"}, e.change(command)
}

func read[T any](e *example, value *T) (T, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return *value, nil
}

func (e *example) Page(context.Context) (settings.Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := settings.Page{Today: exampleToday, CanEdit: true, Summary: settings.Summary{Currency: e.cur.Base, WeekStart: e.cal.WeekStart, AlertsAll: len(e.rules.Rules)}}
	old := 0
	for _, rate := range e.cur.Rates {
		switch {
		case rate.Worth != nil:
			out.Summary.Rates++
			if rate.Old {
				old++
			}
		case len(out.Alerts) == 0:
			out.Alerts = append(out.Alerts, settings.Alert{Kind: settings.AboutMissingRate, Currency: rate.Code, Count: rate.Accounts})
		}
	}
	if old > 0 {
		out.Alerts = append(out.Alerts, settings.Alert{Kind: settings.AboutOldRates, Count: old})
	}
	for _, group := range e.fields.Groups {
		out.Summary.Fields += len(group.Fields)
	}
	for _, rule := range e.rules.Rules {
		if rule.On {
			out.Summary.AlertsOn++
		}
	}
	return out, nil
}

func (e *example) Currencies(context.Context) (settings.Currencies, error) {
	out, err := read(e, &e.cur)
	out.Rates = slices.Clone(out.Rates)
	return out, err
}

// Assumed has none: the household of the example is a new one.
func (e *example) Assumed(context.Context) (settings.Assumed, error) { return settings.Assumed{}, nil }

func (e *example) NameAssumed(context.Context, settings.Answer, kernel.Stamp) (kernel.Receipt, error) {
	return kernel.Receipt{}, nil
}

func (e *example) rate(code string) int {
	return slices.IndexFunc(e.cur.Rates, func(r settings.Rate) bool { return r.Code == code })
}

// PreviewRate knows about made-up balances of 1,200 in each account.
func (e *example) PreviewRate(_ context.Context, draft settings.RateDraft) (settings.RateEffect, error) {
	worth, one := exampleRate(draft.Worth), exampleRate("1")
	if worth == nil {
		return settings.RateEffect{}, refused("worth", settings.ProblemRate)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	inverse, err := one.Div(*worth)
	if err != nil {
		return settings.RateEffect{}, err
	}
	effect := settings.RateEffect{Inverse: inverse}
	if at := e.rate(draft.Code); at >= 0 {
		effect.Accounts = e.cur.Rates[at].Accounts
	}
	effect.Held = money.New(int64(effect.Accounts)*120000, draft.Code)
	counts, err := worth.Of(effect.Held.Amount, money.RoundHalfEven)
	effect.Counts = money.New(counts, e.cur.Base)
	return effect, err
}

func (e *example) SetRate(_ context.Context, edit settings.RateEdit) (kernel.Receipt, error) {
	return e.set(func() error {
		worth := exampleRate(edit.Worth)
		switch {
		case edit.Code == e.cur.Base || !currency.Valid(edit.Code):
			return refused("code", settings.ProblemCurrency)
		case worth == nil:
			return refused("worth", settings.ProblemRate)
		case edit.Day.IsZero() || edit.Day.After(exampleToday):
			return refused("day", settings.ProblemDay)
		}
		at := e.rate(edit.Code)
		if at < 0 {
			at = len(e.cur.Rates)
			e.cur.Rates = append(slices.Clone(e.cur.Rates), settings.Rate{Code: edit.Code})
		}
		e.cur.Rates = slices.Clone(e.cur.Rates)
		e.cur.Rates[at].Worth, e.cur.Rates[at].Day, e.cur.Rates[at].Old = worth, edit.Day, edit.Day.Before(exampleToday.AddDate(0, 0, -30))
		return nil
	})
}

func (e *example) RemoveRate(_ context.Context, code string, _ kernel.Stamp) (kernel.Receipt, error) {
	return e.set(func() error {
		e.cur.Rates = slices.DeleteFunc(slices.Clone(e.cur.Rates), func(r settings.Rate) bool { return r.Code == code })
		return nil
	})
}

func (e *example) LookUp(context.Context) ([]settings.Proposal, error) {
	yen, pound := exampleRate("0.0064"), exampleRate("1.27")
	return []settings.Proposal{
		{Code: "CHF", Worth: *exampleRate("1.13"), Base: "USD", Day: exampleToday},
		{Code: "GBP", Worth: *exampleRate("1.29"), Base: "USD", Now: pound, Day: exampleToday},
		{Code: "JPY", Worth: *exampleRate("0.0091"), Base: "USD", Now: yen, Day: exampleToday, Far: true},
	}, nil
}

func (e *example) SaveProposals(_ context.Context, proposals []settings.Proposal) (kernel.Receipt, error) {
	return e.set(func() error {
		e.cur.Rates = slices.Clone(e.cur.Rates)
		for _, proposal := range proposals {
			if at := e.rate(proposal.Code); at >= 0 {
				e.cur.Rates[at].Worth, e.cur.Rates[at].Day, e.cur.Rates[at].Old = &proposal.Worth, proposal.Day, false
			}
		}
		return nil
	})
}

func (e *example) PreviewBase(_ context.Context, draft settings.BaseDraft) (settings.BaseChange, error) {
	out := settings.BaseChange{}
	err := e.change(func() error {
		to := exampleRate(draft.Worth)
		if at := e.rate(draft.Code); at >= 0 && e.cur.Rates[at].Worth != nil {
			to = e.cur.Rates[at].Worth
		}
		switch {
		case draft.Code == e.cur.Base || !currency.Valid(draft.Code):
			return refused("code", settings.ProblemCurrency)
		case to == nil:
			return refused("worth", settings.ProblemRate)
		}
		one, err := money.NewRate(1, 1)
		if err != nil {
			return err
		}
		for _, rate := range append([]settings.Rate{{Code: e.cur.Base, Worth: &one}}, e.cur.Rates...) {
			if rate.Code == draft.Code {
				continue
			}
			if rate.Worth == nil {
				out.Missing = append(out.Missing, rate.Code)
				continue
			}
			after, err := rate.Worth.Div(*to)
			if err != nil {
				return err
			}
			move := settings.RateMove{Code: rate.Code, Before: rate.Worth, After: after}
			if rate.Code == e.cur.Base {
				move.Before = nil
			}
			out.Rates = append(out.Rates, move)
		}
		return nil
	})
	return out, err
}
