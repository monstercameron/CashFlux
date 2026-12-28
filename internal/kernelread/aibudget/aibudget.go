// SPDX-License-Identifier: MIT

// Package aibudget keeps the monthly limit for AI: what was spent, what the requests on their way can still
// cost, and whether another one fits. Every part of the kernel that asks an AI service reads and books here,
// so that two of them cannot both have the last of the limit. All amounts are in billionths of a dollar, see
// package aicost.
package aibudget

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/aicost"
	"github.com/monstercameron/CashFlux/internal/aispend"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	// OpenFor is after what time a request whose answer never came is booked at its most.
	OpenFor = 15 * time.Minute
	// months is how long the record of costs goes back.
	months = 12
	// keyOpen and an id name a request that is on its way. Each has a value of its own, so that two
	// devices do not overwrite each other's.
	keyOpen = "cashflux:ai-open:"
)

// ErrBooked is of a request that is not on its way any more: it was given up on and booked at its most, or
// what it belonged to is gone.
var ErrBooked = errors.New("aibudget: the request was booked already")

// Verdict says whether a request can be made.
type Verdict string

// The verdicts.
const (
	Fits    Verdict = "fits"
	Reached Verdict = "reached" // nothing is left of the limit
	NoPrice Verdict = "noPrice" // there is a limit, and nobody knows what the model costs
	TooMuch Verdict = "tooMuch" // it can cost more than what is left
)

// Refusal is the error of Begin for a request that cannot be made. Spending is what it was measured against.
type Refusal struct {
	Verdict  Verdict
	Spending Spending
}

func (r *Refusal) Error() string { return "aibudget: the request can't be made: " + string(r.Verdict) }

// Spending is what AI cost this month, and what may still be spent.
type Spending struct {
	// Booked is what was spent. Open is kept free for the requests on their way.
	Booked, Open int64
	// Unknown is how many booked calls this month had no known price.
	Unknown int
	// Limit is nil without one.
	Limit *int64
}

// Request is a request that is about to be made.
type Request struct {
	// ID is a new one for every request.
	ID string
	// Feature is what asks, as the record of costs calls it.
	Feature string
	// AtMost is the most it can cost. It counts only when Priced is true.
	AtMost int64
	Priced bool
}

// Outcome is what became of a request.
type Outcome struct {
	// Reached is false when the service never worked on it, so that it cost nothing.
	Reached bool
	// Tokens is zero when the service did not count. The most is booked then, and not Cost.
	Tokens, Cost int64
	// PriceUnknown records that the price turned out to be unknown (for example, the model changed
	// before sending or the service gave a total without input/output split).
	PriceUnknown bool
}

// open is a request on its way, as it is stored.
type open struct {
	Feature string    `json:"feature"`
	At      time.Time `json:"at"`
	AtMost  int64     `json:"atMost,omitempty"`
	Priced  bool      `json:"priced,omitempty"`
}

// Billionths reads an amount of the record. Prices have fewer than nine places, so the nearest billionth is
// what was booked.
func Billionths(dollars float64) (int64, error) { // float: the record keeps dollars as a number
	rate, err := money.RateOf(dollars)
	if err != nil {
		return 0, err
	}
	return rate.Of(aicost.PerDollar, money.RoundHalfEven)
}

// Read adds up the month of now. Requests of conversations are kept with their messages, all others here.
func Read(r kernel.Reader, now time.Time) (Spending, error) {
	var out Spending
	settings, err := kernel.Settings(r)
	if err != nil {
		return out, err
	}
	for _, use := range aispend.NewLedger(settings.AISpend).Month(now).ByFeature {
		cost, err := Billionths(use.CostUSD)
		if err != nil {
			return out, err
		}
		if out.Booked, err = money.Add(out.Booked, cost); err != nil {
			return out, err
		}
		out.Unknown += use.UnpricedCalls
	}
	if settings.AISpendCapUSD > 0 { // float: read exactly below
		limit, err := Billionths(settings.AISpendCapUSD)
		if errors.Is(err, money.ErrOverflow) { // more than can be counted, so nothing that is counted reaches it
			limit, err = math.MaxInt64, nil
		}
		if err != nil {
			return out, err
		}
		out.Limit = &limit
	}
	out.Open, err = onTheirWay(r, now)
	return out, err
}

func inMonth(at, now time.Time) bool {
	return at.IsZero() || aispend.MonthOf(at).Equal(aispend.MonthOf(now))
}

func onTheirWay(r kernel.Reader, now time.Time) (int64, error) {
	var sum int64
	conversations, err := kernel.List(r, kernel.Conversations)
	if err != nil {
		return 0, err
	}
	for _, c := range conversations {
		for _, m := range c.Messages {
			if m.Request == nil || !m.Request.Open || !inMonth(m.Request.At, now) {
				continue
			}
			if sum, err = money.Add(sum, m.Request.AtMost); err != nil {
				return 0, err
			}
		}
	}
	requests, err := others(r)
	if err != nil {
		return 0, err
	}
	for _, request := range requests {
		if !inMonth(request.At, now) {
			continue
		}
		if sum, err = money.Add(sum, request.AtMost); err != nil {
			return 0, err
		}
	}
	return sum, nil
}

// others are the requests that no conversation keeps, by their key.
func others(r kernel.Reader) (map[string]open, error) {
	names, err := kernel.Names(r, kernel.Values)
	if err != nil {
		return nil, err
	}
	out := map[string]open{}
	for _, name := range names {
		if !strings.HasPrefix(name, keyOpen) {
			continue
		}
		request, found, err := read(r, name)
		if err != nil {
			return nil, err
		}
		if found {
			out[name] = request
		}
	}
	return out, nil
}

