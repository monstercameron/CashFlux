// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/plainname"
	"github.com/monstercameron/CashFlux/internal/provisional"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// Valuation is one dated market value recorded on a property, vehicle, or investment account.
type Valuation struct {
	Day   time.Time
	Value money.Money
	// Change is how much the market value moved since the previous valuation point, excluding
	// cash transfers or payments booked in between. Zero on the starting value row.
	Change money.Money
	// ChangeBPS is the market change in basis points (100 = 1.0%) relative to the prior value,
	// or nil when the prior value is not positive or this is the starting value.
	ChangeBPS *int64
	// Source is where the estimate came from (e.g. "Zillow", "KBB", "Appraisal", "Statement").
	Source string
	// Starting is true for the account's initial opening value (edited via the account itself).
	Starting bool
	// Stamp is the account's concurrency stamp when this valuation was read, required by RemoveValuation.
	Stamp kernel.Stamp
}

// isMarketValued reports whether an account is tracked by market value (property, vehicle, or
// non-liability investment) rather than purely by bank statement transactions.
func isMarketValued(account domain.Account) bool {
	return !account.IsLiability() && account.Type.IsValuation()
}

// valuationBPS computes round-half-away-from-zero basis points: (delta * 10000) / base.
// Returns nil when base is not positive or the result does not fit in int64.
func valuationBPS(delta, base int64) *int64 {
	if base <= 0 {
		return nil
	}
	num := new(big.Int).Mul(big.NewInt(delta), big.NewInt(10000))
	den := big.NewInt(base)
	half := new(big.Int).Quo(den, big.NewInt(2))
	if num.Sign() >= 0 {
		num.Add(num, half)
	} else {
		num.Sub(num, half)
	}
	q := new(big.Int).Quo(num, den)
	if !q.IsInt64() {
		return nil
	}
	v := q.Int64()
	return &v
}

// cleanValuationSource returns a user-supplied source/note, stripping invisible characters and
// hiding generic legacy adjustment labels so valuation rows stay clean.
func cleanValuationSource(raw string) string {
	s := plainname.Clean(raw)
	if s == "" {
		return ""
	}
	if len(s) > domain.LongestText {
		s = s[:domain.LongestText]
	}
	switch strings.ToLower(s) {
	case "balance adjustment",
		"balance correction",
		"balance checkpoint",
		"balance checkpoint (awaiting statement)",
		"market valuation",
		"correction":
		return ""
	}
	return s
}

// cashFlowBetween sums non-correction transactions in (afterDay, throughDay] (or <= throughDay
// when afterDay is zero) in the account's currency.
func cashFlowBetween(account domain.Account, own []domain.Transaction, afterDay, throughDay time.Time) (int64, error) {
	var sum int64
	for _, t := range own {
		if t.OnlyCorrects() || !ledger.Countable(account, t.Amount) {
			continue
		}
		d := dateutil.CalendarDayUTC(t.Date)
		if !afterDay.IsZero() && !d.After(afterDay) {
			continue
		}
		if !throughDay.IsZero() && d.After(throughDay) {
			continue
		}
		next, err := money.Add(sum, t.Amount.Amount)
		if err != nil {
			return 0, err
		}
		sum = next
	}
	return sum, nil
}

// valuations builds the newest-first market valuation timeline and overall unrealized gain/loss
// for a property, vehicle, or investment account.
func (b *books) valuations(account domain.Account, own []domain.Transaction, out *Details) error {
	if !isMarketValued(account) {
		return nil
	}
	out.Valued = true
	accountStamp, err := kernel.StampOf(b.r, kernel.Accounts, account.ID)
	if err != nil {
		return err
	}
	said, err := provisional.Days(account, own)
	if err != nil {
		return err
	}
	opening := account.OpeningBalance.Amount
	cur := account.Currency
	startDay := dateutil.RecordedDay(account.KnownFrom(), b.now)
	var chrono []Valuation
	chrono = append(chrono, Valuation{
		Day:      startDay,
		Value:    money.New(opening, cur),
		Change:   money.Zero(cur),
		Starting: true,
	})
	prevVal := opening
	var prevDay time.Time
	var totalMarket int64
	for _, s := range said {
		d := dateutil.CalendarDayUTC(s.Day)
		if d.After(b.today) {
			continue
		}
		val := s.Minor
		if !money.Keepable(val) {
			continue
		}
		rawDelta, err := money.Sub(val, prevVal)
		if err != nil {
			return err
		}
		cash, err := cashFlowBetween(account, own, prevDay, d)
		if err != nil {
			return err
		}
		mktDelta, err := money.Sub(rawDelta, cash)
		if err != nil {
			return err
		}
		totalMarket, err = money.Add(totalMarket, mktDelta)
		if err != nil {
			return err
		}
		chrono = append(chrono, Valuation{
			Day:       d,
			Value:     money.New(val, cur),
			Change:    money.New(mktDelta, cur),
			ChangeBPS: valuationBPS(mktDelta, prevVal),
			Source:    cleanValuationSource(s.Text),
			Stamp:     accountStamp,
		})
		prevVal, prevDay = val, d
	}
	if len(chrono) > 1 {
		gain := money.New(totalMarket, cur)
		out.TotalGain = &gain
		out.TotalGainBPS = valuationBPS(totalMarket, opening)
	}
	slices.Reverse(chrono)
	out.Valuations = chrono
	return nil
}

// RemoveValuation deletes one dated market valuation from a property, vehicle, or investment
// account and recalculates any remaining checkpoints so every other dated valuation holds.
func (s service) RemoveValuation(ctx context.Context, accountID string, day time.Time, stamp kernel.Stamp) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.remove-valuation", func(tx *kernel.Tx) error {
		account, err := kernel.RequireStamp(tx, kernel.Accounts, accountID, stamp)
		if err != nil {
			return err
		}
		if account.Archived {
			return refuse("account", ProblemArchived, account.Name)
		}
		if !isMarketValued(account) {
			return refuse("account", ProblemUnusable)
		}
		if day.IsZero() || dateutil.Mistyped(day) {
			return refuse("day", ProblemUnusable)
		}
		target := dateutil.CalendarDayUTC(day)
		own, err := readOwnEntries(tx, accountID)
		if err != nil {
			return err
		}
		said, err := provisional.Days(account, own)
		if err != nil {
			return err
		}
		if _, found := provisional.On(said, target); !found {
			return kernel.ErrNotFound
		}
		remaining := provisional.Without(said, target)
		var changes []provisional.Correction
		for _, t := range provisional.Of(account, own) {
			if dateutil.CalendarDayUTC(t.Date).Equal(target) {
				row := t
				changes = append(changes, provisional.Correction{Before: &row})
			}
		}
		kept := provisional.Kept(own, changes)
		held, err := provisional.Hold(account, remaining, kept)
		if err != nil {
			return err
		}
		changes = append(changes, held...)
		if err := putCorrections(tx, changes); err != nil {
			return err
		}
		account.SaidBalances = remaining
		// Keep BalanceAsOf aligned with the latest remaining valuation day if one exists.
		if len(remaining) > 0 {
			account.BalanceAsOf = remaining[len(remaining)-1].Day
		} else {
			account.BalanceAsOf = account.KnownFrom()
		}
		// Ensure opening balance convention stays valid.
		_ = reconcile.ConventionFor(account)
		return kernel.Put(tx, kernel.Accounts, account)
	})
}
