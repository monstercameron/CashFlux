// SPDX-License-Identifier: MIT

package roundups

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// RuleKey is the name the household's rule for rounding up is kept under, among the values that
// travel with the data.
const RuleKey = "cashflux:goals:roundupconfig"

// Rule says what is rounded up for which goal, and what was counted already.
type Rule struct {
	Enabled      bool   `json:"enabled"`
	TargetGoalID string `json:"targetGoalId"`
	// AccountIDs are the accounts whose purchases count; none means all.
	AccountIDs []string `json:"accountIds"`
	// Since is the day from which purchases wait, as YYYY-MM-DD, and Counted are those of that day
	// that do not wait any more. That way one entered later on the same day still counts, once.
	Since   string   `json:"since,omitempty"`
	Counted []string `json:"counted,omitempty"`
	// Cadence and LastSweepStamp are what older versions keep: how often the change is offered, and
	// when it was last set aside. The stamp stays right, so that one of them does not begin again.
	Cadence        string `json:"cadence,omitempty"`
	LastSweepStamp string `json:"lastSweepStamp,omitempty"`
}

// ParseRule reads a stored rule. Nothing stored is a rule that is off.
func ParseRule(raw string) (Rule, error) {
	var r Rule
	if strings.TrimSpace(raw) == "" {
		return r, nil
	}
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		return Rule{}, fmt.Errorf("roundups: read the rule: %w", err)
	}
	return r, nil
}

// Encode returns the rule as it is stored.
func (r Rule) Encode() (string, error) {
	raw, err := json.Marshal(r)
	return string(raw), err
}

// From is the first day whose purchases wait. Older versions counted up to a moment, and
// purchases have a day only, so what waits begins on the day after it. A rule that was never used
// begins with the month of today.
func (r Rule) From(today time.Time) time.Time {
	if day, err := time.Parse(time.DateOnly, r.Since); err == nil {
		return day
	}
	if at, err := time.Parse(time.RFC3339, r.LastSweepStamp); err == nil {
		return dateutil.CalendarDayUTC(at).AddDate(0, 0, 1)
	}
	return dateutil.MonthStart(today)
}

// Took reports whether the rule had its turn with the change of a purchase: it was counted for a goal, or is
// from before the rule began to wait. That stays so once the rule is off.
func (r Rule) Took(t domain.Transaction) bool {
	if r.Since == "" && r.LastSweepStamp == "" || !r.covers(t.AccountID) {
		return false
	}
	day, from := dateutil.CalendarDayUTC(t.Date), r.From(time.Time{})
	return day.Before(from) || day.Equal(from) && slices.Contains(r.Counted, t.ID)
}

// covers reports whether purchases from an account count.
func (r Rule) covers(accountID string) bool {
	return len(r.AccountIDs) == 0 || slices.Contains(r.AccountIDs, accountID)
}

// Starting returns the rule as it waits for purchases of a day and later. counted are those of that
// day that do not wait.
func (r Rule) Starting(day time.Time, counted ...string) Rule {
	day = dateutil.CalendarDayUTC(day)
	last := day
	if len(counted) == 0 {
		last = day.AddDate(0, 0, -1)
	}
	r.Since, r.Counted, r.LastSweepStamp = day.Format(time.DateOnly), counted, last.Format(time.RFC3339)
	return r
}

// Waiting returns the change of every purchase from the rule's day up to today, in the currency of
// the purchase, and the ids of those of today. units are the decimals that the household counts in. refunded reports a purchase of which nothing is left.
func (r Rule) Waiting(transactions []domain.Transaction, refunded func(id string) bool, today time.Time, units currency.Units) (change []money.Money, ofToday []string) {
	if !r.Enabled {
		return nil, nil
	}
	today = dateutil.CalendarDayUTC(today)
	from := r.From(today)
	for _, t := range transactions {
		day := dateutil.CalendarDayUTC(t.Date)
		if day.Before(from) || day.After(today) || !t.IsExpense() || t.IsBalanceCheckpoint() ||
			!r.covers(t.AccountID) || (refunded != nil && refunded(t.ID)) {
			continue
		}
		if day.Equal(today) {
			ofToday = append(ofToday, t.ID)
		}
		if day.Equal(from) && slices.Contains(r.Counted, t.ID) {
			continue
		}
		if up := upToWhole(t.Amount, units); up.IsPositive() {
			change = append(change, up)
		}
	}
	return change, ofToday
}

// upToWhole is what a purchase lacks to the next whole unit of its currency.
func upToWhole(amount money.Money, units currency.Units) money.Money {
	return money.New(Delta(amount.Amount, units.Whole(amount.Currency)), amount.Currency)
}
