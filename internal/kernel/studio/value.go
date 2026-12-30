// SPDX-License-Identifier: MIT

package studio

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/formula"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// value turns a figure into what a page shows. shown decides for a number; nothing else asks it. The
// error is a *figures.Problem for a value that is a text or too large.
func (m *moment) value(v figures.Value, shown ValueKind) (*Value, error) {
	var err error
	out := &Value{Kind: Number}
	switch v.Unit {
	case figures.Amount:
		out.Kind, out.Money = Amount, money.Zero(m.rates.Base)
		out.Money.Amount, err = v.Minor(m.decimals)
	case figures.YesNo:
		out.Kind, out.Yes = YesNo, v.Yes()
	case figures.Month:
		out.Kind, out.Day = Month, v.FirstDay(time.UTC)
	case figures.Words:
		return nil, &figures.Problem{Reason: figures.Unreadable}
	default:
		if shown == Amount && v.Unit == figures.Typed {
			// Nothing but typed numbers, of which somebody said that they are money.
			return m.value(v.As(figures.Amount), shown)
		}
		if shown.counts() {
			out.Kind = shown
		}
		if out.Kind == InMonths {
			// Months have different lengths, so more than a tenth would promise too much.
			if out.Hundredths, err = v.Minor(1); err == nil {
				out.Hundredths, err = money.Mul(out.Hundredths, 10)
			}
			break
		}
		out.Hundredths, err = v.Hundredths()
	}
	if err != nil {
		return nil, &figures.Problem{Reason: figures.TooLarge}
	}
	return out, nil
}

// counts reports whether a kind says more about a number than that it is one.
func (k ValueKind) counts() bool { return k == Percent || k == InMonths || k == InDays }

// amount turns an amount in the main currency into a figure.
func (m *moment) amount(minor int64) figures.Value { return figures.Money(minor, m.decimals) }

// work works out a formula with the figures of a book.
func work(source string, book figures.Book) (figures.Value, error) {
	read, err := figures.Read(source)
	if err != nil {
		return figures.Value{}, err
	}
	return read.Work(book)
}

// codes are the problems of formulas by their reason.
var codes = map[figures.Reason]string{
	figures.Unreadable: ProblemFormula, figures.Unknown: ProblemUnknown, figures.Mixed: ProblemMixed,
	figures.Zero: ProblemZero, figures.Circle: ProblemCircle, figures.TooLarge: ProblemNoValue, figures.NoValue: ProblemNoValue,
}

// problemOf returns why a formula has no value, as a page shows it, and where in the formula. It is nil
// for an error of another kind.
func problemOf(err error) (*kernel.Problem, int, int) {
	p := figures.ProblemOf(err)
	if p == nil {
		return nil, 0, 0
	}
	out := &kernel.Problem{Field: "formula", Code: codes[p.Reason]}
	if p.Reason == figures.Unknown {
		out.Args = []any{figures.Plain(p.Name)}
	}
	return out, p.Start, p.End
}

// troubleOf returns why a tile or figure shows nothing. An error that is no fault of the formula stays
// an error.
func troubleOf(err error) (*Trouble, error) {
	var gone goneError
	if errors.As(err, &gone) {
		return &Trouble{Kind: GoneRecord}, nil
	}
	var step stepError
	if errors.As(err, &step) {
		return &Trouble{Kind: BadFormula, Problem: &step.problem}, nil
	}
	problem, _, _ := problemOf(err)
	if problem == nil {
		return nil, err
	}
	return troubleFrom(problem), nil
}

// troubleFrom returns the trouble that the problem of a formula is.
func troubleFrom(problem *kernel.Problem) *Trouble {
	if problem.Code == ProblemUnknown {
		return &Trouble{Kind: GoneFigure, Problem: problem}
	}
	return &Trouble{Kind: BadFormula, Problem: problem}
}

// goneError is about an account, category, member or file that was deleted.
type goneError struct{ what, id string }

func (e goneError) Error() string { return "studio: the " + e.what + " " + e.id + " is gone" }

// stepError is a step that cannot be worked out.
type stepError struct{ problem kernel.Problem }

func (e stepError) Error() string { return "studio: a step: " + e.problem.Code }

func badStep(field, code string, args ...any) error {
	return stepError{kernel.Problem{Field: field, Code: code, Args: args}}
}

// shownAs returns how the value of a formula is shown when nobody has said: the way of its figure when
// it is a single one.
func (m *moment) shownAs(source string) ValueKind {
	return cmp.Or(ValueKind(kernelread.ShownAs(m.own, m.builtIn, source)), Number)
}

// label returns what people call a figure. A formula is called by itself.
func (m *moment) label(source string) Label {
	name := strings.TrimSpace(source)
	if own, ok := m.own[name]; ok {
		return Label{Text: own.Title}
	}
	about, ok := m.builtIn[name]
	if !ok {
		return Label{Text: figures.Rename(name, figures.Plain)}
	}
	return builtInLabel(about, "")
}

// builtInLabel returns the copy key of a figure of CashFlux. What it is about is its argument.
func builtInLabel(about figures.About, part string) Label {
	label := Label{Code: "studio.figure." + about.Meaning + part}
	if about.Of != "" {
		label.Args = []any{about.Of}
	}
	return label
}

// parts returns the figures in a formula with their values.
func (m *moment) parts(source string, book figures.Book) []FigurePart {
	read, err := figures.Read(source)
	if err != nil {
		return nil
	}
	var out []FigurePart
	for _, name := range read.Names() {
		part := FigurePart{Name: name, Title: m.label(name)}
		if v, err := book.Value(name); err == nil {
			part.Value, _ = m.value(v, m.shownAs(name))
			part.Missing = v.Missing
		} else if with, ok := book.(*figures.Household); ok {
			part.Missing = with.Lacks(name)
		}
		out = append(out, part)
	}
	return out
}

// names returns the figures a formula names. One that cannot be read names those that can still be
// recognised, so that a figure it uses is not deleted as unused.
func names(source string) []string {
	if read, err := figures.Read(source); err == nil {
		return read.Names()
	}
	tokens, err := formula.Tokenize(source)
	if err != nil {
		return nil
	}
	var out []string
	for i, token := range tokens {
		if token.Kind == formula.TIdent && tokens[i+1].Kind != formula.TLParen && !slices.Contains(out, token.Text) {
			out = append(out, token.Text)
		}
	}
	return out
}
