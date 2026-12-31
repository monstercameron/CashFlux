// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/smoothing"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// picture is what the page shows, worked out from one snapshot of the records.
type picture struct {
	calendar
	// from is the first day in view, to the day after the last, which is how the packages behind
	// this one bound a period.
	from, to  time.Time
	member    string
	prefs     prefs.Prefs
	household settings.Settings
	figures   budgeting.ViewInput
	// bills say what is still due in figures.
	bills   *kernelread.BillsDue
	links   []domain.TxnLink
	members map[string]string // names by id
	// unratedBills are kept out of figures, so that one bill without an exchange rate does not take
	// the others with it.
	unratedBills []domain.Recurring
	// ratedTxns, unratedTxns, ratedMonth, and goalPaid are partitioned once per picture so spending,
	// income, pool, and every budget line avoid rescanning and copying the full ledger.
	ratedTxns   []domain.Transaction
	ratedMonth  []domain.Transaction
	unratedTxns []domain.Transaction
	goalPaid    []domain.Transaction
	hasGoalPaid bool
	// began is the first day of the records, and zero without any.
	began time.Time
	views []budgeting.ViewBudget
	// inPlan are the budgets of everyone that were part of the plan, all of them also the others.
	inPlan, all []domain.Budget
	// flexSpans excludes periods ending during Flex suspension from cumulative overflow-pool settlement.
	flexSpans []flexSpan
}

func (s service) Page(ctx context.Context, view View) (Page, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		p, err := s.picture(r, view)
		if err != nil {
			return Page{}, err
		}
		page := Page{From: p.from, To: lastDay(p.to), Base: p.base, Method: Method(p.method()), Phase: p.phase(), MemberID: p.member}
		page.Today, page.CanEdit = dateutil.DayStart(p.now), s.k.Allows(kernel.EditRecords)
		if page.Members, err = p.people(r); err != nil {
			return Page{}, err
		}
		page.Member = p.members[p.member]
		if p.method() == budgeting.MethodFlex {
			page.Members = nil
		}
		ids := make([]string, len(p.views))
		for i, v := range p.views {
			ids[i] = v.Budget.ID
		}
		if _, err := kernel.StampsOf(r, kernel.Budgets, ids); err != nil { // S6: all at once instead of one per budget
			return Page{}, err
		}
		for _, v := range p.views {
			line, err := p.line(r, v)
			if err != nil {
				return Page{}, err
			}
			page.Budgets = append(page.Budgets, line)
		}
		sortLines(page.Budgets, p.rates)
		if len(page.Budgets) == 0 {
			page.StartsOn = p.startsOn()
		}
		if err := p.totals(r, &page); err != nil {
			return Page{}, err
		}
		if page.Whole, err = p.whole(r, page); err != nil {
			return Page{}, err
		}
		poolAsOf := page.Today
		if page.Phase != Future && page.To.Before(poolAsOf) {
			poolAsOf = page.To
		}
		poolSnap, err := p.overflowPool(r, poolAsOf)
		if err != nil {
			return Page{}, err
		}
		page.OverflowPool = poolSnap.pool
		if page.OverflowPool != nil {
			for i := range page.OverflowPool.Currencies {
				cur := page.OverflowPool.Currencies[i].Currency
				page.OverflowPool.Currencies[i].CanCoverOver = slices.ContainsFunc(page.Budgets, func(l Line) bool {
					return !l.Ended && !l.Saving && !l.TrackingOnly && l.Limit.Currency == cur && l.Standing == OverLimit && l.By.IsPositive()
				})
			}
		}
		if err := p.opening(r, &page); err != nil {
			return Page{}, err
		}
		return page, s.concerns(r, p, &page)
	})
}

// people returns the members of the household by name and remembers their names.
func (p *picture) people(r kernel.Reader) ([]Choice, error) {
	members, err := kernel.List(r, kernel.Members)
	if err != nil {
		return nil, err
	}
	p.members = make(map[string]string, len(members))
	out := make([]Choice, len(members))
	for i, m := range members {
		out[i], p.members[m.ID] = Choice{ID: m.ID, Name: m.Name}, m.Name
	}
	slices.SortFunc(out, byName)
	return out, nil
}

