// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/mainmoney"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
	firststeps "github.com/monstercameron/CashFlux/internal/setup"
)

func (s service) PreviewBase(ctx context.Context, draft BaseDraft) (BaseChange, error) {
	now := s.k.Now()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (BaseChange, error) {
		move, err := planBase(r, now, draft)
		return move.BaseChange, err
	})
}

func (s service) SetBase(ctx context.Context, draft BaseDraft, stamp kernel.Stamp) (kernel.Receipt, error) {
	return s.change(ctx, "setBase", func(tx *kernel.Tx) error {
		move, err := planBase(tx, tx.Now(), draft)
		if err != nil {
			return err
		}
		if stamp != move.Stamp {
			return conflict("main currency", draft.Code)
		}
		if err := move.save(tx); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, firststeps.CurrencyChosenKey, firststeps.Chosen)
	})
}

// baseMove is a change of the main currency that is worked out and not saved.
type baseMove struct {
	BaseChange
	book  book // as it is now
	code  string
	day   time.Time // that of the rate of code
	rules notify.RuleConfig
	// values, plans and goals are those with such amounts in them, converted.
	values []placed
	plans  []domain.Plan
	goals  []domain.Goal
}

// placed is a stored value of the household.
type placed struct {
	place mainmoney.Place
	text  string
}

func spaceOf(p mainmoney.Place) kernel.Keyspace {
	if p.Preserved {
		return kernel.SettingValues
	}
	return kernel.Values
}

func planBase(r kernel.Reader, now time.Time, draft BaseDraft) (baseMove, error) {
	b, err := openBook(r, now)
	if err != nil {
		return baseMove{}, err
	}
	inUse, err := accountsInUse(r)
	if err != nil {
		return baseMove{}, err
	}
	move := baseMove{book: b, code: normalCode(draft.Code)}
	if !b.known(move.code, inUse) || move.code == b.base {
		return baseMove{}, invalid("code", ProblemCurrency)
	}
	for _, code := range b.unread() {
		if code != move.code { // that one is asked for below
			return baseMove{}, invalid("code", ProblemUnread, code)
		}
	}
	worth := b.rate(move.code)
	move.day = b.day(move.code)
	if worth == nil {
		typed, err := currency.ParseQuote(draft.Worth)
		if err != nil {
			return baseMove{}, invalid("worth", ProblemRate)
		}
		worth, move.day = &typed, dateutil.RecordedDay(now, now)
	}
	if move.Rates, err = rebase(b.base, b.rates, move.code, *worth); err != nil {
		return baseMove{}, err
	}
	parts := append([]string{b.base, move.code, worth.String()}, move.missing(inUse)...)
	change, err := changeInto(move.code, *worth, move.book.settings.TwoDecimals)
	if err != nil {
		return baseMove{}, err
	}
	amounts, err := move.convert(r, change)
	if err != nil {
		return baseMove{}, err
	}
	shown, err := move.show(amounts, change)
	if err != nil {
		return baseMove{}, err
	}
	move.Stamp = stampOf(append(parts, shown...)...)
	return move, nil
}

// missing notes the currencies in use that have no rate afterwards, and says what a preview showed of
// all of them.
func (m *baseMove) missing(inUse map[string][]domain.Account) []string {
	after := map[string]bool{m.code: true}
	var parts []string
	for _, rate := range m.Rates {
		after[rate.Code] = true
		parts = append(parts, rate.Code, rate.After.String(), m.book.day(rate.Code).Format(time.DateOnly))
	}
	for _, code := range slices.Sorted(maps.Keys(inUse)) {
		if !after[code] {
			m.Missing = append(m.Missing, code)
			parts = append(parts, code)
		}
	}
	return parts
}

// changing says an amount of the old main currency in the new one.
type changing = func(money.Money) (money.Money, error)

func changeInto(code string, worth money.Rate, in currency.Units) (changing, error) {
	one, err := money.NewRate(1, 1)
	if err != nil {
		return nil, err
	}
	toNew, err := one.Div(worth)
	if err != nil {
		return nil, err
	}
	return func(before money.Money) (money.Money, error) {
		after, err := convert(before, code, toNew, in)
		// Zero would say that nobody set it.
		if before.IsNegative() {
			after.Amount = min(after.Amount, -1)
		} else {
			after.Amount = max(after.Amount, 1)
		}
		return after, err
	}, nil
}

// convert works out everything that is kept in the main currency, and returns the amounts as they are now.
func (m *baseMove) convert(r kernel.Reader, change changing) ([]mainmoney.Amount, error) {
	var err error
	if m.rules, err = ruleConfig(r); err != nil {
		return nil, err
	}
	p, err := kernelread.Preferences(r)
	if err != nil {
		return nil, err
	}
	base := m.book.base
	amounts := mainmoney.InSettings(m.book.settings.FlexBudget, p, m.rules, base)
	for _, place := range mainmoney.Places() {
		raw, ok, err := kernel.Value(r, spaceOf(place), place.Key)
		if err != nil {
			return nil, err
		}
		found := place.Read(raw, base, m.book.settings.TwoDecimals)
		if !ok || len(found) == 0 {
			continue
		}
		text, err := place.Convert(raw, base, m.code, m.book.settings.TwoDecimals, change)
		if err != nil {
			return nil, err
		}
		m.values = append(m.values, placed{place: place, text: text})
		amounts = append(amounts, found...)
	}
	saved, err := kernel.List(r, kernel.Plans)
	if err != nil {
		return nil, err
	}
	plans, found, err := convertEach(saved, mainmoney.Plan, base, change)
	if err != nil {
		return nil, err
	}
	m.plans, amounts = plans, append(amounts, found...)
	held, err := goalbook.All(r, m.book.now)
	if err != nil {
		return nil, err
	}
	goals, found, err := convertEach(held, mainmoney.Goal, base, change)
	if err != nil {
		return nil, err
	}
	m.goals, amounts = goals, append(amounts, found...)
	return amounts, nil
}

