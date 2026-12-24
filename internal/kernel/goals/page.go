// SPDX-License-Identifier: MIT

package goals

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// mostConcerns is how many concerns a page shows.
const mostConcerns = 3

func (s service) Page(ctx context.Context, view View) (Page, error) {
	return ask(ctx, s, func(in look) (Page, error) { return in.page(view) })
}

func (in look) page(view View) (Page, error) {
	page := Page{Today: in.Today, CanEdit: in.canEdit}
	members, err := kernel.List(in.r, kernel.Members)
	if err != nil {
		return page, err
	}
	for _, m := range members {
		if slices.ContainsFunc(in.All, func(g domain.Goal) bool { return !shared(g) && g.OwnerID == m.ID }) {
			page.Members = append(page.Members, Choice{ID: m.ID, Name: m.Name})
		}
	}
	byName(page.Members)

	var active int
	var shown []domain.Goal
	groups := map[GroupKind][]Row{}
	for _, goal := range in.All {
		if goal.IsFinancial() && !goal.Archived {
			page.CanSetAside = true
			if g, _ := in.Goal(goal.ID); g.Active() {
				active++
			}
		}
		if !view.shows(goal) {
			continue
		}
		if goal.Archived {
			page.HasFinished = true
			if !view.Finished {
				continue
			}
		} else {
			shown = append(shown, goal)
		}
		row, err := in.rowView(goal, view.CourseLimit <= 0)
		if err != nil {
			return page, err
		}
		kind := groupOf[row.Standing]
		groups[kind] = append(groups[kind], row)
	}
	page.CanOrder = active > 1
	for _, kind := range []GroupKind{LookGroup, TrackGroup, NoDayGroup, PausedGroup, ReachedGroup, FinishedGroup} {
		if rows := groups[kind]; len(rows) > 0 {
			sortRows(rows)
			page.Groups = append(page.Groups, Group{Kind: kind, Rows: rows})
		}
	}
	if view.CourseLimit > 0 {
		drawn := 0
		for gi := range page.Groups {
			for ri := range page.Groups[gi].Rows {
				row := &page.Groups[gi].Rows[ri]
				if row.Measure != Money || row.Standing == Unknown || row.Standing == Finished {
					continue
				}
				if drawn >= view.CourseLimit {
					break
				}
				drawn++
				if g, ok := in.Goal(row.ID); ok && !g.Active() {
					way, err := in.going(g)
					if err != nil {
						return page, err
					}
					row.Finish = way.month()
				}
			}
			if drawn >= view.CourseLimit {
				break
			}
		}
	}
	if page.Concerns, err = in.concerns(shown); err != nil {
		return page, err
	}
	if page.Places, err = in.places(view); err != nil {
		return page, err
	}
	if len(shown) > 0 {
		page.Opening, err = in.opening(view, shown, members)
	}
	return page, err
}

var groupOf = map[Standing]GroupKind{Late: LookGroup, Behind: LookGroup, Unknown: LookGroup, OnTrack: TrackGroup,
	NoDay: NoDayGroup, Paused: PausedGroup, Reached: ReachedGroup, Finished: FinishedGroup}