// picture loads the records and works out the budgets that were part of the plan during a view.
func (s service) picture(r kernel.Reader, view View) (picture, error) {
	p, err := s.records(r, view)
	if err != nil {
		return picture{}, err
	}
	p.measureAll()
	return p, nil
}

// records is picture before any budget is worked out, for somebody who asks about one of them.
func (s service) records(r kernel.Reader, view View) (picture, error) {
	var problems kernel.Problems
	problems.CheckDay("from", view.From) // between years too far apart there are periods without end
	problems.CheckDay("to", view.To)
	if err := problems.Err(); err != nil {
		return picture{}, err
	}
	in, err := s.view(r, time.Time{})
	if err != nil {
		return picture{}, err
	}
	p := picture{calendar: in, from: dateutil.DayStart(view.From), to: dateutil.DayStart(view.To).AddDate(0, 0, 1), member: view.MemberID}
	if view.From.IsZero() || !p.to.After(p.from) {
		p.from, p.to = budgeting.PeriodRange(domain.PeriodMonthly, in.day, in.weekStart)
	}
	p.day = budgeting.ResolveViewPeriod(p.from, p.to, in.now, in.weekStart, in.payday).Anchor
	if p.member, err = in.member(r, view.MemberID); err != nil {
		return picture{}, err
	}
	if p.prefs, err = kernelread.Preferences(r); err != nil {
		return picture{}, err
	}
	if p.household, err = kernel.Settings(r); err != nil {
		return picture{}, err
	}
	if p.figures, p.bills, err = p.calendar.figuresWithBills(r); err != nil {
		return picture{}, err
	}
	if p.links, err = kernel.List(r, kernel.TxnLinks); err != nil {
		return picture{}, err
	}
	p.figures.ShowPrior = true
	p.figures.Recurring, p.unratedBills = budgeting.RatedRecurring(p.figures.Recurring, p.rates)
	p.partitionLedger()
	if p.all, err = kernelread.BudgetsWithRemoved(r); err != nil {
		return picture{}, err
	}
	p.inPlan, _ = split(p.all, p.started)
	p.began, _ = cashflow.FirstDay(p.figures.Transactions)
	return p, nil
}

// measureAll works out the budgets of the view.
func (p *picture) measureAll() {
	shown := budgeting.ViewBudgets(p.inPlan, p.member)
	periods := make([]budgeting.ViewPeriod, len(shown))
	spans := make([]budgeting.PeriodSpan, 0, len(shown)*2)
	for i, b := range shown {
		ownPeriod, _ := p.figures.Period.For(b, p.to)
		periods[i] = ownPeriod
		if budgeting.Unusable(b) != nil {
			continue
		}
		start, end := budgeting.RangeOn(b, ownPeriod.Anchor, p.weekStart, p.payday)
		spans = append(spans, budgeting.PeriodSpan{Start: start, End: end})
		prevStart, prevEnd := budgeting.RangeBefore(b, ownPeriod.Anchor, p.weekStart, p.payday)
		spans = append(spans, budgeting.PeriodSpan{Start: prevStart, End: prevEnd})
	}
	// Pre-slice every budget's current and prior windows in one pass over the ledger.
	p.figures.PeriodIndex = budgeting.BuildPeriodIndex(*p.figures.Ledger, spans)
	for i, b := range shown {
		own := p.figures
		own.Period = periods[i]
		p.views = append(p.views, p.measured(budgeting.WithDirectionOf(b, p.day), own))
	}
}

// member returns the member of a view. The flex method has one amount for the whole household, and somebody who is
// gone has no view, so everybody's is shown.
func (c calendar) member(r kernel.Reader, id string) (string, error) {
	if id == "" || c.method == budgeting.MethodFlex {
		return "", nil
	}
	_, there, err := kernel.Get(r, kernel.Members, id)
	if err != nil || !there {
		return "", err
	}
	return id, nil
}

