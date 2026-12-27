// SPDX-License-Identifier: MIT

// Package counted decides what a transaction counts as: spending, income, money moved between the
// household's own accounts, or nothing. Every page that adds transactions up asks it, so that the
// same figure is the same everywhere (#554).
//
// The rules:
//   - A transfer is neither spending nor income.
//   - A transaction that is left out of reports counts as nothing, and so does a balance correction:
//     it says what an account holds, not that money was spent or came in.
//   - Money back that is linked to its purchase is taken off the purchase, on the day of the
//     purchase. It is no income.
//   - Money back without a linked purchase (Transaction.MoneyBack) lowers spending in its category
//     on its own day instead of counting as income. Once linked to a purchase, the linked-refund
//     rule applies and it is never counted twice.
//   - A split counts by its lines. With a question about a category or a person only the lines that
//     fit count.
//   - A payment in another currency is converted and rounded once. Its lines share the converted
//     amount, so that they always add up to it.
package counted

import (
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// Kind is what a transaction counts as.
type Kind int

// The kinds.
const (
	Nothing Kind = iota // left out of reports, or a balance correction
	Spent
	Income
	Moved
)

// Entry is what one transaction counts for.
type Entry struct {
	Kind Kind
	// Own is the amount in the currency of the transaction, after money back: negative for money out.
	Own money.Money
	// Value is the same in the household's currency. NoRate is set instead when there is no exchange
	// rate for it.
	Value  money.Money
	NoRate bool
	// Lines are the lines of a split, or one line for the whole transaction. They add up to Own and
	// to Value.
	Lines []Line
}

// Line is a part of a transaction that has a category of its own.
type Line struct {
	CategoryID string
	Split      domain.CategorySplit // empty when the transaction is not split
	Own        money.Money
	Value      money.Money
}

// Counter counts transactions of one household.
type Counter struct {
	rates currency.Rates
	base  string
	// toBase holds the precomputed minor-unit rate to base for each valid normalized foreign currency.
	toBase map[string]money.Rate
	// back is what refunds take off a purchase, and off the refund itself.
	back map[string]money.Money
}

// New returns a Counter. It needs all transactions and links, also those outside the period that is
// asked about: a refund in March belongs to a purchase in February. Amounts are converted to
// rates.Base. Call NewAsOf when a household's today is known so future-dated linked refunds do not
// lower purchases before their own day.
func New(all []domain.Transaction, links []domain.TxnLink, rates currency.Rates) Counter {
	return NewAsOf(all, links, rates, time.Time{})
}

// NewAsOf returns a Counter as of a calendar day. Linked refunds dated after today do not lower
// their purchase until the refund's own day, and refunds left out of reports never lower anything.
func NewAsOf(all []domain.Transaction, links []domain.TxnLink, rates currency.Rates, today time.Time) Counter {
	var linked map[string]bool
	for _, link := range links {
		if link.Kind == domain.TxnLinkRefundPair {
			if linked == nil {
				linked = make(map[string]bool)
			}
			for _, id := range link.TxnIDs {
				linked[id] = true
			}
		}
	}
	var back map[string]money.Money
	if len(linked) > 0 {
		var rows []domain.Transaction
		for _, t := range all {
			if linked[t.ID] {
				rows = append(rows, t)
			}
		}
		back = txnlinks.NetAdjustmentsAsOf(rows, links, today)
	}
	base := strings.ToUpper(strings.TrimSpace(rates.Base))
	var toBase map[string]money.Rate
	if len(rates.Rates) > 0 {
		baseWhole := rates.TwoDecimals.Whole(base)
		for code, rate := range rates.Rates {
			if code == "" || code == base || rate.Sign() <= 0 || code != strings.ToUpper(strings.TrimSpace(code)) {
				continue
			}
			eff := rate
			if codeWhole := rates.TwoDecimals.Whole(code); codeWhole != baseWhole {
				units, err := money.NewRate(baseWhole, codeWhole)
				if err != nil {
					continue
				}
				eff = rate.Mul(units)
			}
			if toBase == nil {
				toBase = make(map[string]money.Rate, len(rates.Rates))
			}
			toBase[code] = eff
		}
	}
	return Counter{rates: rates, base: base, toBase: toBase, back: back}
}

// Clone returns a copy whose internal maps are detached from the receiver.
func (c Counter) Clone() Counter {
	return Counter{rates: c.rates, base: c.base, toBase: maps.Clone(c.toBase), back: maps.Clone(c.back)}
}

// Back returns how much of a purchase came back, or how much of a refund belongs to a purchase.
func (c Counter) Back(transactionID string) (money.Money, bool) {
	amount, ok := c.back[transactionID]
	return amount.Abs(), ok
}

// Count returns what a transaction counts for. The error is an amount too large to work with.
func (c Counter) Count(t domain.Transaction) (Entry, error) {
	if len(c.back) == 0 && len(t.Splits) == 0 && t.Amount.Currency == c.base && c.base != "" {
		return Entry{
			Kind:  c.kindOf(t),
			Own:   t.Amount,
			Value: t.Amount,
			Lines: []Line{{CategoryID: t.CategoryID, Own: t.Amount, Value: t.Amount}},
		}, nil
	}
	return c.countSlow(t)
}

func (c Counter) countSlow(t domain.Transaction) (Entry, error) {
	entry := Entry{Kind: c.kindOf(t), Own: t.Amount}
	lines := t.Splits
	if back, ok := c.back[t.ID]; ok {
		own, err := t.Amount.Add(back)
		if err != nil {
			return Entry{}, fmt.Errorf("counted: money back on %s: %w", t.ID, err)
		}
		entry.Own = own
		if t.HasSplits() {
			lines = txnlinks.ScaleSplits(lines, t.Amount.Amount, own.Amount)
		}
	}
	if !t.HasSplits() || !domain.SplitsReconcile(entry.Own, lines) {
		value, err := c.convert(entry.Own)
		if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
			entry.Lines = []Line{{CategoryID: t.CategoryID, Own: entry.Own}}
			entry.NoRate = true
			return entry, nil
		}
		if err != nil {
			return Entry{}, fmt.Errorf("counted: convert %s: %w", t.ID, err)
		}
		entry.Value = value
		entry.Lines = []Line{{CategoryID: t.CategoryID, Own: entry.Own, Value: value}}
		return entry, nil
	}
	return c.countSplits(t, entry, lines)
}