// sortRows puts late goals first, then goes by day. Goals without a day keep the household's order.
func sortRows(rows []Row) {
	last := func(yes bool) int {
		if yes {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(rows, func(a, b Row) int {
		return cmp.Or(
			cmp.Compare(last(a.Standing != Late), last(b.Standing != Late)),
			cmp.Compare(last(a.Day.IsZero()), last(b.Day.IsZero())),
			a.Day.Compare(b.Day),
		)
	})
}

// row describes a goal in the list, including its course.
func (in look) row(goal domain.Goal) (Row, error) { return in.rowView(goal, true) }

func (in look) rowView(goal domain.Goal, withCourse bool) (Row, error) {
	standing, err := in.standing(goal)
	if err != nil {
		return Row{}, err
	}
	row := Row{ID: goal.ID, Name: goal.Name, Measure: measureOf(goal), Standing: standing,
		PhotoID: goal.GoalImageArtifactID, PhotoText: photoText(goal)}
	if row.Pays, row.Asks, err = in.debts(goal); err != nil {
		return row, err
	}
	if !goal.TargetDate.IsZero() {
		row.Day = dateutil.CalendarDayUTC(goal.TargetDate)
	}
	if row.Measure != Money {
		progress := goals.EvaluateProgress(goal, in.tasks, in.Today)
		row.Percent, row.Done, row.Count = progress.Percent, progress.Done, progress.Total
		row.Reading = Reading{Kind: ReadsOpen}
		if progress.Streak > 1 {
			row.Reading = Reading{Kind: ReadsStreak, Count: progress.Streak}
		}
		row.Reading = in.settled(goal, standing, row.Reading)
		return row, nil
	}
	g, _ := in.Goal(goal.ID)
	row.Target, row.Missing = ptr(goal.TargetAmount), g.Missing
	row.Since, row.Monthly = addedOn(goal), g.Part
	if g.Bills.IsPositive() {
		row.Bills = ptr(g.Bills)
	}
	if g.Later != nil {
		row.Later, row.Used = g.Later, ptr(g.Used)
	}
	if g.Flat != nil && !goal.MonthlyContribution.IsPositive() && g.Flat.Amount > g.ByDay.Amount {
		row.Growth, row.Flat = goal.ExpectedReturnBips, g.Flat
	}
	if g.Active() || withCourse {
		way, err := in.going(g)
		if err != nil {
			return row, err
		}
		row.Finish = way.month()
	}
	if g.Active() && g.Known() && billOf(g.Goal) == "" {
		amounts, err := stops(g, in.Rates.TwoDecimals)
		if err != nil {
			return row, err
		}
		row.Stops = make([]money.Money, len(amounts))
		for i, amount := range amounts {
			row.Stops[i] = money.New(amount, g.TargetAmount.Currency)
			if g.Part != nil && amount == g.Part.Amount {
				row.Now = i
			}
		}
	}
	if g.Known() {
		row.Have = ptr(g.Have)
		if row.Percent, err = percent(g.Have.Amount, goal.TargetAmount.Amount); err != nil {
			return row, err
		}
	}
	if standing == OnTrack || standing == Behind {
		row.Expected = in.expected(goal)
	}
	row.Reading = in.settled(goal, standing, in.reading(g, standing))
	return row, nil
}

// settled is the reading of a goal that asks for nothing, and otherwise the one it is given.
func (in look) settled(goal domain.Goal, standing Standing, other Reading) Reading {
	switch standing {
	case Finished:
		return Reading{Kind: ReadsFinished, Day: goal.FinishedOn}
	case Reached:
		return Reading{Kind: ReadsReached}
	case Paused:
		return Reading{Kind: ReadsUntil, Day: dateutil.CalendarDayUTC(goal.PausedUntil)}
	}
	return other
}

func (in look) reading(g goalplan.Goal, standing Standing) Reading {
	switch {
	case !g.Known():
		return Reading{Kind: ReadsOpen}
	case standing == Late:
		return Reading{Kind: ReadsShort, Amount: g.ToGo}
	case standing == Behind:
		needs, gets := in.needs(g)
		needs.Amount -= gets.Amount // both not negative, and gets is the smaller one
		return Reading{Kind: ReadsLacks, Amount: needs}
	case g.Part == nil:
		return Reading{Kind: ReadsToGo, Amount: g.ToGo}
	case g.Needs.IsZero():
		return Reading{Kind: ReadsDone}
	}
	return Reading{Kind: ReadsMonth, Amount: g.Needs}
}

// percent is how much of a target there is, cut off, from 0 to 100.
func percent(have, target int64) (int, error) {
	if target <= 0 || have >= target {
		return 100, nil
	}
	p, err := money.MulDiv(max(have, 0), 100, target, money.RoundTowardZero)
	return int(p), err
}

// expected is where equal steps from the day a goal was added to its day would be today.
func (in look) expected(goal domain.Goal) int {
	added := addedOn(goal)
	if added.IsZero() || goal.TargetDate.IsZero() {
		return 0
	}
	whole := dateutil.DaysBetween(added, dateutil.CalendarDayUTC(goal.TargetDate))
	if whole <= 0 {
		return 100
	}
	gone := dateutil.DaysBetween(added, in.Today)
	return min(max(gone*100/whole, 1), 100)
}

// addedOn is the day a goal was added. Goals of old versions did not keep it; they are as old as
// their first entry, and without one it is not known.
func addedOn(goal domain.Goal) time.Time {
	if !goal.CreatedAt.IsZero() {
		return dateutil.CalendarDayUTC(goal.CreatedAt)
	}
	var first time.Time
	for _, m := range goal.ContributionHistory {
		if day := monthOf(m); !day.IsZero() && (first.IsZero() || day.Before(first)) {
			first = day
		}
	}
	for _, c := range goal.Contributions {
		if day := dateutil.CalendarDayUTC(c.At); !c.At.IsZero() && (first.IsZero() || day.Before(first)) {
			first = day
		}
	}
	return first
}

// opening answers the page for the goals of a view that are not finished.
func (in look) opening(view View, shown []domain.Goal, members []domain.Member) (*Opening, error) {
	out := &Opening{}
	for _, m := range members {
		if m.ID == view.MemberID {
			out.Member = m.Name
		}
	}
	if view.AccountID != "" {
		return in.inAccount(view.AccountID, out)
	}
	var about, active, unknown []goalplan.Goal
	paused := false
	for _, goal := range shown {
		if !goal.IsFinancial() {
			continue
		}
		g, _ := in.Goal(goal.ID)
		about = append(about, g)
		switch {
		case g.Paused && !g.Reached():
			paused = true
		case !g.Known():
			unknown = append(unknown, g)
		case g.Active():
			active = append(active, g)
		}
	}
	if len(about) == 0 {
		out.Case, out.Count = OtherKinds, len(shown)
		for _, goal := range shown {
			if goals.EvaluateProgress(goal, in.tasks, in.Today).Complete {
				out.Done++
			}
		}
		return out, nil
	}
	if len(active)+len(unknown) == 0 {
		out.Case = AllReached
		if paused {
			out.Case = AllPaused
		}
		return out, nil
	}
	return out, in.month(out, about, active, unknown)
}

// month answers what the active goals still need this month.
func (in look) month(out *Opening, about, active, unknown []goalplan.Goal) error {
	var have, target, needs, debts, aside []money.Money
	parts := false
	for _, g := range active {
		have, target = append(have, g.Have), append(target, g.TargetAmount)
		parts = parts || g.Part != nil
		if in.forDebt(g.Goal) {
			debts = append(debts, g.Needs)
		} else {
			needs = append(needs, g.Needs)
		}
	}
	for _, g := range about {
		if _, pays := in.Debt(g.Goal); !pays { // what was paid off is not set aside
			aside = append(aside, g.Aside)
		}
	}
	total := func(amounts []money.Money) (kernel.Total, error) {
		sum, err := in.sum(amounts...)
		return lacks(sum, unknown), err
	}
	var err error
	if len(active) == 0 {
		out.Case = NoRate
		out.Amount, err = total(nil)
		return err
	}
	if !parts {
		out.Case = NoPlan
		if out.Amount, err = total(have); err == nil {
			out.Target, err = total(target)
		}
		return err
	}
	need, err := total(needs)
	if err != nil {
		return err
	}
	done, err := total(aside)
	if err != nil {
		return err
	}
	there, after, err := in.FreeForGoals()
	if err != nil {
		return err
	}
	out.Spendable = after.Amount
	if out.Debts, err = in.sum(debts...); err != nil {
		return err
	}
	every, err := need.Amount.Add(out.Debts.Amount)
	if err != nil {
		return err
	}
	if need.Amount.IsZero() {
		out.Case, out.Amount = Done, done
		return nil
	}
	need.Missing = slices.Concat(need.Missing, out.Debts.Missing, there.Missing)
	slices.Sort(need.Missing)
	need.Missing = slices.Compact(need.Missing)
	switch out.Amount, out.Free = need, there.Amount; {
	case every.Amount > there.Amount.Amount:
		out.Case = Lacking
		out.Amount.Amount, err = every.Sub(there.Amount)
	case done.Amount.Amount <= 0:
		out.Case = Open
	default:
		out.Case = Partly
	}
	return err
}

// inAccount answers a view that is about one account. All goals count there, whoever they belong to.
func (in look) inAccount(id string, out *Opening) (*Opening, error) {
	place, err := in.placeIn(id)
	if err != nil {
		return nil, err
	}
	out.Case, out.Account, out.Balance, out.Free = InAccount, place.name, place.room.Balance, place.free
	out.Amount = kernel.Total{Amount: place.room.Aside, Missing: place.room.Missing}
	if place.room.Aside.Amount > place.room.Balance.Amount {
		out.Case = OverAccount
	}
	return out, nil
}

// concerns finds what needs a decision about goals, worst first.
func (in look) concerns(shown []domain.Goal) ([]Concern, error) {
	var late, over, behind, short []Concern
	unrated := Concern{Kind: ConcernUnrated}
	asked := map[string]bool{}
	for _, goal := range shown {
		concern, err := in.concern(goal)
		if err != nil {
			return nil, err
		}
		switch {
		case concern == nil:
		case concern.Kind == ConcernLate:
			late = append(late, *concern)
		case in.short(goal.ID):
			short = append(short, *concern)
		default:
			behind = append(behind, *concern)
		}
		if g, ok := in.Goal(goal.ID); ok && !g.Known() {
			unrated.Count++
			unrated.Currencies = append(unrated.Currencies, g.Missing...)
		}
		for _, a := range goal.Allocations {
			if asked[a.AccountID] {
				continue
			}
			asked[a.AccountID] = true
			place, err := in.placeIn(a.AccountID)
			if err != nil {
				return nil, err
			}
			if place.known && place.room.Aside.Amount > place.room.Balance.Amount {
				over = append(over, Concern{Kind: ConcernOverbooked, AccountID: a.AccountID, Account: place.name, Amount: place.room.Aside, Free: place.room.Balance})
			}
		}
	}
	slices.SortStableFunc(late, func(a, b Concern) int { return a.Day.Compare(b.Day) })
	slices.SortFunc(over, func(a, b Concern) int {
		return cmp.Or(cmp.Compare(a.Account, b.Account), cmp.Compare(a.AccountID, b.AccountID))
	})
	if len(short) > 1 {
		together, err := in.wanting(len(short))
		if err != nil {
			return nil, err
		}
		short = []Concern{together}
	}
	out := slices.Concat(late, over, short, behind)
	if unrated.Count > 0 {
		slices.Sort(unrated.Currencies)
		unrated.Currencies = slices.Compact(unrated.Currencies)
		out = append(out, unrated)
	}
	return out[:min(len(out), mostConcerns)], nil
}

// short reports whether what is left in a month does not reach the part of an active goal.
func (in look) short(id string) bool {
	g, _ := in.Goal(id)
	return in.judged && g.Active() && g.Part != nil && in.gets[id].Amount < g.Asks().Amount
}

// wanting says that several goals want the same money.
func (in look) wanting(count int) (Concern, error) {
	var parts []money.Money
	for _, g := range in.Goals {
		if g.Active() && g.Part != nil {
			parts = append(parts, *g.Asks())
		}
	}
	total, err := in.sum(parts...)
	return Concern{Kind: ConcernShared, Count: count, Amount: total.Amount, Free: money.New(max(in.Left.Amount, 0), in.Left.Currency)}, err
}

// concern is what is wrong with one goal, or nil.
func (in look) concern(goal domain.Goal) (*Concern, error) {
	g, ok := in.Goal(goal.ID)
	if !ok {
		return nil, nil
	}
	standing, err := in.standing(goal)
	if err != nil {
		return nil, err
	}
	out := &Concern{GoalID: goal.ID, Goal: goal.Name, Day: dateutil.CalendarDayUTC(goal.TargetDate), BillID: billOf(goal)}
	switch standing {
	case Late:
		out.Kind, out.Amount = ConcernLate, g.ToGo
		if out.BillID != "" {
			return out, nil
		}
		path, err := in.going(g)
		if reached := path.month(); err == nil && !reached.IsZero() {
			out.NewDay = monthEnd(reached)
		}
		return out, err
	case Behind:
		out.Kind = ConcernBehind
		out.Amount, out.Free = in.needs(g)
		if goal.TargetDate.IsZero() {
			out.Day = time.Time{}
		}
		return out, nil
	}
	return nil, nil
}

// spot is an account as goals see it, also one that can no longer hold money for them.
type spot struct {
	name  string
	room  goalplan.Room
	free  money.Money
	known bool
}

func (in look) placeIn(id string) (spot, error) {
	if a, ok := in.Holder(id); ok {
		return spot{name: a.Name, room: a.Room, free: a.Free, known: true}, nil
	}
	account, ok := in.Account(id)
	if !ok {
		return spot{}, nil
	}
	balance, err := balanceOf(account, in.Transactions, in.Today)
	if err != nil {
		return spot{}, err
	}
	none := money.Zero(account.Currency)
	room, err := goalplan.NewRoom(account, balance, none, in.All, in.Rates)
	return spot{name: account.Name, room: room, free: none, known: true}, err
}

// places lists where the money of a view is. A finished goal of an older version can still have
// money set aside; it is shown, so that no money is out of sight.
func (in look) places(view View) ([]Place, error) {
	at := map[string]*Place{}
	amounts := map[string][]money.Money{}
	add := func(goal domain.Goal, accountID string, amount money.Money) {
		if !amount.IsPositive() {
			return
		}
		if at[accountID] == nil {
			at[accountID] = &Place{AccountID: accountID, Account: in.accountName(accountID)}
		}
		at[accountID].Goals = append(at[accountID].Goals, Share{GoalID: goal.ID, Goal: goal.Name, Amount: amount})
		amounts[accountID] = append(amounts[accountID], amount)
	}
	for _, goal := range in.All {
		if !goal.IsFinancial() || !view.shows(goal) {
			continue
		}
		for _, a := range goal.Allocations {
			if view.AccountID == "" || view.AccountID == a.AccountID {
				add(goal, a.AccountID, a.Amount)
			}
		}
		if view.AccountID == "" && !goal.Archived && in.SavedSomewhere(goal) {
			add(goal, "", inPlace(goal, ""))
		}
	}
	var out []Place
	for id, place := range at {
		if err := in.fill(place, amounts[id]); err != nil {
			return nil, err
		}
		out = append(out, *place)
	}
	slices.SortFunc(out, func(a, b Place) int {
		if (a.AccountID == "") != (b.AccountID == "") {
			return map[bool]int{true: 1, false: -1}[a.AccountID == ""]
		}
		return cmp.Or(cmp.Compare(a.Account, b.Account), cmp.Compare(a.AccountID, b.AccountID))
	})
	return out, nil
}

// fill adds up a place: an account in its currency, what is in none in the household's.
func (in look) fill(place *Place, amounts []money.Money) error {
	if place.AccountID == "" {
		var err error
		place.Amount, err = in.sum(amounts...)
		return err
	}
	spot, err := in.placeIn(place.AccountID)
	if err != nil {
		return err
	}
	if !spot.known {
		place.Amount, err = in.sum(amounts...)
		return err
	}
	if place.Amount, err = in.total(amounts, spot.room.Balance.Currency); err != nil {
		return err
	}
	place.Free = ptr(spot.free)
	left, err := spot.room.Unclaimed()
	if err != nil {
		return err
	}
	if left.IsNegative() {
		over, err := left.NegChecked()
		if err != nil {
			return err
		}
		place.Over = &over
	}
	return nil
}

// total adds up amounts in a currency.
func (in look) total(amounts []money.Money, code string) (kernel.Total, error) {
	sum, missing, err := goalplan.Sum(amounts, code, in.Rates)
	return kernel.Total{Amount: sum, Missing: missing}, err
}