// whose is member for a command that has read nothing yet. What a person does holds for the view that they saw.
func (s service) whose(r kernel.Reader, id string) (string, error) {
	in, err := s.view(r, time.Time{})
	if err != nil {
		return "", err
	}
	return in.member(r, id)
}

// measured evaluates a budget for a page or a drawer. The period before counts only when the records have all
// of it.
func (p picture) measured(b domain.Budget, in budgeting.ViewInput) budgeting.ViewBudget {
	if budgeting.Unusable(b) != nil {
		return budgeting.ViewBudget{Budget: b, Start: p.from, End: p.to, Valid: false}
	}
	v := budgeting.EvaluateViewBudget(b, in)
	start, _ := budgeting.RangeBefore(b, in.Period.Anchor, p.weekStart, p.payday)
	v.HasPrior = v.HasPrior && p.recorded(start)
	return v
}

// recorded reports whether the records have a period that starts on a day from that day on. What was spent in
// one they have only a part of, or nothing of, nobody can know.
func (p picture) recorded(start time.Time) bool { return cashflow.HasWhole(start, p.began) }

// started reports whether a budget is part of the plan of the view: it began before or during it
// and had not already ended before the view started.
func (p picture) started(b domain.Budget) bool {
	if !b.EndedOn.IsZero() && !p.from.Before(dateutil.DayStart(b.EndedOn)) {
		return false
	}
	_, ok := p.figures.Period.For(b, p.to)
	return ok
}

// startsOn returns the earliest start date among budgets visible to this member that begin after
// the current view, or zero if none do.
func (p picture) startsOn() time.Time {
	var first time.Time
	for _, b := range budgeting.ViewBudgets(p.all, p.member) {
		if p.started(b) || b.EffectiveFrom.IsZero() {
			continue
		}
		day := dateutil.DayStart(b.EffectiveFrom)
		if first.IsZero() || day.Before(first) {
			first = day
		}
	}
	return first
}

// lastDay returns the last day of a period that ends before a day.
func lastDay(before time.Time) time.Time { return before.AddDate(0, 0, -1) }

// split separates what passes a test from what does not.
func split[T any](all []T, test func(T) bool) (passed, failed []T) {
	for _, v := range all {
		if test(v) {
			passed = append(passed, v)
		} else {
			failed = append(failed, v)
		}
	}
	return passed, failed
}

// partitionLedger separates rated/unrated transactions and goal-funded transactions in one pass.
// When every transaction is rated (the common case), ratedTxns aliases the ledger without copying.
func (p *picture) partitionLedger() {
	all := *p.figures.Ledger
	unratedCount := 0
	for i := range all {
		if !p.rated(all[i].Amount.Currency) {
			unratedCount++
		}
		if all[i].GoalID != "" && strings.TrimSpace(all[i].GoalID) != "" {
			p.goalPaid = append(p.goalPaid, all[i])
		}
	}
	p.hasGoalPaid = len(p.goalPaid) > 0
	if unratedCount == 0 {
		p.ratedTxns = all
		for i := range all {
			if dateutil.InRange(all[i].Date, p.from, p.to) {
				p.ratedMonth = append(p.ratedMonth, all[i])
			}
		}
		return
	}
	p.ratedTxns = make([]domain.Transaction, 0, len(all)-unratedCount)
	p.unratedTxns = make([]domain.Transaction, 0, unratedCount)
	for i := range all {
		if p.rated(all[i].Amount.Currency) {
			p.ratedTxns = append(p.ratedTxns, all[i])
			if dateutil.InRange(all[i].Date, p.from, p.to) {
				p.ratedMonth = append(p.ratedMonth, all[i])
			}
		} else {
			p.unratedTxns = append(p.unratedTxns, all[i])
		}
	}
}

func (p picture) phase() Phase {
	today := dateutil.DayStart(p.now)
	switch {
	case !today.Before(p.to):
		return Past
	case today.Before(p.from):
		return Future
	}
	return Current
}

func (p picture) method() budgeting.Methodology {
	return p.calendar.method
}

