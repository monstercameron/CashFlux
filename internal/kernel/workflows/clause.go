// SPDX-License-Identifier: MIT

package workflows

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/formula"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txncontext"
)

// aboutTransaction are the figures of the transaction that starts a workflow.
var aboutTransaction = map[string]ValueKind{
	"txn_amount": Amount, "txn_abs": Amount, "txn_payee_typical": Amount, "txn_vs_typical": Number,
	"txn_payee": Words, "txn_desc": Words, "txn_tags": Words, "txn_account": Words, "txn_category": Words,
}

// vocabulary is what one comparison can be about, by name.
type vocabulary struct {
	figures map[string]Compared
	// idle are the figures that have no meaning with the present method of budgeting. A condition from before
	// may name one, and nobody is offered it.
	idle map[string]bool
	// decimals is how many decimals the main currency has.
	decimals int
	base     string
}

func readVocabulary(r kernel.Reader, now time.Time) (vocabulary, error) {
	out := vocabulary{figures: map[string]Compared{}, idle: map[string]bool{}}
	settings, err := kernel.Settings(r)
	if err != nil {
		return out, err
	}
	out.base, out.decimals = settings.BaseCurrency, settings.TwoDecimals.Decimals(settings.BaseCurrency)
	worked, err := kernelread.Figures(r, figures.MonthOf(now), "")
	if err != nil {
		return out, err
	}
	own, err := kernelread.OwnFigures(r, worked.BuiltIn)
	if err != nil {
		return out, err
	}
	fields, err := kernel.List(r, kernel.CustomFields)
	if err != nil {
		return out, err
	}
	add := func(one Compared, unit figures.Unit) {
		switch unit {
		case figures.Amount:
			one.Kind = Amount
		case figures.Number, figures.Typed:
			one.Kind = Number
		default:
			return // Nobody compares whether something is so, or a month, with a value they type.
		}
		out.figures[one.Name] = one
	}
	for name, about := range worked.BuiltIn {
		one := Compared{Name: name, Code: "studio.figure." + about.Meaning}
		if about.Of != "" {
			one.Args = []any{about.Of}
		}
		add(one, about.Unit)
		out.idle[name] = about.Idle
	}
	for _, figure := range own {
		if unit, err := worked.Unit(figure.Name); err == nil {
			add(Compared{Name: figure.Name, Title: figure.Title}, unit)
		}
	}
	for name, kind := range aboutTransaction {
		one := Compared{Name: name, Code: "workflows.figure." + name, Kind: kind, OfTransaction: true}
		if kind == Amount {
			one.Args = []any{out.base}
		}
		out.figures[name] = one
	}
	for _, field := range txncontext.TransactionFields(fields) {
		one := Compared{Name: txncontext.CustomPrefix + field.Key, Title: field.Label, Kind: Words, OfTransaction: true}
		switch field.Type {
		case customfields.TypeBool:
			continue
		case customfields.TypeNumber:
			one.Kind = Number
		}
		out.figures[one.Name] = one
	}
	return out, nil
}

// list returns the figures by title. One without a meaning is there only when it is named.
func (v vocabulary) list(named string) []Compared {
	out := make([]Compared, 0, len(v.figures))
	titles := make(map[string]string, len(v.figures))
	for name, one := range v.figures {
		if v.idle[name] && name != named {
			continue
		}
		out = append(out, one)
		titles[name] = strings.ToLower(cmp.Or(one.Title, kerneltext.Say(one.Code, one.Args...)))
	}
	slices.SortFunc(out, func(a, b Compared) int {
		return cmp.Or(strings.Compare(titles[a.Name], titles[b.Name]), strings.Compare(a.Name, b.Name))
	})
	return out
}

// split takes a condition apart: into one comparison, or into a formula when it says more than that
// or something a form cannot show.
func (v vocabulary) split(condition string) (*Clause, string) {
	condition = strings.TrimSpace(condition)
	if condition == "" {
		return nil, ""
	}
	root, err := formula.Parse(condition)
	if err != nil {
		return nil, condition
	}
	clause, ok := Clause{}, false
	switch node := root.(type) {
	case formula.Call:
		clause, ok = v.contains(node)
	case formula.Binary:
		clause, ok = v.compares(node)
	}
	if !ok {
		return nil, condition
	}
	return &clause, ""
}

func (v vocabulary) contains(call formula.Call) (Clause, bool) {
	if call.Name != "contains" || len(call.Args) != 2 {
		return Clause{}, false
	}
	name, named := call.Args[0].(formula.Ident)
	text, typed := call.Args[1].(formula.StringLit)
	return Clause{Name: name.Name, Is: Contains, Text: text.Value},
		named && typed && v.figures[name.Name].Kind == Words && strings.TrimSpace(text.Value) != ""
}

