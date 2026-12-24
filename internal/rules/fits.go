// SPDX-License-Identifier: MIT

package rules

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeeclean"
)

// Facts are what a rule looks at in one transaction.
type Facts struct {
	// Payee is the merchant as the bank wrote it, Shown the name the household sees for it.
	Payee, Shown string
	// Clean is what CleanPayee makes of Payee. It is worked out when empty; a caller that asks
	// about many transactions of the same merchants keeps it.
	Clean string
	Desc  string
	// Amount is negative when money goes out.
	Amount    money.Money
	AccountID string
	Day       time.Time
}

// look is a transaction prepared once for being compared with many rules.
type look struct {
	Facts
	text string // everything a rule's text may be found in, in lower case
}

// CleanPayee returns a merchant's name without what a payment processor adds to it.
func CleanPayee(payee string) string { return payeeclean.Suggest(payee) }

func newLook(f Facts) look {
	if f.Clean == "" {
		f.Clean = CleanPayee(f.Payee)
	}
	l := look{Facts: f}
	l.read()
	return l
}

// describe returns the same transaction with another description.
func (l look) describe(desc string) look {
	l.Desc = desc
	l.read()
	return l
}

func (l *look) read() {
	var b strings.Builder
	b.Grow(len(l.Payee) + len(l.Shown) + len(l.Desc) + len(l.Clean) + 3)
	b.WriteString(l.Payee)
	if l.Shown != "" && l.Shown != l.Payee {
		b.WriteByte(' ')
		b.WriteString(l.Shown)
	}
	if l.Desc != "" && l.Desc != l.Payee && l.Desc != l.Shown {
		b.WriteByte(' ')
		b.WriteString(l.Desc)
	}
	if l.Clean != "" && l.Clean != l.Payee && l.Clean != l.Shown && l.Clean != l.Desc {
		b.WriteByte(' ')
		b.WriteString(l.Clean)
	}
	l.text = strings.ToLower(b.String())
}

// Fits reports whether the rule fits a transaction: its text is found and every limit holds. A
// limit that cannot be read never holds. An amount limit without a currency is one in currency.
//
// A rule that renames also fits a transaction that already carries the name it gives. Otherwise
// it would stop fitting what it has filed itself.
func (r Rule) Fits(f Facts, currency string) bool {
	return inCurrency(r, currency).fits(newLook(f))
}

func (r Rule) fits(l look) bool {
	if len(r.Conditions) == 0 {
		return r.fitsPattern(l, strings.ToLower(strings.TrimSpace(r.Match)))
	}
	return r.fitsPattern(l, "")
}

func (r Rule) fitsPattern(l look, pattern string) bool {
	if len(r.Conditions) == 0 {
		return startsWord(l.text, pattern) || r.named(l) && pattern != ""
	}
	for _, c := range r.Conditions {
		if !c.fits(l) && !(c.readsDescription() && r.named(l)) {
			return false
		}
	}
	return true
}

// named reports whether the transaction carries the name this rule gives.
func (r Rule) named(l look) bool { return r.RenameDesc != "" && l.Desc == r.RenameDesc }

// readsDescription reports whether the condition is about the description, and can be read.
func (c RuleCondition) readsDescription() bool {
	switch c.Field {
	case ConditionFieldText:
		return c.Op == ConditionOpWord && strings.TrimSpace(c.Value) != ""
	case ConditionFieldDescription:
		return c.Op == ConditionOpEquals || c.Op == ConditionOpContains && strings.TrimSpace(c.Value) != ""
	default:
		return false
	}
}

func (c RuleCondition) fits(l look) bool {
	switch c.Field {
	case ConditionFieldText:
		return c.Op == ConditionOpWord && startsWord(l.text, strings.ToLower(strings.TrimSpace(c.Value)))
	case ConditionFieldPayee:
		return matchText(l.Payee, c.Op, c.Value) || l.Shown != "" && matchText(l.Shown, c.Op, c.Value) ||
			l.Clean != "" && matchText(l.Clean, c.Op, c.Value)
	case ConditionFieldDescription:
		return matchText(l.Desc, c.Op, c.Value)
	case ConditionFieldAmount, ConditionFieldLegacySignedAmount:
		if c.Currency == "" || !strings.EqualFold(strings.TrimSpace(c.Currency), strings.TrimSpace(l.Amount.Currency)) {
			return false
		}
		if c.Field == ConditionFieldAmount {
			return matchAmount(amountMagnitude(l.Amount.Amount), c.Op, c.Value)
		}
		return matchSignedAmount(l.Amount.Amount, c.Op, c.Value)
	case ConditionFieldFlow:
		return matchFlow(l.Amount.Amount, c.Op, c.Value)
	case ConditionFieldAccount:
		return matchAccount(l.AccountID, c.Op, c.Value)
	case ConditionFieldDate:
		return matchDate(l.Day.UTC(), c.Op, c.Value)
	default:
		return false
	}
}

// inCurrency returns the rule with a currency on every amount limit. Limits saved before they had
// one were always shown in the household's currency, so that is what they mean.
func inCurrency(r Rule, currency string) Rule {
	for i, c := range r.Conditions {
		if c.Currency != "" || c.Field != ConditionFieldAmount && c.Field != ConditionFieldLegacySignedAmount {
			continue
		}
		conditions := append([]RuleCondition(nil), r.Conditions...)
		for j := i; j < len(conditions); j++ {
			if conditions[j].Currency == "" {
				conditions[j].Currency = currency
			}
		}
		r.Conditions = conditions
		break
	}
	return r
}

// startsWord reports whether pattern is found in text at the start of a word. Both are in lower
// case. A pattern that starts with a digit, a sign or a letter of a script written without spaces
// is found anywhere.
func startsWord(text, pattern string) bool {
	if pattern == "" {
		return false
	}
	first, _ := utf8.DecodeRuneInString(pattern)
	anywhere := !unicode.IsLetter(first) || unspaced(first)
	for from := 0; ; {
		at := strings.Index(text[from:], pattern)
		if at < 0 {
			return false
		}
		at += from
		before, size := utf8.DecodeLastRuneInString(text[:at])
		if anywhere || size == 0 || !isRuleWordRune(before) {
			return true
		}
		from = at + 1
	}
}

func unspaced(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai)
}