func read(r kernel.Reader, key string) (open, bool, error) {
	var out open
	raw, found, err := kernel.Value(r, kernel.Values, key)
	if err != nil || !found {
		return out, false, err
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return out, false, fmt.Errorf("aibudget: read %q: %w", key, err)
	}
	return out, true, nil
}

// Allows says whether a request that costs at most so much can be made. Without a limit every one can, and
// with one only those whose price is known.
func (s Spending) Allows(atMost int64, priced bool) Verdict {
	switch {
	case s.Limit == nil:
		return Fits
	case s.Reached():
		return Reached
	case !priced:
		return NoPrice
	case !aicost.Fits(*s.Limit, s.Booked, s.Open, atMost):
		return TooMuch
	}
	return Fits
}

// Reached says that nothing is left of the limit.
func (s Spending) Reached() bool { return s.Limit != nil && s.Booked >= *s.Limit }

// Left is what remains of the limit in cents, rounded down, and nil without one.
func (s Spending) Left() *money.Money {
	if s.Limit == nil {
		return nil
	}
	left := aicost.LeftCents(*s.Limit, s.Booked, s.Open)
	return &left
}

// Begin notes that a request is on its way, and keeps what it can cost free of the limit. It is planned in a
// command that is done before the request leaves, and refuses with a Refusal when the request does not fit.
// What was given up on is booked first.
func Begin(tx *kernel.Tx, request Request) error {
	if request.ID == "" || request.Feature == "" || request.AtMost < 0 {
		return kernel.ErrInvalid
	}
	if err := settle(tx); err != nil {
		return err
	}
	key := keyOpen + request.ID
	if _, found, err := read(tx, key); err != nil {
		return err
	} else if found {
		return kernel.ErrConflict // it is on its way already
	}
	spending, err := Read(tx, tx.Now())
	if err != nil {
		return err
	}
	if verdict := spending.Allows(request.AtMost, request.Priced); verdict != Fits {
		return &Refusal{Verdict: verdict, Spending: spending}
	}
	raw, err := json.Marshal(open{Feature: request.Feature, At: tx.Now(), AtMost: request.AtMost, Priced: request.Priced})
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, key, string(raw))
}

// settle books the requests that nobody waits for any more, at the most they can have cost,
// into the month each request began in.
func settle(tx *kernel.Tx) error {
	if err := settleConversations(tx); err != nil {
		return err
	}
	requests, err := others(tx)
	if err != nil {
		return err
	}
	for _, key := range slices.Sorted(maps.Keys(requests)) {
		request := requests[key]
		if request.At.IsZero() || tx.Now().Sub(request.At) <= OpenFor {
			continue
		}
		if err := kernel.ClearValue(tx, kernel.Values, key); err != nil {
			return err
		}
		if err := BookAt(tx, request.At, request.Feature, 0, request.AtMost, request.Priced); err != nil {
			return err
		}
	}
	return nil
}

func settleConversations(tx *kernel.Tx) error {
	conversations, err := kernel.List(tx, kernel.Conversations)
	if err != nil {
		return err
	}
	for _, c := range conversations {
		changed := false
		for i := range c.Messages {
			req := c.Messages[i].Request
			if req == nil || !req.Open || req.At.IsZero() || tx.Now().Sub(req.At) <= OpenFor {
				continue
			}
			if !changed {
				c.Messages = slices.Clone(c.Messages)
				changed = true
			}
			done := *req
			done.Open, done.Cost = false, done.AtMost
			c.Messages[i].Request = &done
			feature := "assistant"
			if c.Helper != "" {
				feature = "scheduled"
			}
			if err := BookAt(tx, done.At, feature, 0, done.AtMost, done.Priced); err != nil {
				return err
			}
		}
		if changed {
			if err := kernel.Put(tx, kernel.Conversations, c); err != nil {
				return err
			}
		}
	}
	return nil
}

// End books what a request cost into the month it began in. It returns ErrBooked, and changes nothing,
// when it is not on its way.
func End(tx *kernel.Tx, id string, outcome Outcome) error {
	key := keyOpen + id
	request, found, err := read(tx, key)
	if err != nil {
		return err
	}
	if !found {
		return ErrBooked
	}
	if err := kernel.ClearValue(tx, kernel.Values, key); err != nil || !outcome.Reached {
		return err
	}
	priced := request.Priced && !outcome.PriceUnknown
	cost := outcome.Cost
	if !priced {
		cost = 0
	} else if outcome.Tokens == 0 {
		cost = request.AtMost
	}
	return BookAt(tx, request.At, request.Feature, outcome.Tokens, cost, priced)
}

// Book writes the cost of a request into the record that all of the app shares. A request that was noted
// with Begin is booked by End.
func Book(tx *kernel.Tx, feature string, tokens, cost int64, priced bool) error {
	return BookAt(tx, tx.Now(), feature, tokens, cost, priced)
}

// BookAt writes the cost of a request into the month of at (or tx.Now() when at is zero), while trimming
// old buckets relative to tx.Now().
func BookAt(tx *kernel.Tx, at time.Time, feature string, tokens, cost int64, priced bool) error {
	if at.IsZero() {
		at = tx.Now()
	}
	settings, err := kernel.Settings(tx)
	if err != nil {
		return err
	}
	ledger := aispend.NewLedger(settings.AISpend)
	ledger.Record(aispend.Entry{Feature: feature, At: at, Tokens: int(tokens), HasCost: priced,
		CostUSD: float64(cost) / aicost.PerDollar}) // float: the record keeps dollars, see Billionths
	ledger.Trim(tx.Now(), months)
	settings.AISpend = ledger.Buckets()
	return kernel.PutSettings(tx, settings)
}
