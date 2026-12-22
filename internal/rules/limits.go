// SPDX-License-Identifier: MIT

package rules

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TextFit says where a rule's text has to stand.
type TextFit uint8

const (
	// AtWord finds the text at the start of a word, in everything the transaction says.
	AtWord TextFit = iota
	// Inside finds it anywhere in the merchant's name. Only older rules do.
	Inside
	// Exactly wants it to be the merchant's whole name.
	Exactly
)

// Flow is the direction of the money a rule wants.
type Flow string

// The directions.
const (
	EitherWay Flow = ""
	GoingOut  Flow = "outflow"
	ComingIn  Flow = "inflow"
)

// Limits is what a rule fits, in the terms a form has fields for.
type Limits struct {
	Text string
	Fit  TextFit
	Flow Flow
	// From and To compare amounts without their sign, and both are included.
	From, To  *money.Money
	AccountID string
	// FirstDay and LastDay are both included. A zero day is no limit.
	FirstDay, LastDay time.Time
	// Kept are the conditions a form has no field for.
	Kept []Kept
}

// Kept is a condition a form has no field for. It is shown in words and stays as it was saved.
type Kept struct {
	// ID tells the conditions of one rule apart.
	ID   string
	Kind KeptKind
	// Text is a text, or the id of an account.
	Text   string
	Amount *money.Money
	raw    RuleCondition
}

// KeptKind says what a kept condition is about.
type KeptKind string

// The kinds of kept conditions.
const (
	KeptText    KeptKind = "text"    // the merchant's name also contains Text
	KeptDetail  KeptKind = "detail"  // the description contains, or is, Text
	KeptName    KeptKind = "name"    // the merchant's name is Text
	KeptUnlike  KeptKind = "unlike"  // the amount is not Amount
	KeptAbove   KeptKind = "above"   // the signed amount is above Amount
	KeptBelow   KeptKind = "below"   // the signed amount is below Amount
	KeptOther   KeptKind = "other"   // the account is not the one in Text
	KeptUnknown KeptKind = "unknown" // it cannot be read, or contradicts another: the rule never fits
)

// Readable reports whether every limit can be read. A rule with one that cannot never fits.
func (l Limits) Readable() bool {
	return !l.keeps(KeptUnknown)
}

// Limits reads what the rule fits. An amount limit without a currency is one in currency.
func (r Rule) Limits(currency string) Limits {
	r = inCurrency(r, currency)
	if len(r.Conditions) == 0 {
		return Limits{Text: strings.TrimSpace(r.Match)}
	}
	var out Limits
	text := textCondition(r.Conditions)
	for i, c := range r.Conditions {
		if i == text {
			out.Text, out.Fit = strings.TrimSpace(c.Value), fitOf(c)
		} else if !out.take(c) {
			out.Kept = append(out.Kept, c.kept())
		}
	}
	return out
}

// textCondition returns the condition that is the rule's main text, or -1.
func textCondition(conditions []RuleCondition) int {
	is := func(fields ...ConditionField) int {
		return slices.IndexFunc(conditions, func(c RuleCondition) bool {
			known := c.Op == ConditionOpWord || c.Field == ConditionFieldPayee && (c.Op == ConditionOpContains || c.Op == ConditionOpEquals)
			return slices.Contains(fields, c.Field) && known && strings.TrimSpace(c.Value) != ""
		})
	}
	if i := is(ConditionFieldText); i >= 0 {
		return i
	}
	return is(ConditionFieldPayee)
}

func fitOf(c RuleCondition) TextFit {
	switch c.Op {
	case ConditionOpContains:
		return Inside
	case ConditionOpEquals:
		return Exactly
	default:
		return AtWord
	}
}