func (v vocabulary) compares(node formula.Binary) (Clause, bool) {
	is, ok := map[string]Comparison{">": More, "<": Less, "==": Equal}[node.Op]
	if !ok {
		return Clause{}, false
	}
	if is == Equal {
		if left, ok := lowered(node.L); ok {
			right, ok := lowered(node.R)
			name, named := left.(formula.Ident)
			text, typed := right.(formula.StringLit)
			return Clause{Name: name.Name, Is: Equal, Text: text.Value},
				ok && named && typed && v.figures[name.Name].Kind == Words && strings.TrimSpace(text.Value) != ""
		}
	}
	name, named := node.L.(formula.Ident)
	number, typed := typedNumber(node.R)
	if !named || !typed {
		return Clause{}, false
	}
	clause := Clause{Name: name.Name, Is: is}
	switch v.figures[name.Name].Kind {
	case Amount:
		minor, err := money.ParseMinor(number, v.decimals)
		amount := money.New(minor, v.base)
		clause.Amount = &amount
		return clause, err == nil && !amount.ExceedsMax()
	case Number:
		hundredths, err := money.ParseMinor(number, 2)
		value := int(hundredths)
		clause.Hundredths = &value
		return clause, err == nil && hundredths <= math.MaxInt32 && hundredths >= math.MinInt32
	}
	return Clause{}, false
}

// lowered returns what is put in small letters, so that capitals make no difference.
func lowered(node formula.Node) (formula.Node, bool) {
	call, ok := node.(formula.Call)
	if !ok || call.Name != "lower" || len(call.Args) != 1 {
		return nil, false
	}
	return call.Args[0], true
}

func typedNumber(node formula.Node) (string, bool) {
	sign := ""
	if minus, ok := node.(formula.Unary); ok && minus.Op == "-" {
		sign, node = "-", minus.X
	}
	number, ok := node.(formula.NumberLit)
	return sign + number.Text, ok
}

// condition writes a comparison as a formula and reports what is wrong with it.
func (v vocabulary) condition(c Clause, problems *kernel.Problems) string {
	figure, known := v.figures[c.Name]
	if !known {
		problems.Add("only.name", ProblemUnknown, c.Name)
		return ""
	}
	var number string
	var err error
	switch figure.Kind {
	case Words:
		text := strings.TrimSpace(c.Text)
		switch {
		case text == "" || strings.Contains(text, `"`):
			problems.Add("only.text", ProblemCondition)
		case c.Is == Contains:
			return "contains(" + c.Name + `, "` + text + `")`
		case c.Is == Equal:
			return "lower(" + c.Name + `) == lower("` + text + `")`
		default:
			problems.Add("only.is", ProblemCondition)
		}
		return ""
	case Amount:
		if c.Amount == nil || c.Amount.Currency != v.base || c.Amount.ExceedsMax() {
			problems.Add("only.amount", ProblemCondition)
			return ""
		}
		number, err = money.FormatMinorChecked(c.Amount.Amount, v.decimals)
	default:
		if c.Hundredths == nil {
			problems.Add("only.hundredths", ProblemCondition)
			return ""
		}
		number, err = money.FormatMinorChecked(int64(*c.Hundredths), 2)
	}
	sign := map[Comparison]string{More: " > ", Less: " < ", Equal: " == "}[c.Is]
	if err != nil || sign == "" {
		problems.Add("only.is", ProblemCondition)
		return ""
	}
	return c.Name + sign + number
}

var (
	maxMinorDigits = strconv.FormatInt(money.MaxMinor, 10)
	maxMinorTrim   = strings.TrimRight(maxMinorDigits, "0")
)

// formulaExceedsMax reports whether a condition formula contains a numeric literal whose magnitude
// exceeds money.MaxMinor in the household currency.
func formulaExceedsMax(condition string, decimals int) bool {
	if strings.TrimSpace(condition) == "" {
		return false
	}
	root, err := formula.Parse(condition)
	if err != nil {
		return false
	}
	return nodeExceedsMax(root, decimals)
}

func nodeExceedsMax(node formula.Node, decimals int) bool {
	switch n := node.(type) {
	case formula.NumberLit:
		return decimalExceedsMax(n.Text, decimals)
	case formula.Unary:
		return nodeExceedsMax(n.X, decimals)
	case formula.Binary:
		return nodeExceedsMax(n.L, decimals) || nodeExceedsMax(n.R, decimals)
	case formula.Call:
		for _, arg := range n.Args {
			if nodeExceedsMax(arg, decimals) {
				return true
			}
		}
	}
	return false
}

// decimalExceedsMax reports whether a numeric literal exceeds money.MaxMinor at the given currency
// precision, using exact digit comparison with no floating point.
func decimalExceedsMax(text string, decimals int) bool {
	s := strings.TrimLeft(strings.TrimSpace(text), "+-")
	if s == "" {
		return false
	}
	mantissa, expText := s, ""
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		mantissa, expText = s[:i], s[i+1:]
	}
	intPart, fracPart, _ := strings.Cut(mantissa, ".")
	raw := intPart + fracPart
	first := strings.IndexFunc(raw, func(r rune) bool { return r != '0' })
	if first < 0 {
		return false
	}
	last := strings.LastIndexFunc(raw, func(r rune) bool { return r != '0' })
	digits := raw[first : last+1]
	intDigits := len(intPart) - first
	if expText != "" {
		exp, err := strconv.Atoi(expText)
		if err != nil {
			return !strings.HasPrefix(expText, "-")
		}
		if exp > 100_000 {
			return true
		}
		if exp < -100_000 {
			return false
		}
		intDigits += exp
	}
	minorDigits := intDigits + decimals
	if minorDigits != len(maxMinorDigits) {
		return minorDigits > len(maxMinorDigits)
	}
	return digits > maxMinorTrim
}
