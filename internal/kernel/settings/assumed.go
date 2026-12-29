// SPDX-License-Identifier: MIT

package settings

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/mainmoney"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
)

// Answer says in which currency older amounts are, see mainmoney.Answer.
type Answer = mainmoney.Answer

// Assumed are older amounts without a currency that were given the one the household counted in, as far as its
// books say, when nothing says that it is the right one. Until somebody answers they count in it.
type Assumed struct {
	// Currency is the one they count in.
	Currency string
	Amounts  []AssumedAmount
	// Readings are what the answers lead to: first those with the currencies that the books name, then those with
	// every other one.
	Readings []AssumedReading
	Stamp    kernel.Stamp
}

// AssumedAmount is one of them.
type AssumedAmount struct {
	Kind AssumedKind
	Name string
	// Amount is what it counts for now.
	Amount money.Money
}

// AssumedKind is what an amount belongs to.
type AssumedKind string

// The kinds.
const (
	AssumedBudget   AssumedKind = "budget"
	AssumedBill     AssumedKind = "bill"
	AssumedTransfer AssumedKind = "transfer" // still to be made
	AssumedTemplate AssumedKind = "template"
)

// AssumedReading is an answer, and what the amounts are then, in the order of Assumed.Amounts.
type AssumedReading struct {
	Answer
	// Likely is set for a currency that the household has or ever had a rate for, or an account in.
	Likely  bool
	Amounts []money.Money
}

const (
	// ProblemAnswerCurrency is an answer with a currency that CashFlux does not know.
	ProblemAnswerCurrency = "settings.problem.answerCurrency"
	// ProblemAnswerThen is an answer that could mean two amounts: Answer.Then says which.
	ProblemAnswerThen = "settings.problem.answerThen"
)

// assumption is an older amount, with what writes an answer into its record.
type assumption struct {
	AssumedAmount
	save func(tx *kernel.Tx, a Answer, units currency.Units) error
}

// assumptions returns the amounts that nobody has confirmed. When they were given different currencies, those with
// the first by code come first and the others are asked about once these are answered.
func assumptions(r kernel.Reader) ([]assumption, error) {
	var all []assumption
	add := func(kind AssumedKind, name string, now money.Money, assumed *money.Money, save func(*kernel.Tx, Answer, currency.Units) error) {
		if assumed != nil && *assumed == now {
			all = append(all, assumption{AssumedAmount{kind, name, now}, save})
		}
	}
	budgets, err := kernelread.LiveBudgets(r)
	if err != nil {
		return nil, err
	}
	for _, b := range budgets {
		add(AssumedBudget, b.Name, b.Limit, b.Assumed, rewrite(kernel.Budgets, b, Answer.Budget))
	}
	bills, err := kernelread.Recurring(r)
	if err != nil {
		return nil, err
	}
	for _, b := range bills {
		add(AssumedBill, b.Label, b.Amount, b.Assumed, rewrite(kernel.Recurring, b, Answer.Bill))
	}
	accounts, err := kernel.ByID(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	moves, err := kernel.List(r, kernel.Earmarks)
	if err != nil {
		return nil, err
	}
	for _, e := range moves {
		add(AssumedTransfer, accounts[e.DestinationID].Name, e.Amount, e.Assumed, rewrite(kernel.Earmarks, e, Answer.Earmark))
	}
	raw, _, err := kernel.Value(r, kernel.Values, mainmoney.TemplatesKey)
	if err != nil {
		return nil, err
	}
	var saved txntemplate.Store
	if json.Unmarshal([]byte(raw), &saved) == nil {
		for _, t := range saved.Items {
			add(AssumedTemplate, t.Name, money.New(t.AmountMinor, t.Currency), t.Assumed, rewriteTemplate(t))
		}
	}
	slices.SortStableFunc(all, func(a, b assumption) int { return cmp.Compare(a.Amount.Currency, b.Amount.Currency) })
	return slices.DeleteFunc(all, func(a assumption) bool { return a.Amount.Currency != all[0].Amount.Currency }), nil
}

func rewrite[T any](c kernel.Collection[T], record T, answered func(Answer, T, currency.Units) (T, error)) func(*kernel.Tx, Answer, currency.Units) error {
	return func(tx *kernel.Tx, a Answer, units currency.Units) error {
		next, err := answered(a, record, units)
		if err != nil {
			return err
		}
		return kernel.Put(tx, c, next)
	}
}

func rewriteTemplate(t domain.TxnTemplate) func(*kernel.Tx, Answer, currency.Units) error {
	return func(tx *kernel.Tx, a Answer, units currency.Units) error {
		raw, _, err := kernel.Value(tx, kernel.Values, mainmoney.TemplatesKey)
		if err != nil {
			return err
		}
		if raw, err = a.Template(raw, t.ID, units); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, mainmoney.TemplatesKey, raw)
	}
}

