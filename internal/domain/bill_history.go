// SPDX-License-Identifier: MIT

package domain

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
)

// BillVersion is what a bill was until somebody changed it. A month that is over is worked out from the version that
// it had then, so a later change leaves it as it was. KeepHistory is the only function that writes one.
type BillVersion struct {
	// Until is the last day on which it held. The version that holds today has none.
	Until      time.Time        `json:"until,omitzero"`
	Amount     money.Money      `json:"amount"`
	Cadence    RecurringCadence `json:"cadence"`
	CategoryID string           `json:"categoryId,omitempty"`
	AccountID  string           `json:"accountId,omitempty"`
	// Stopped says that nobody waited for it: it was paused, cancelled or removed. See Stops.
	Stopped bool `json:"stopped,omitempty"`
	// Spread says that budgets put money aside for it month by month. What follows is about that alone.
	Spread bool `json:"spread,omitempty"`
	// Steady says that they put the same part aside in every month, as for a bill from before there was a history.
	// It has no first due day then, and First is any one.
	Steady bool `json:"steady,omitempty"`
	// First is the first due day that it put money aside for, and DueDay is that of Recurring.
	First  time.Time `json:"first,omitzero"`
	DueDay int       `json:"dueDay,omitempty"`
	// Through is the last due day that counts to it: one that came while it held, or that was paid in advance.
	Through time.Time `json:"through,omitzero"`
	// LetGo are the due days, of this version or of one before it, that nobody has to pay any more since the change
	// that ended it: they were skipped, moved away or removed. What was put aside for them is free for others.
	LetGo []time.Time `json:"letGo,omitempty"`
	// Full are due days after it that were paid already while nobody put money aside for them. Such a payment was spent
	// in full, so no later version counts it.
	Full []time.Time `json:"full,omitempty"`
	// Unrecorded says that it ended before there was a history, so that nobody noted what became of the money put
	// aside. Its months stay as people have seen them.
	Unrecorded bool `json:"unrecorded,omitempty"`
}

// Has reports whether a day is a due day of the version. Whether that one counts to it is for BillVersions.OwnerOf.
func (v BillVersion) Has(due time.Time) bool { return len(v.Dues(due, due)) > 0 }

// Dues returns the due days of the version from one day to another, both included, that money is put aside for.
func (v BillVersion) Dues(from, until time.Time) []time.Time {
	if !v.Spread || v.First.IsZero() {
		return nil
	}
	if !v.Steady && from.Before(v.First) {
		from = v.First
	}
	if last := v.Through; !v.Until.IsZero() && last.Before(until) {
		until = last
	}
	return Recurring{Cadence: v.Cadence, NextDue: v.First, DueDay: v.DueDay}.DueDates(from, until)
}

// BillVersions are all versions of a bill, the first one first. The last one holds today.
type BillVersions []BillVersion

// Versions returns what the bill was, one after the other, with what it is now as the last one.
func (r Recurring) Versions() BillVersions {
	return append(r.ended(), r.version())
}

// ended returns the versions that are over. The change that stopped a bill is in the history, unless that is older than
// the history, or two devices met.
func (r Recurring) ended() BillVersions {
	out := append(make(BillVersions, 0, len(r.History)+2), r.History...)
	on := r.endedOn()
	if on.IsZero() || r.Paused || r.Smooths() && len(out) > 0 && r.FirstDue.IsZero() || !out.begin(len(out)).Before(on) {
		return out
	}
	running := r.version()
	running.Stopped, running.Until = false, on.AddDate(0, 0, -1)
	if r.Smooths() {
		running.Spread, running.Through, running.Unrecorded = true, on, running.Steady
	}
	return append(out, running)
}

// version returns what the bill is now.
func (r Recurring) version() BillVersion {
	v := BillVersion{Amount: r.Amount, Cadence: r.Cadence, CategoryID: r.CategoryID, AccountID: r.AccountID, Stopped: !r.Active(), Spread: r.Smooths() && r.Active()}
	if r.Smooths() {
		v.First, v.DueDay, v.Steady = dateutil.CalendarDayUTC(r.FirstDue), r.dayToKeep(), r.FirstDue.IsZero()
		if v.Steady && !r.NextDue.IsZero() {
			v.First = dateutil.CalendarDayUTC(r.NextDue)
		} else if v.Steady {
			v.First = time.Time{}
		}
	}
	return v
}

// begin returns the first day of a version, or the zero day for the first one.
func (all BillVersions) begin(i int) time.Time {
	if i == 0 {
		return time.Time{}
	}
	return all[i-1].Until.AddDate(0, 0, 1)
}

// OwnerOf returns the index of the version that a due day counts to: what that one asked for was put aside for it. The
// first one that has it keeps it, until a change lets go of it. A payment for a due day that counts to none is spent like
// any other. See Owner in formal/budgets/BillFund.tla.
func (all BillVersions) OwnerOf(due time.Time) (int, bool) {
	due = dateutil.CalendarDayUTC(due)
	owner := -1
	for i, v := range all {
		if slices.ContainsFunc(v.Full, due.Equal) {
			return 0, false
		}
		if slices.ContainsFunc(v.LetGo, due.Equal) {
			owner = -1
		} else if owner < 0 && v.Has(due) {
			owner = i
		}
	}
	return max(owner, 0), owner >= 0
}

// paidInFull reports whether the payment for a due day was spent in full before money was put aside for such days.
func (all BillVersions) paidInFull(due time.Time) bool {
	return slices.ContainsFunc(all, func(v BillVersion) bool { return slices.ContainsFunc(v.Full, due.Equal) })
}

// On returns the version that held on a day.
func (all BillVersions) On(day time.Time) BillVersion {
	day = dateutil.CalendarDayUTC(day)
	for _, v := range all[:len(all)-1] {
		if !day.After(v.Until) {
			return v
		}
	}
	return all[len(all)-1]
}

// EverSpread reports whether budgets put money aside for the bill, now or in one of its versions.
func (r Recurring) EverSpread() bool {
	return r.Smooths() || slices.ContainsFunc(r.History, func(v BillVersion) bool { return v.Spread })
}

// As returns the bill in the category and from the account of one of its versions.
func (r Recurring) As(v BillVersion) Recurring {
	r.CategoryID, r.AccountID = v.CategoryID, v.AccountID
	return r
}

// ForHistoryOn returns the bill with the category and account that held on day.
func (r Recurring) ForHistoryOn(day time.Time) Recurring {
	if len(r.History) == 0 {
		return r
	}
	return r.As(BillVersions(append(slices.Clip(r.History), r.version())).On(day))
}

// AmountIn returns what a version of the bill asked for on a day. Before there was a history only PastAmounts had what
// a bill cost.
func (r Recurring) AmountIn(v BillVersion, day time.Time) money.Money {
	if !v.Steady || len(r.PastAmounts) == 0 || !v.Until.IsZero() && day.After(v.Until) {
		return v.Amount
	}
	for _, past := range r.PastAmounts {
		if until := dateutil.CalendarDayUTC(past.Until); !day.After(until) && (v.Until.IsZero() || until.Before(v.Until)) {
			if past.Amount.Currency == "" { // only a damaged file has one that does not say it
				past.Amount.Currency = v.Amount.Currency
			}
			return past.Amount
		}
	}
	return v.Amount
}
