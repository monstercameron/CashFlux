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
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/prefs"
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
	after := map[string]bool{move.code: true}
	parts := []string{b.base, move.code, worth.String()}
	for _, rate := range move.Rates {
		after[rate.Code] = true
		parts = append(parts, rate.Code, rate.After.String(), b.day(rate.Code).Format(time.DateOnly))
	}
	for _, code := range slices.Sorted(maps.Keys(inUse)) {
		if !after[code] {
			move.Missing = append(move.Missing, code)
			parts = append(parts, code)
		}
	}
	if move.rules, err = ruleConfig(r); err != nil {
		return baseMove{}, err
	}
	p, err := kernelread.Preferences(r)
	if err != nil {
		return baseMove{}, err
	}
	one, err := money.NewRate(1, 1)
	if err != nil {
		return baseMove{}, err
	}
	toNew, err := one.Div(*worth)
	if err != nil {
		return baseMove{}, err
	}
	for _, amount := range amountsIn(b.settings.FlexBudget, p, move.rules) {
		before := money.New(amount.minor, b.base)
		then, err := convert(before, move.code, toNew)
		if err != nil {
			return baseMove{}, err
		}
		// Zero would say that nobody set it.
		then.Amount = max(then.Amount, 1)
		move.Amounts = append(move.Amounts, AmountMove{Kind: amount.kind, Before: before, After: then})
		parts = append(parts, string(amount.kind), strconv.FormatInt(amount.minor, 10))
	}
	move.Stamp = stampOf(parts...)
	return move, nil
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

// kept is an amount in the main currency.
type kept struct {
	kind  AmountKind
	minor int64
}

// limitOf is the alert behind an amount.
var limitOf = map[AmountKind]string{
	AmountLarge: notify.RuleLarge, AmountLow: notify.RuleLowBalance, AmountPay: notify.RulePaycheck, AmountUnusual: notify.RuleUnusual,
}

// preferenceOf is the preference behind an amount.
var preferenceOf = map[AmountKind]string{
	AmountIncome: "monthlyIncomeMinor", AmountPaycheck: "budgetPaycheckMinMinor", AmountSweepKeep: "sweepBufferMinor", AmountRoundUpStep: "roundUpGranularityMinor",
}

// amountsIn returns the amounts that are set.
func amountsIn(flexible int64, p prefs.Prefs, rules notify.RuleConfig) []kept {
	all := []kept{
		{AmountIncome, p.MonthlyIncomeMinor},
		{AmountPaycheck, p.BudgetPaycheckMinMinor},
		{AmountFlexible, flexible},
		{AmountLarge, rules.Thresholds[notify.RuleLarge]},
		{AmountLow, rules.Thresholds[notify.RuleLowBalance]},
		{AmountPay, rules.Thresholds[notify.RulePaycheck]},
		{AmountUnusual, rules.Thresholds[notify.RuleUnusual]},
		{AmountSweepKeep, p.SweepBufferMinor},
		{AmountRoundUpStep, p.RoundUpGranularityMinor},
	}
	return slices.DeleteFunc(all, func(k kept) bool { return k.minor <= 0 })
}

func (m baseMove) save(tx *kernel.Tx) error {
	b := m.book
	days := maps.Clone(b.settings.FXUpdatedAt)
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
	preferences := make(map[string]any)
	limits := false
	for _, amount := range m.Amounts {
		switch rule, field := limitOf[amount.Kind], preferenceOf[amount.Kind]; {
		case rule != "":
			m.rules = withLimit(m.rules, rule, amount.After)
			limits = true
		case field != "":
			preferences[field] = amount.After.Amount
		default:
			b.settings.FlexBudget = amount.After.Amount
		}
	}
	if err := kernel.PutSettings(tx, b.settings); err != nil {
		return err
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
