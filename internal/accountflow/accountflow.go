// SPDX-License-Identifier: MIT

// Package accountflow derives per-account, list-level read models from an
// account and its transactions: the money-in / money-out / net flow for a period
// (AC9) and a date-bounded running-balance series for a row sparkline (AC2).
//
// Both are cheap folds over the account's own transactions, sharing the balance
// conventions in internal/ledger (opening balance + booked transactions, in the
// account's currency). Transfers are NEVER counted as income or spending — a
// move between your own accounts is not cash flow — so the flow figures answer
// "which account is bleeding?" without a transfer masquerading as a paycheck.
//
// Pure Go, no platform dependencies; unit-tested on native Go.
package accountflow

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Flow is an account's money-in / money-out / net for a period, in the account's
// own currency (minor units). In and Out are non-negative magnitudes; Net = In −
// Out (can be negative when the account bled). Transfers are excluded from all
// three — they are counted separately by the caller, never as income or spend.
type Flow struct {
	In       money.Money
	Out      money.Money
	Net      money.Money
	Transfer money.Money // signed net of transfers touching this account (in − out), for reference
	// Brought and Took are what transfers put into the account and took out of it, both without a sign. They are in
	// none of the three figures above, so whoever says that nothing came in has to name them.
	Brought, Took money.Money
	// LeftOut counts the entries that are left out of reports and so are in no figure either. A correction of the
	// balance is no payment and is not counted.
	LeftOut int
	// Corrected is what the corrections of the balance come to, with its sign. Nobody knows what they were, so they are
	// in none of the figures above, and whoever says that nothing came in or went out has to name them.
	Corrected money.Money
}

// PeriodFlow is PeriodFlowChecked without the error, and nothing when there is one.
func PeriodFlow(account domain.Account, all []domain.Transaction, start, end time.Time) Flow {
	flow, _ := PeriodFlowChecked(account, all, start, end)
	return flow
}

// PeriodFlowChecked folds the account's non-transfer, report-counting transactions dated
// in the half-open range [start, end) into money-in (positive amounts), money-out
// (magnitude of negative amounts), and net. Only transactions booked on the account
// (AccountID == account.ID) participate. Transfers are tallied into Transfer
// (signed, in − out) but kept out of In/Out/Net so a transfer never reads as
// income or spending. All amounts are in the account's currency. A sum that is too
// large to be kept exactly is an error, not a zero.
func PeriodFlowChecked(account domain.Account, all []domain.Transaction, start, end time.Time) (Flow, error) {
	var in, spent, brought, took, transfers, corrected int64 // spent and took are negative
	left := 0
	for _, t := range all {
		if t.AccountID != account.ID || !ledger.Countable(account, t.Amount) || !dateutil.InRange(t.Date, start, end) {
			continue
		}
		amount := t.Amount.Amount
		var err error
		switch {
		case t.IsTransfer():
			if transfers, err = money.Add(transfers, amount); err != nil {
				break
			}
			if amount > 0 {
				brought, err = money.Add(brought, amount)
			} else {
				took, err = money.Add(took, amount)
			}
		case !t.CountsInReports():
			// C693: an excluded row still moves the BALANCE (that is TXC-1's rule, and
			// a provisional balance checkpoint depends on it) but it is not money in or
			// money out. Counting it makes the card claim a deposit arrived.
			if t.OnlyCorrects() {
				corrected, err = money.Add(corrected, amount)
			} else {
				left++
			}
		case amount > 0:
			in, err = money.Add(in, amount)
		default:
			spent, err = money.Add(spent, amount)
		}
		if err != nil {
			return Flow{}, fmt.Errorf("account flow: %w", err)
		}
	}
	net, err := money.Add(in, spent)
	out, errOut := money.Neg(spent)
	gone, errGone := money.Neg(took)
	if err := errors.Join(err, errOut, errGone); err != nil {
		return Flow{}, fmt.Errorf("account flow: %w", err)
	}
	of := func(minor int64) money.Money { return money.New(minor, account.Currency) }
	return Flow{In: of(in), Out: of(out), Net: of(net), Transfer: of(transfers), Brought: of(brought), Took: of(gone), LeftOut: left, Corrected: of(corrected)}, nil
}