func (c Counter) countSplits(t domain.Transaction, entry Entry, lines []domain.CategorySplit) (Entry, error) {
	entry.Lines = make([]Line, len(lines))
	var total, before money.Money
	entry.Value = money.Zero(c.rates.Base)
	for i, line := range lines {
		own := money.New(line.Amount.Amount, entry.Own.Currency)
		entry.Lines[i] = Line{CategoryID: line.CategoryID, Split: t.Splits[i], Own: own}
		if i == 0 {
			total = own
		} else {
			var err error
			if total, err = total.Add(own); err != nil {
				return Entry{}, fmt.Errorf("counted: convert %s: %w", t.ID, err)
			}
		}
		now, err := c.convert(total)
		if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
			for j := i + 1; j < len(lines); j++ {
				jOwn := money.New(lines[j].Amount.Amount, entry.Own.Currency)
				entry.Lines[j] = Line{CategoryID: lines[j].CategoryID, Split: t.Splits[j], Own: jOwn}
			}
			for j := range i {
				entry.Lines[j].Value = money.Money{}
			}
			entry.Value = money.Money{}
			entry.NoRate = true
			return entry, nil
		}
		if err != nil {
			return Entry{}, fmt.Errorf("counted: convert %s: %w", t.ID, err)
		}
		share := now
		if i > 0 {
			if share, err = now.Sub(before); err != nil {
				return Entry{}, fmt.Errorf("counted: convert %s: %w", t.ID, err)
			}
		}
		entry.Lines[i].Value = share
		if entry.Value, err = entry.Value.Add(share); err != nil {
			return Entry{}, fmt.Errorf("counted: add up %s: %w", t.ID, err)
		}
		before = now
	}
	return entry, nil
}

func (c Counter) convert(m money.Money) (money.Money, error) {
	if m.Currency == c.base && c.base != "" {
		return m, nil
	}
	if rate, ok := c.toBase[m.Currency]; ok {
		if amount, err := rate.Of(m.Amount, money.RoundHalfAwayFromZero); err == nil {
			return money.New(amount, c.base), nil
		}
	}
	return c.rates.Convert(m, c.rates.Base)
}

func (c Counter) kindOf(t domain.Transaction) Kind {
	switch {
	case !t.CountsInReports() || t.IsBalanceCheckpoint():
		return Nothing
	case t.IsTransfer():
		return Moved
	case t.Amount.IsNegative():
		return Spent
	case t.IsMoneyBack() && !c.back[t.ID].IsNegative():
		return Spent
	default:
		return Income
	}
}

// IsPayment reports whether an entry is an outgoing payment rather than unlinked money back or
// a fully refunded purchase. Unlinked money back is negative spending (Kind == Spent with a
// positive Own amount) and is not a payment.
func (e Entry) IsPayment() bool {
	return e.Kind == Spent && e.Own.IsNegative()
}

// Of returns the part of an entry whose lines fit. It reports false when none does. A transaction
// that is not split has one line, whose Split is empty.
func (e Entry) Of(fits func(Line) bool) (Entry, bool, error) {
	if len(e.Lines) == 1 {
		line := e.Lines[0]
		if !fits(line) {
			return Entry{Kind: e.Kind, Own: money.Zero(e.Own.Currency), Value: money.Zero(e.Value.Currency), NoRate: e.NoRate}, false, nil
		}
		if line.Own == e.Own && ((e.NoRate && e.Value.IsZero()) || (!e.NoRate && line.Value == e.Value)) {
			return e, true, nil
		}
	}
	part := e
	part.Lines = nil
	part.Own, part.Value = money.Zero(e.Own.Currency), money.Zero(e.Value.Currency)
	var err error
	for _, line := range e.Lines {
		if !fits(line) {
			continue
		}
		if part.Lines == nil {
			part.Lines = make([]Line, 0, len(e.Lines))
		}
		part.Lines = append(part.Lines, line)
		if part.Own, err = part.Own.Add(line.Own); err != nil {
			return Entry{}, false, fmt.Errorf("counted: add up lines: %w", err)
		}
		if e.NoRate {
			continue
		}
		if part.Value, err = part.Value.Add(line.Value); err != nil {
			return Entry{}, false, fmt.Errorf("counted: add up converted lines: %w", err)
		}
	}
	return part, len(part.Lines) > 0, nil
}

// shares converts the parts of an amount so that they add up to the converted amount: each gets what
// the converted running total gains by it. Proved in formal/lean/CashFlux/Counted.lean.
func shares(parts []money.Money, convert func(money.Money) (money.Money, error)) ([]money.Money, error) {
	out := make([]money.Money, 0, len(parts))
	var total, before money.Money
	for i, part := range parts {
		if i == 0 {
			total = part
		} else {
			var err error
			if total, err = total.Add(part); err != nil {
				return nil, err
			}
		}
		now, err := convert(total)
		if err != nil {
			return nil, err
		}
		share := now
		if i > 0 {
			if share, err = now.Sub(before); err != nil {
				return nil, err
			}
		}
		out, before = append(out, share), now
	}
	return out, nil
}