// take narrows the limits by a condition, and reports false when they have no field for it.
func (l *Limits) take(c RuleCondition) bool {
	value := strings.TrimSpace(c.Value)
	switch c.Field {
	case ConditionFieldFlow:
		flow := Flow(strings.ToLower(value))
		if c.Op != ConditionOpEquals || flow != GoingOut && flow != ComingIn || l.Flow != EitherWay && l.Flow != flow {
			return false
		}
		l.Flow = flow
		return true
	case ConditionFieldAccount:
		if c.Op != ConditionOpIs || value == "" || l.AccountID != "" && l.AccountID != value {
			return false
		}
		l.AccountID = value
		return true
	case ConditionFieldDate:
		first, last, ok := days(c.Op, value)
		if !ok {
			return false
		}
		if !first.IsZero() && first.After(l.FirstDay) {
			l.FirstDay = first
		}
		if !last.IsZero() && (l.LastDay.IsZero() || last.Before(l.LastDay)) {
			l.LastDay = last
		}
		return true
	case ConditionFieldAmount:
		return l.takeAmount(c)
	case ConditionFieldLegacySignedAmount:
		return c.Op == ConditionOpEq && l.takeSigned(c)
	default:
		return false
	}
}

// takeSigned takes a signed amount as a direction and an amount.
func (l *Limits) takeSigned(c RuleCondition) bool {
	value, err := strconv.ParseInt(strings.TrimSpace(c.Value), 10, 64)
	if err != nil {
		return false
	}
	next := *l
	c.Field = ConditionFieldAmount
	if value != 0 {
		flow := ComingIn
		if value < 0 {
			flow = GoingOut
		}
		if !next.take(RuleCondition{Field: ConditionFieldFlow, Op: ConditionOpEquals, Value: string(flow)}) {
			return false
		}
	}
	if !next.takeAmount(c) {
		return false
	}
	*l = next
	return true
}

func (l *Limits) takeAmount(c RuleCondition) bool {
	value, err := strconv.ParseInt(strings.TrimSpace(c.Value), 10, 64)
	if err != nil || c.Currency == "" {
		return false
	}
	value = amountMagnitude(value)
	from, to := int64(-1), int64(-1)
	switch c.Op {
	case ConditionOpEq:
		from, to = value, value
	case ConditionOpGte:
		from = value
	case ConditionOpLte:
		to = value
	case ConditionOpGt:
		if value == math.MaxInt64 {
			return false
		}
		from = value + 1
	case ConditionOpLt:
		if value == 0 {
			return false
		}
		to = value - 1
	default:
		return false
	}
	currency := money.Zero(c.Currency).Currency
	for _, bound := range []*money.Money{l.From, l.To} {
		if bound != nil && bound.Currency != currency {
			return false
		}
	}
	if from >= 0 && (l.From == nil || from > l.From.Amount) {
		l.From = &money.Money{Amount: from, Currency: currency}
	}
	if to >= 0 && (l.To == nil || to < l.To.Amount) {
		l.To = &money.Money{Amount: to, Currency: currency}
	}
	return true
}

// days returns the first and the last day a date condition allows; a zero one is no limit.
func days(op ConditionOp, value string) (first, last time.Time, ok bool) {
	if op == ConditionOpInMonth {
		year, month, ok := yearMonth(value)
		if !ok {
			return first, last, false
		}
		first = time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
		return first, first.AddDate(0, 1, -1), true
	}
	day, err := time.Parse(dateutil.Layout, value)
	if err != nil {
		return first, last, false
	}
	switch op {
	case ConditionOpOn:
		return day, day, true
	case ConditionOpBefore:
		return first, day.AddDate(0, 0, -1), true
	case ConditionOpAfter:
		return day.AddDate(0, 0, 1), last, true
	default:
		return first, last, false
	}
}

// yearMonth reads a month written as "2026-05".
func yearMonth(value string) (int, time.Month, bool) {
	before, after, found := strings.Cut(value, "-")
	year, errYear := strconv.Atoi(before)
	month, errMonth := strconv.Atoi(after)
	if !found || errYear != nil || errMonth != nil || month < 1 || month > 12 {
		return 0, 0, false
	}
	return year, time.Month(month), true
}