func (p picture) methodOf(b domain.Budget) budgeting.Methodology {
	return p.calendar.method.Of(b)
}

// rated reports whether amounts in a currency can be converted.
func (c calendar) rated(code string) bool {
	_, err := c.rates.Convert(money.New(1, code), c.base)
	return !currency.NoRate(err)
}

// missing returns the currencies without an exchange rate, sorted and without repeats.
func (c calendar) missing(codes []string) []string {
	_, missing := split(codes, c.rated)
	slices.Sort(missing)
	return slices.Compact(missing)
}

var states = map[budgeting.State]State{
	budgeting.StateOK: OnTrack, budgeting.StateNear: Near, budgeting.StateOver: Over, budgeting.StateUnavailable: Unavailable,
}

func (p picture) line(r kernel.Reader, v budgeting.ViewBudget) (Line, error) {
	if v.CommitmentError != nil {
		return Line{}, v.CommitmentError // Bills without an exchange rate are not in it: this is an overflow.
	}
	line := p.figuresOf(v)
	line.OwnerName = p.members[line.OwnerID]
	if len(line.CategoryIDs) > 0 {
		line.Icon = p.icons()(line.CategoryIDs[0])
	}
	p.stand(&line)
	var err error
	if v.Valid {
		if err := fillLineCushion(&line); err != nil {
			return Line{}, err
		}
		if line.FromGoals, err = p.fromGoals(v); err != nil {
			return Line{}, err
		}
	}
	line.Stamp, err = kernel.StampOf(r, kernel.Budgets, line.ID)
	return line, err
}

func (p picture) figuresOf(v budgeting.ViewBudget) Line {
	b, st := v.Budget, v.Status
	line := Line{
		ID: b.ID, Name: b.Name, OwnerID: b.OwnerID, CategoryIDs: slices.Clone(b.TrackedCategoryIDs()), Tags: slices.Clone(b.TrackedTags),
		Period: Period(budgeting.RhythmOn(b, v.Start)), From: v.Start, To: lastDay(v.End), Saving: b.IsSaving(), TrackingOnly: b.TrackingOnly, Method: Method(p.methodOf(b)),
		RolloverMode: RolloverMode(budgeting.RolloverModeOn(b, v.Start, p.calendar.method)),
		PoolCovered:  money.New(b.PoolCoverIn(v.Start), b.WithBaseCurrency(p.base).Limit.Currency),
		OnlyOwner:    b.Scope == domain.ScopeIndividual,
		State:        Unavailable, JustStarted: v.Early, Covered: v.Covered, CarryStartAssumed: v.Rollover.StartAssumed, Ended: !b.EndedOn.IsZero(),
	}
	if v.Rollover.StartAssumed && len(v.Rollover.Prior) > 0 {
		line.CarryAssumedFrom = v.Rollover.Prior[0].Start
		_, end := budgeting.RangeOn(b, line.CarryAssumedFrom, p.weekStart, p.payday)
		line.CarryAssumedTo = lastDay(end)
	}
	if !v.Valid {
		if budgeting.Unusable(b) != nil {
			line.Unusable = true
			return line
		}
		line.Missing = p.figures.Unrated(v)
		return line
	}
	none := money.Zero(st.Limit.Currency)
	stands := st.Stands()
	line.State, line.Percent = states[stands.State], stands.Percent
	line.Base, line.Raised = st.Base, money.New(v.Boost, none.Currency)
	line.Limit, line.Spent, line.Left = st.Limit, st.Spent, st.Remaining
	line.CarriedIn, line.ProjectedOver = none, none
	if v.HasCarry {
		line.CarriedIn = v.Carry
	}
	if v.PaceOver.IsPositive() {
		line.ProjectedOver = v.PaceOver
	}
	line.PerDay = money.New(v.RestPerDay, none.Currency)
	line.BillsDue, line.PaidByTransfer, line.SetAside, line.Free = kernel.Total{Amount: none}, none, none, st.Remaining
	if !b.IsSaving() {
		line.BillsDue.Amount, line.PaidByTransfer, line.Free = v.Committed.Required, v.Committed.PaidByTransfer, v.FreeAfterCommitted
		if v.Committed.SetAside.IsPositive() {
			line.SetAside = v.Committed.SetAside
		}
		for _, bill := range v.Committed.Items {
			var whole money.Money
			due := bill.Due
			if bill.Smoothed {
				whole = p.wholeBill(bill.RecurringID, bill.Amount.Currency)
				due = p.nextOpenDue(bill.RecurringID, due)
			}
			line.Bills = append(line.Bills, Bill{RecurringID: bill.RecurringID, Name: bill.Label, Amount: bill.Amount, Interest: bill.Interest, Due: due, SetAside: bill.Smoothed, Whole: whole})
		}
		line.Landings = p.landings(v)
	}
	p.addUnratedBills(&line, v)
	if v.HasPrior {
		line.Previous = &Previous{Limit: v.Prior.Limit, Spent: v.Prior.Stands().Spent}
	}
	return line
}

