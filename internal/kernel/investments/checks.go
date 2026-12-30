// SPDX-License-Identifier: MIT

package investments

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

func sharesOf(stored float64) (Decimal, error) { // float: how the dataset stores a number of shares
	shares, err := quantity.FromFloat(stored)
	return Decimal(shares), err
}

func minor(amount *money.Money) *int64 {
	if amount == nil {
		return nil
	}
	out := amount.Amount
	return &out
}

func sameAmount(a, b *int64) bool { return a == b || a != nil && b != nil && *a == *b }

func samePrice(a, b *Price) bool { return a == b || a != nil && b != nil && *a == *b }

func problem(field, code string, args ...any) error {
	return &kernel.InvalidError{Problems: []kernel.Problem{{Field: field, Code: code, Args: args}}}
}

func exists[T any](c kernel.Collection[T], id string) error {
	return fmt.Errorf("%w (%s %q)", kernel.ErrExists, c.Table(), id)
}

// checks collects what is wrong with what somebody typed.
type checks struct {
	kernel.Problems
	today time.Time
}

// day refuses a day that is missing or after today.
func (c *checks) day(field string, day time.Time) {
	switch {
	case day.IsZero():
		c.Add(field, ProblemMissing)
	case dayOf(day).After(c.today):
		c.Add(field, ProblemFuture)
	default:
		c.CheckDay(field, day)
	}
}

func (c *checks) shares(shares Decimal) {
	if shares <= 0 {
		c.Add("shares", ProblemPositive)
	}
}

// amount refuses an amount in another currency than that of the account, and one below zero.
func (c *checks) amount(field string, amount money.Money, code string) bool {
	switch {
	case amount.Currency != code:
		c.Add(field, ProblemCurrency, code)
	case amount.IsNegative():
		c.Add(field, ProblemNegative)
	case amount.ExceedsMax():
		c.Add(field, ProblemRange)
	default:
		return true
	}
	return false
}

func (c *checks) price(price Price, code string) {
	switch {
	case price.Currency != code:
		c.Add("price", ProblemCurrency, code)
	case price.Units < 0:
		c.Add("price", ProblemNegative)
	}
}

// newer refuses a day before that of the price on record.
func (c *checks) newer(day time.Time, quote Quote) {
	if quote.Price != nil && !day.IsZero() && dayOf(day).Before(quote.Priced) {
		c.Add("day", ProblemOlder, quote.Priced)
	}
}

func (c *checks) details(d Details) {
	if strings.TrimSpace(d.Name) == "" && strings.TrimSpace(d.Ticker) == "" {
		c.Add("name", ProblemName)
	}
	if d.Class != Unsorted && !slices.Contains(Classes(), d.Class) {
		c.Add("class", ProblemRange)
	}
	switch {
	case d.Fee == nil:
	case *d.Fee < 0:
		c.Add("fee", ProblemNegative)
	case *d.Fee > Decimal(100*quantity.One):
		c.Add("fee", ProblemRange)
	}
}

// fill puts the details into a holding. The fee is part of its position.
func (d Details) fill(h *held) {
	h.Name, h.Ticker = strings.TrimSpace(d.Name), strings.TrimSpace(d.Ticker)
	h.Sector, h.Region = strings.TrimSpace(d.Industry), strings.TrimSpace(d.Region)
	h.setOption(d.Option, d.Expires)
	h.setClass(d.Class)
	h.Position.Fee = nil
	if d.Fee != nil {
		fee := quantity.Decimal(*d.Fee)
		h.Position.Fee = &fee
	}
}

// written returns the holding as it is stored, after making sure that everything the pages say about
// it can be worked out: what is too large to be kept is too large to be entered.
func (h held) written() (domain.Holding, error) {
	stored, err := h.Write(h.Holding)
	if err == nil {
		var check held
		if check, err = newHeld(stored, h.account, h.Units); err == nil {
			if check.Cost != nil && money.New(*check.Cost, check.Position.Currency).ExceedsMax() {
				return stored, problem("paid", ProblemRange)
			}
			if check.value != nil && check.value.ExceedsMax() {
				return stored, problem("shares", ProblemRange)
			}
		}
	}
	return stored, tooLarge(err)
}

// tooLarge turns a number that does not fit into a problem with the number of shares, which is what
// makes them large. Other errors stay.
func tooLarge(err error) error {
	if errors.Is(err, quantity.ErrRange) || errors.Is(err, money.ErrOverflow) {
		return problem("shares", ProblemRange)
	}
	return err
}

// refused turns what the pure rules refuse into problems a form can show.
func (h held) refused(err error, day time.Time) error {
	switch {
	case errors.Is(err, holdings.ErrFewer), errors.Is(err, holdings.ErrDiffer):
		return problem("shares", ProblemPurchases, Decimal(h.Bought))
	case errors.Is(err, holdings.ErrLess):
		spent := money.Zero(h.Position.Currency)
		for _, purchase := range h.Purchases {
			if purchase.Known {
				spent.Amount += purchase.Cost // their sum fits, or the holding could not have been read
			}
		}
		return problem("paid", ProblemPurchases, spent)
	case errors.Is(err, holdings.ErrTooMany):
		return problem("shares", ProblemTooMany, Decimal(h.Available(day)))
	case errors.Is(err, holdings.ErrNothing):
		return problem("shares", ProblemLast)
	}
	return tooLarge(err)
}