// kept puts a condition without a field into words.
func (c RuleCondition) kept() Kept {
	value := strings.TrimSpace(c.Value)
	out := Kept{ID: c.id(), Kind: KeptUnknown, Text: value, raw: c}
	text := c.Op == ConditionOpContains && value != "" || c.Op == ConditionOpEquals
	switch {
	case c.Field == ConditionFieldPayee && text && c.Op == ConditionOpEquals:
		out.Kind = KeptName
	case c.Field == ConditionFieldPayee && text, c.Field == ConditionFieldText && c.Op == ConditionOpWord && value != "":
		out.Kind = KeptText
	case c.Field == ConditionFieldDescription && text:
		out.Kind = KeptDetail
	case c.Field == ConditionFieldAccount && c.Op == ConditionOpIsNot:
		out.Kind = KeptOther
	case c.Field == ConditionFieldAmount || c.Field == ConditionFieldLegacySignedAmount:
		out.Text = ""
		out.Kind, out.Amount = c.keptAmount()
		if out.Kind == KeptUnknown {
			out.Text = value
		}
	}
	return out
}

func (c RuleCondition) keptAmount() (KeptKind, *money.Money) {
	value, err := strconv.ParseInt(strings.TrimSpace(c.Value), 10, 64)
	if err != nil || c.Currency == "" {
		return KeptUnknown, nil
	}
	signed := c.Field == ConditionFieldLegacySignedAmount
	kind := KeptUnknown
	switch {
	case c.Op == ConditionOpNeq:
		kind = KeptUnlike
		if !signed {
			value = amountMagnitude(value)
		}
	case !signed:
	case c.Op == ConditionOpGt:
		kind = KeptAbove
	case c.Op == ConditionOpLt:
		kind = KeptBelow
	case c.Op == ConditionOpGte && value > math.MinInt64:
		kind, value = KeptAbove, value-1
	case c.Op == ConditionOpLte && value < math.MaxInt64:
		kind, value = KeptBelow, value+1
	}
	if kind == KeptUnknown {
		return kind, nil
	}
	return kind, &money.Money{Amount: value, Currency: money.Zero(c.Currency).Currency}
}

func (c RuleCondition) id() string {
	return strings.Join([]string{string(c.Field), string(c.Op), strings.TrimSpace(c.Value), c.Currency}, "|")
}

// WithLimits returns the rule fitting exactly what the limits say.
func (r Rule) WithLimits(l Limits) Rule {
	r.Match, r.Conditions = l.Text, l.conditions()
	if len(r.Conditions) == 1 && r.Conditions[0].Field == ConditionFieldText {
		r.Conditions = nil // the text alone, as it has always been saved
	}
	return r
}

func (l Limits) conditions() []RuleCondition {
	var out []RuleCondition
	add := func(field ConditionField, op ConditionOp, value, currency string) {
		out = append(out, RuleCondition{Field: field, Op: op, Value: value, Currency: currency})
	}
	if l.Text != "" {
		switch l.Fit {
		case Inside:
			add(ConditionFieldPayee, ConditionOpContains, l.Text, "")
		case Exactly:
			add(ConditionFieldPayee, ConditionOpEquals, l.Text, "")
		default:
			add(ConditionFieldText, ConditionOpWord, l.Text, "")
		}
	}
	if l.Flow != EitherWay {
		add(ConditionFieldFlow, ConditionOpEquals, string(l.Flow), "")
	}
	if l.From != nil {
		add(ConditionFieldAmount, ConditionOpGte, strconv.FormatInt(l.From.Amount, 10), l.From.Currency)
	}
	if l.To != nil {
		add(ConditionFieldAmount, ConditionOpLte, strconv.FormatInt(l.To.Amount, 10), l.To.Currency)
	}
	if l.AccountID != "" {
		add(ConditionFieldAccount, ConditionOpIs, l.AccountID, "")
	}
	if !l.FirstDay.IsZero() {
		add(ConditionFieldDate, ConditionOpAfter, dateutil.FormatDate(l.FirstDay.AddDate(0, 0, -1)), "")
	}
	if !l.LastDay.IsZero() {
		add(ConditionFieldDate, ConditionOpBefore, dateutil.FormatDate(l.LastDay.AddDate(0, 0, 1)), "")
	}
	for _, k := range l.Kept {
		out = append(out, k.raw)
	}
	return out
}