// BalanceSeries returns the account's end-of-day balance for each of the last
// `days` calendar days ending on asOf (inclusive), oldest first — a date-bounded
// running-balance fold suitable for a row sparkline. Each point is the opening
// balance plus every transaction booked on the account on or before that day, in
// the account's currency (minor units). The series always has exactly `days`
// points (days ≤ 0 yields nil); a flat run of points is itself the signal that
// nothing has posted since the last update.
//
// The account's own transactions participate that are ledger.Countable, as in ledger.Balance.
func BalanceSeries(account domain.Account, all []domain.Transaction, asOf time.Time, days int) []int64 {
	if days <= 0 {
		return nil
	}
	// Day boundaries: the series covers [firstDay .. lastDay], one point per day.
	lastDay := dateutil.DayStart(asOf)
	firstDay := lastDay.AddDate(0, 0, -(days - 1))

	// Account's own transactions, oldest first (ties by ID for determinism).
	mine := make([]domain.Transaction, 0, len(all))
	for _, t := range all {
		if t.AccountID == account.ID && ledger.Countable(account, t.Amount) {
			mine = append(mine, t)
		}
	}
	sort.SliceStable(mine, func(i, j int) bool {
		if mine[i].Date.Equal(mine[j].Date) {
			return mine[i].ID < mine[j].ID
		}
		return mine[i].Date.Before(mine[j].Date)
	})

	running := account.OpeningBalance.Amount
	series := make([]int64, days)
	ti := 0
	for d := 0; d < days; d++ {
		// The point's day (inclusive end-of-day cutoff).
		dayEnd := firstDay.AddDate(0, 0, d+1) // start of the next day = exclusive upper bound
		for ti < len(mine) && mine[ti].Date.Before(dayEnd) {
			running += mine[ti].Amount.Amount
			ti++
		}
		series[d] = running
	}
	return series
}

// Polyline maps a numeric series to an SVG polyline "points" string fitted into a
// box of the given width and height (a small top/bottom padding keeps the stroke
// off the edges). The series is scaled to its own min/max, so a flat series draws
// as a centered horizontal line rather than clipping. Fewer than two points yields
// an empty string (nothing to draw). Pure geometry — no rendering, so it is
// unit-tested without a DOM.
func Polyline(series []int64, width, height, pad float64) string {
	n := len(series)
	if n < 2 || width <= 0 || height <= 0 {
		return ""
	}
	min, max := series[0], series[0]
	for _, v := range series {
		if v < min {
			min = v
		}
		if v > max {
			max = v
		}
	}
	span := float64(max - min)
	usableH := height - 2*pad
	if usableH < 0 {
		usableH = 0
	}
	stepX := width / float64(n-1)

	var b []byte
	for i, v := range series {
		x := float64(i) * stepX
		// y grows downward in SVG, so a larger value must sit higher (smaller y).
		var y float64
		if span == 0 {
			y = pad + usableH/2 // flat line, centered
		} else {
			frac := float64(v-min) / span
			y = pad + (1-frac)*usableH
		}
		if i > 0 {
			b = append(b, ' ')
		}
		b = appendFixed(b, x)
		b = append(b, ',')
		b = appendFixed(b, y)
	}
	return string(b)
}

// appendFixed appends f to b with two decimal places (enough for pixel geometry)
// without pulling in fmt, keeping Polyline allocation-light.
func appendFixed(b []byte, f float64) []byte {
	// Round to hundredths.
	scaled := int64(f*100 + 0.5)
	if f < 0 {
		scaled = int64(f*100 - 0.5)
		b = append(b, '-')
		scaled = -scaled
	}
	whole := scaled / 100
	frac := scaled % 100
	b = appendInt(b, whole)
	b = append(b, '.')
	b = append(b, byte('0'+frac/10), byte('0'+frac%10))
	return b
}

func appendInt(b []byte, n int64) []byte {
	if n == 0 {
		return append(b, '0')
	}
	var tmp [20]byte
	i := len(tmp)
	for n > 0 {
		i--
		tmp[i] = byte('0' + n%10)
		n /= 10
	}
	return append(b, tmp[i:]...)
}
