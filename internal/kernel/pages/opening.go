// SPDX-License-Identifier: MIT

package pages

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// book is every figure a first sentence can name, for the whole household and this month up to today.
type book struct {
	*figures.Household
	own  map[string]kernelread.OwnFigure
	base string
}

// readBook reads what the formulas need, and everything when none are named.
func readBook(r kernel.Reader, now, today time.Time, formulas ...string) (book, error) {
	var records figures.Records
	var flowOnly bool
	var err error
	if len(formulas) > 0 {
		records, flowOnly, err = kernelread.FlowRecords(r, now, formulas...)
	}
	if err == nil && !flowOnly {
		records, err = kernelread.Records(r, now)
	}
	if err != nil {
		return book{}, err
	}
	out := book{own: map[string]kernelread.OwnFigure{}, base: records.Data.Rates.Base}
	if out.Household, err = figures.Of(records, figures.Window{Today: today, From: dateutil.MonthStart(today), To: today}); err != nil {
		return book{}, err
	}
	if flowOnly {
		return out, nil
	}
	own, err := kernelread.OwnFigures(r, out.BuiltIn)
	for _, figure := range own {
		out.own[figure.Name] = figure
	}
	return out, err
}

func formulas(pieces []tiles.Piece) []string {
	var out []string
	for _, piece := range pieces {
		if piece.Formula {
			out = append(out, piece.Text)
		}
	}
	return out
}

// unreadable returns the formulas in a sentence that never have a value that can be shown. One that has
// none today, for example because it divides by zero, is not among them.
func unreadable(r kernel.Reader, now, today time.Time, text string) ([]string, error) {
	found := formulas(tiles.Pieces(text))
	if len(found) == 0 {
		return nil, nil
	}
	book, err := readBook(r, now, today, found...)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, formula := range found {
		if slices.Contains(out, formula) {
			continue
		}
		read, err := figures.Read(formula)
		if err == nil {
			var unit figures.Unit
			if unit, err = read.Unit(book); err == nil && (unit == figures.Words || unit == figures.YesNo) {
				err = &figures.Problem{Reason: figures.Unreadable}
			}
		}
		if err != nil {
			out = append(out, formula)
		}
	}
	return out, nil
}

// opening works out a sentence. It is ready when every figure in it has a value.
func opening(r kernel.Reader, now, today time.Time, text string) (Opening, error) {
	if text == "" {
		return Opening{State: NoOpening}, nil
	}
	pieces := tiles.Pieces(text)
	found := formulas(pieces)
	if len(found) == 0 {
		return Opening{State: Ready, Words: []Words{{Text: text}}}, nil
	}
	book, err := readBook(r, now, today, found...)
	if err != nil {
		return Opening{}, err
	}
	out := Opening{State: Ready}
	for _, piece := range pieces {
		if !piece.Formula {
			out.Words = append(out.Words, Words{Text: piece.Text})
			continue
		}
		value, missing, err := book.value(piece.Text)
		problem := figures.ProblemOf(err)
		switch {
		case problem != nil && problem.Reason == figures.Unknown:
			return Opening{State: Gone}, nil
		case problem != nil:
			out.State = Failed
		case err != nil:
			return Opening{}, err
		}
		out.Words, out.Missing = append(out.Words, Words{Value: value}), append(out.Missing, missing...)
	}
	if out.State == Failed {
		return Opening{State: Failed}, nil
	}
	slices.Sort(out.Missing)
	out.Missing = slices.Compact(out.Missing)
	return out, nil
}

// value works out one formula. The error is a *figures.Problem when it has no value that can be shown.
func (b book) value(source string) (*Value, []string, error) {
	read, err := figures.Read(source)
	if err != nil {
		return nil, nil, err
	}
	v, err := read.Work(b)
	if err != nil {
		return nil, nil, err
	}
	out := &Value{Kind: Number}
	switch v.Unit {
	case figures.Amount:
		out.Kind, out.Money = Amount, money.Zero(b.base)
		out.Money.Amount, err = v.Minor(b.Decimals)
	case figures.Month:
		out.Kind, out.Day = Month, v.FirstDay(time.UTC)
	case figures.Words, figures.YesNo:
		return nil, nil, &figures.Problem{Reason: figures.Unreadable}
	default:
		if kernelread.IsPercent(b.own, b.BuiltIn, source) {
			out.Kind = Percent
		}
		out.Hundredths, err = v.Hundredths()
	}
	if err != nil {
		return nil, nil, &figures.Problem{Reason: figures.TooLarge}
	}
	return out, v.Missing, nil
}
