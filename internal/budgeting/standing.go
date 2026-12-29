// SPDX-License-Identifier: MIT

package budgeting

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Standing is how a budget is doing, in one word.
type Standing string

// The standings of a budget that is spent from, plus the saving and unknown ones.
const (
	OverLimit     Standing = "over"
	ShortForBills Standing = "short-for-bills"
	HeadingOver   Standing = "heading-over"
	NearlyUsed    Standing = "near"
	Fine          Standing = "fine"
	UsedUp        Standing = "all-used"
	ForBills      Standing = "for-bills"
	Ended         Standing = "ended"
	Planned       Standing = "planned"
	StillSaving   Standing = "saving"
	Reached       Standing = "reached"
	FellShort     Standing = "fell-short"
	Unknown       Standing = "unknown"
)

// NeedLook lists the standings that need a look, worst first.
var NeedLook = []Standing{OverLimit, ShortForBills, HeadingOver, NearlyUsed}

// NeedsLook reports whether a standing belongs in the "needs a look" group.
func NeedsLook(s Standing) bool { return slices.Contains(NeedLook, s) }

// StandingInput holds the evaluated figures needed to judge how a budget stands.
type StandingInput struct {
	From, To, Today time.Time
	Saving          bool
	TrackingOnly    bool
	Unknown         bool
	State           State
	Left            money.Money
	PaidByTransfer  money.Money
	SetAside        money.Money
	Spent           money.Money
	Free            money.Money
	BillsDue        money.Money
	ProjectedOver   money.Money
}

// PeriodDays says where today falls inside a budget period.
type PeriodDays struct {
	Day, Days, DaysLeft, Elapsed int
}

// StandingOf returns a budget's standing, the amount behind it (never negative,
// and zero when none applies), and where today sits inside its period.
func StandingOf(in StandingInput) (Standing, money.Money, PeriodDays) {
	today := dateutil.DayStart(in.Today)
	days := PeriodDays{Days: dateutil.DaysBetween(in.From, in.To) + 1}
	begun, ended := !today.Before(in.From), today.After(in.To)
	if begun && !ended && days.Days > 0 {
		days.Day = dateutil.DaysBetween(in.From, today) + 1
		days.DaysLeft = days.Days - days.Day
		days.Elapsed = days.Day * 100 / days.Days
	}
	if in.Unknown {
		return Unknown, money.Money{}, days
	}
	zero := money.Zero(in.Left.Currency)
	trulyLeft := in.Left
	if !in.Saving {
		if left, err := StatusLeft(Status{Remaining: in.Left, Committed: CommittedResult{PaidByTransfer: in.PaidByTransfer, SetAside: in.SetAside}}); err == nil {
			trulyLeft = left
		}
	}
	open := trulyLeft.IsPositive()
	hasPaid := in.Spent
	if !in.Saving && !in.TrackingOnly {
		for _, extra := range []money.Money{in.PaidByTransfer, in.SetAside} {
			if !extra.IsPositive() {
				continue
			}
			if sum, err := hasPaid.Add(extra); err == nil {
				hasPaid = sum
			} else {
				hasPaid = in.Spent
				break
			}
		}
	}
	billsDue := in.BillsDue.IsPositive()
	switch {
	case in.Saving && !open && in.Spent.IsPositive():
		return Reached, zero, days
	case in.Saving && ended:
		return FellShort, in.Left, days
	case in.Saving && begun:
		return StillSaving, in.Left, days
	case trulyLeft.IsNegative() && !in.Saving:
		return OverLimit, trulyLeft.Abs(), days
	case !begun:
		return Planned, zero, days
	case ended:
		return Ended, zero, days
	case in.TrackingOnly:
		return Fine, zero, days
	case in.Free.IsNegative() && billsDue:
		return ShortForBills, in.Free.Abs(), days
	case in.ProjectedOver.IsPositive():
		return HeadingOver, in.ProjectedOver, days
	case !open && hasPaid.IsPositive():
		return UsedUp, zero, days
	case open && in.Free.IsZero() && billsDue:
		return ForBills, zero, days
	case in.State == StateNear:
		return NearlyUsed, zero, days
	default:
		return Fine, zero, days
	}
}

// ViewStanding returns the standing and amount for an evaluated ViewBudget.
// It is the one rule shared by Budgets and Home.
func ViewStanding(v ViewBudget, today time.Time) (Standing, money.Money) {
	if !v.Valid || v.Error != nil {
		return Unknown, money.Money{}
	}
	st := v.Status
	stands := st.Stands()
	none := money.Zero(st.Limit.Currency)
	in := StandingInput{
		From:          v.Start,
		To:            v.End.AddDate(0, 0, -1),
		Today:         today,
		Saving:        v.Budget.IsSaving(),
		TrackingOnly:  v.Budget.TrackingOnly,
		State:         stands.State,
		Left:          st.Remaining,
		Spent:         st.Spent,
		Free:          st.Remaining,
		ProjectedOver: none,
	}
	if v.PaceOver.IsPositive() {
		in.ProjectedOver = v.PaceOver
	}
	if !in.Saving {
		in.BillsDue = v.Committed.Required
		in.PaidByTransfer = v.Committed.PaidByTransfer
		in.Free = v.FreeAfterCommitted
		if v.Committed.SetAside.IsPositive() {
			in.SetAside = v.Committed.SetAside
		}
	}
	standing, by, _ := StandingOf(in)
	return standing, by
}