// convertEach returns those of some records that hold such amounts, converted, and the amounts as they are now.
func convertEach[T any](all []T, convert func(T, string, changing) (T, []mainmoney.Amount, error), base string, change changing) ([]T, []mainmoney.Amount, error) {
	var changed []T
	var amounts []mainmoney.Amount
	for _, record := range all {
		after, found, err := convert(record, base, change)
		if err != nil {
			return nil, nil, err
		}
		if len(found) > 0 {
			changed, amounts = append(changed, after), append(amounts, found...)
		}
	}
	return changed, amounts, nil
}

// show lists the amounts before and after, each once, and says what a preview showed of them.
func (m *baseMove) show(amounts []mainmoney.Amount, change changing) ([]string, error) {
	var parts []string
	for _, amount := range amounts {
		after, err := change(amount.Money)
		if err != nil {
			return nil, err
		}
		// Earlier versions kept the cash to have at all times in up to four places.
		moved := AmountMove{Kind: amount.Kind, Name: amount.Name, Part: amount.Part, Before: amount.Money, After: after}
		if !slices.Contains(m.Amounts, moved) {
			m.Amounts = append(m.Amounts, moved)
			parts = append(parts, string(amount.Kind), amount.Name, amount.Part, strconv.FormatInt(amount.Money.Amount, 10))
		}
	}
	return parts, nil
}

// rebase says every rate in another main currency, by code.
func rebase(base string, rates map[string]money.Rate, code string, worth money.Rate) ([]RateMove, error) {
	after, err := currency.Rebase(base, rates, code, worth)
	if err != nil {
		return nil, err
	}
	var out []RateMove
	for _, each := range slices.Sorted(maps.Keys(after)) {
		move := RateMove{Code: each, After: after[each]}
		if each != base {
			before := rates[each]
			move.Before = &before
		}
		out = append(out, move)
	}
	return out, nil
}

// limitOf is the alert behind an amount.
var limitOf = map[AmountKind]string{
	mainmoney.Large: notify.RuleLarge, mainmoney.Low: notify.RuleLowBalance, mainmoney.Pay: notify.RulePaycheck, mainmoney.Unusual: notify.RuleUnusual,
}

// preferenceOf is the preference behind an amount.
var preferenceOf = map[AmountKind]string{
	mainmoney.Income: "monthlyIncomeMinor", mainmoney.Paycheck: "budgetPaycheckMinMinor",
	mainmoney.SweepKeep: "sweepBufferMinor",
}

func (m baseMove) save(tx *kernel.Tx) error {
	b := m.book
	before, days := b.settings.RatesIn(b.base), maps.Clone(b.settings.FXUpdatedAt)
	b.settings.BaseCurrency = m.code
	b.settings.FXRates, b.settings.FXUpdatedAt, b.settings.UnreadRates, b.rates = nil, nil, nil, make(map[string]money.Rate)
	for _, rate := range m.Rates {
		day := days[rate.Code]
		if rate.Before == nil {
			day = m.day
		}
		if err := b.set(rate.Code, rate.After, day); err != nil {
			return err
		}
		if day.IsZero() {
			delete(b.settings.FXUpdatedAt, rate.Code)
		}
	}
	if err := spell(tx, before.First()); err != nil {
		return err
	}
	b.keepRates(before)
	preferences := make(map[string]any)
	limits := false
	for _, amount := range m.Amounts {
		switch rule, field := limitOf[amount.Kind], preferenceOf[amount.Kind]; {
		case rule != "":
			m.rules = withLimit(m.rules, rule, amount.After)
			limits = true
		case field != "":
			preferences[field] = amount.After.Amount
		case amount.Kind == mainmoney.Flexible:
			b.settings.FlexBudget = amount.After.Amount
		}
	}
	if err := b.store(tx); err != nil {
		return err
	}
	for _, value := range m.values {
		if err := kernel.SetValue(tx, spaceOf(value.place), value.place.Key, value.text); err != nil {
			return err
		}
	}
	for _, plan := range m.plans {
		if err := kernel.Put(tx, kernel.Plans, plan); err != nil {
			return err
		}
	}
	for _, goal := range m.goals {
		if err := goalbook.Put(tx, goal); err != nil {
			return err
		}
	}
	if len(preferences) > 0 {
		if err := setPreferences(tx, preferences); err != nil {
			return err
		}
	}
	if !limits {
		return nil
	}
	return saveRuleConfig(tx, m.rules)
}