// answersFor is what the household can have counted in, for an answer with a currency.
func answersFor(household settings.Settings, accounts []domain.Account, assumed string) (likely []string, then func(code string) []string) {
	rates := household.RatesIn(household.BaseCurrency)
	likely = mainmoney.Known(rates, household.Unreadable(), accounts)
	told := rates.First() != rates.Base
	return likely, func(code string) []string { return mainmoney.Then(code, assumed, told, likely) }
}

func (s service) Assumed(ctx context.Context) (Assumed, error) {
	return kernel.Query(ctx, s.k, readAssumed)
}

func readAssumed(r kernel.Reader) (Assumed, error) {
	all, err := assumptions(r)
	if err != nil || len(all) == 0 {
		return Assumed{}, err
	}
	household, err := kernel.Settings(r)
	if err != nil {
		return Assumed{}, err
	}
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return Assumed{}, err
	}
	out := Assumed{Currency: all[0].Amount.Currency}
	parts := make([]string, 0, 3*len(all))
	for _, a := range all {
		out.Amounts = append(out.Amounts, a.AssumedAmount)
		parts = append(parts, string(a.Kind), a.Name, a.Amount.String())
	}
	out.Stamp = stampOf(parts...)
	likely, then := answersFor(household, accounts, out.Currency)
	codes := slices.Concat([]string{out.Currency}, likely, currency.Codes())
	seen := map[string]bool{}
	for _, code := range codes {
		if seen[code] {
			continue
		}
		seen[code] = true
		for _, answer := range mainmoney.Answers(code, then(code), household.TwoDecimals) {
			reading := AssumedReading{Answer: answer, Likely: slices.Contains(likely, code)}
			for _, a := range all {
				minor, err := household.TwoDecimals.Reread(a.Amount.Amount, answer.Then, code)
				if err != nil {
					break // too large to be meant
				}
				reading.Amounts = append(reading.Amounts, money.New(minor, code))
			}
			if len(reading.Amounts) == len(all) {
				out.Readings = append(out.Readings, reading)
			}
		}
	}
	return out, nil
}

func (s service) NameAssumed(ctx context.Context, answer Answer, stamp kernel.Stamp) (kernel.Receipt, error) {
	return s.change(ctx, "nameAssumed", func(tx *kernel.Tx) error {
		answer := Answer{Currency: strings.ToUpper(strings.TrimSpace(answer.Currency)), Then: strings.ToUpper(strings.TrimSpace(answer.Then))}
		if !currency.Valid(answer.Currency) || answer.Then != "" && !currency.Valid(answer.Then) {
			return invalid("currency", ProblemAnswerCurrency)
		}
		all, err := assumptions(tx)
		if err != nil || len(all) == 0 {
			return err // answered already
		}
		now, err := readAssumed(tx)
		if err != nil {
			return err
		}
		if now.Stamp != stamp {
			return conflict("older amounts", now.Currency)
		}
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		accounts, err := kernel.List(tx, kernel.Accounts)
		if err != nil {
			return err
		}
		_, then := answersFor(household, accounts, now.Currency)
		answer, settled := answer.Settled(then(answer.Currency), household.TwoDecimals)
		if !settled {
			return invalid("then", ProblemAnswerThen)
		}
		for _, a := range all {
			if err := a.save(tx, answer, household.TwoDecimals); err != nil {
				return err
			}
		}
		return nil
	})
}