// wholeBill returns the full amount of a recurring bill converted into base, or zero if missing or unrated.
func (p picture) wholeBill(id, base string) money.Money {
	rec, ok := p.recurringByID(id)
	if !ok {
		return money.Money{}
	}
	whole, err := p.rates.Convert(rec.Amount.Abs(), base)
	if err != nil {
		return money.Money{}
	}
	return whole
}

// setAsideInItsCurrency returns what the days of a budget put aside for a bill, in the currency of the bill.
func setAsideInItsCurrency(bill domain.Recurring, v budgeting.ViewBudget) (money.Money, error) {
	fund, err := smoothing.FundOf(bill, v.End, func(asked money.Money) (int64, error) {
		if asked.Currency != bill.Amount.Currency {
			return 0, money.ErrCurrencyMismatch
		}
		size, err := asked.AbsChecked()
		return size.Amount, err
	})
	if err != nil {
		return money.Money{}, err
	}
	part, err := fund.In(v.Start, v.End, nil)
	return money.New(part.Amount, bill.Amount.Currency), err
}

// addUnratedBills names the bills that cannot be added up, in their own currency.
func (p picture) addUnratedBills(line *Line, v budgeting.ViewBudget) {
	if v.Budget.IsSaving() {
		return
	}
	var codes []string
	for _, bill := range p.unratedBills {
		if !bill.Active() && !bill.EverSpread() || !budgeting.CountsBill(v.Budget, bill, p.figures.Accounts, v.Covers) || txnclassify.PaysArchived(bill, p.figures.Accounts) {
			continue
		}
		amount, due := bill.Amount.Abs(), smoothing.NextFrom(bill, v.Start)
		if bill.Smooths() {
			part, err := setAsideInItsCurrency(bill, v)
			if err == nil && part.IsZero() {
				continue
			}
			if err == nil {
				amount = part
			} // else more than an amount can hold: the whole bill is named, and the total stays incomplete
		} else if due.IsZero() || !due.Before(v.End) {
			continue
		}
		var whole money.Money
		if bill.Smooths() {
			whole = bill.Amount.Abs()
		}
		line.Bills = append(line.Bills, Bill{RecurringID: bill.ID, Name: bill.Label, Amount: amount, Due: due, SetAside: bill.Smooths(), Whole: whole})
		codes = append(codes, bill.Amount.Currency)
	}
	line.BillsDue.Missing = p.missing(codes)
}

// noRateIn names the currency of a transfer that paid a bill and cannot be converted.
func noRateIn(err error) []string {
	if noRate := (*budgeting.NoRateError)(nil); errors.As(err, &noRate) {
		return []string{noRate.Currency}
	}
	return nil
}

// counts reports whether a budget may count a transaction, whatever its day.
func counts(v budgeting.ViewBudget, t domain.Transaction) bool {
	return v.Budget.TracksAnyTag(t.Tags) || v.Covers[t.CategoryID] ||
		slices.ContainsFunc(t.Splits, func(part domain.CategorySplit) bool { return v.Covers[part.CategoryID] })
}
