// SPDX-License-Identifier: MIT

package documents

import (
	"cmp"
	"slices"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/statement"
)

// A file can have lines in several currencies. An amount is always in the currency that its line says, with the
// decimals of that currency. It is never converted, and never added to an amount in another one: a line that is not
// in the currency of the account waits until a person types what it was there.

// currencyOf returns the currency of a line of a file by what statement.Line has as Currency and Mark. usual is the one of the account, or of the file while that is
// not known. A sign can mean several: "$" on the line of a Canadian account stands for Canadian dollars. What names a
// currency that the app does not know is returned as it is written.
func currencyOf(code, mark, usual string) string {
	for _, name := range []string{code, mark} {
		if namesMoney(name) && !currency.Fits(name, usual) {
			return cmp.Or(currency.Named(name), name)
		}
	}
	return usual
}

// namesMoney reports whether a cell of the column for currencies names one, also one that the app does not know, such
// as BTC.
func namesMoney(name string) bool {
	return currency.IsSign(name) || len(currency.Meant(name)) > 0 ||
		len(name) >= 3 && len(name) <= 5 && !containsOther(name, unicode.IsUpper)
}

func containsOther(s string, is func(rune) bool) bool {
	return slices.ContainsFunc([]rune(s), func(r rune) bool { return !is(r) })
}

// onlyCurrency returns the currency that every line of a file is in, or nothing when there are several.
func onlyCurrency(lines []statement.Line, usual string) string {
	only := ""
	for i, l := range lines {
		code := currencyOf(l.Currency, l.Mark, usual)
		if !currency.Valid(code) || i > 0 && code != only {
			return ""
		}
		only = code
	}
	return only
}

// inOwn returns the lines with their currency, and the amount of each in the decimals of that. read reads all lines
// with so many decimals. A balance beside a line stays as it was read: it is one of the account.
func (s said) inOwn(read func(decimals int) []statement.Line) []statement.Line {
	usual := s.units.Decimals(s.code)
	again := map[int][]statement.Line{usual: s.file}
	out := slices.Clone(s.file)
	for i := range out {
		l := &out[i]
		l.Currency = currencyOf(l.Currency, l.Mark, s.code)
		decimals := s.units.Decimals(l.Currency)
		if again[decimals] == nil {
			again[decimals] = read(decimals)
		}
		own := again[decimals][i]
		if l.Amount, l.HasAmount, l.Fee = own.Amount, own.HasAmount, own.Fee; !currency.Valid(l.Currency) {
			l.Amount, l.HasAmount, l.Fee = 0, false, 0 // Nobody knows how many decimals it has.
		}
		l.Flaw = own.Flaw
	}
	return out
}

// foreign reports whether a line is not in the currency of the account, or of the file while that is not known.
func (s said) foreign(l statement.Line) bool { return l.Currency != s.code }

// effect returns what a line does to the account, in its currency. It is false while nobody knows: a line that is in
// another currency, or that has no amount, says nothing about it before it is a transaction.
func (c compared) effect(v verdict) (int64, bool) {
	if v.said.HasAmount && !c.said.foreign(v.said) {
		return v.said.Amount, true
	}
	t, there := c.world.byID[v.id]
	if v.state != StateHere || !there || t.AccountID != c.account.ID {
		return 0, false
	}
	return t.Amount.Amount * c.account.InflowSign(), true
}

// flows adds up what comes in and goes out with the new lines, for each currency by itself: first the one of the
// account, and then the others by their codes.
func (c compared) flows(code string) (Flow, []Flow, error) {
	amounts := map[string][]int64{code: nil}
	for _, v := range c.verdicts {
		if v.state == StateNew {
			own := cmp.Or(v.said.Currency, code)
			amounts[own] = append(amounts[own], v.said.Amount)
		}
	}
	var own Flow
	var others []Flow
	for _, currency := range sortedKeys(amounts) {
		in, out, err := statement.Flows(amounts[currency])
		if err != nil {
			return Flow{}, nil, err
		}
		flow := Flow{In: money.New(in, currency), Out: money.New(out, currency)}
		if currency == code {
			own = flow
		} else {
			others = append(others, flow)
		}
	}
	return own, others, nil
}

// amount returns the amount of a line of a finished import. An earlier version kept that of a line in another
// currency than the account with the decimals of the account, and did not say so.
func (in *imported) amount(l line, account domain.Account, units currency.Units) *money.Money {
	done := l.Done
	if done.Amount == nil {
		return nil
	}
	out := money.New(*done.Amount, cmp.Or(done.Foreign, account.Currency))
	if in.Kind != Statement {
		out.Currency = cmp.Or(done.Currency, account.Currency)
	} else if done.Foreign == "" && done.State != StateNew && l.Edit == nil && currency.Valid(done.Currency) && done.Currency != account.Currency {
		minor, err := units.Reread(*done.Amount, account.Currency, done.Currency)
		if err != nil {
			return nil
		}
		out = money.New(minor, done.Currency)
	}
	return &out
}
