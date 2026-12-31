// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the budgets area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) do(ctx context.Context, name string, plan func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: plan})
}

func (s service) Add(ctx context.Context, draft Draft) (Added, error) {
	var category string
	receipt, err := s.do(ctx, "budgets.add", func(tx *kernel.Tx) error {
		in, err := s.saved(tx, draft.Day)
		if err != nil {
			return err
		}
		category, err = in.add(tx, draft)
		return err
	})
	if err != nil {
		return Added{}, err
	}
	return Added{Receipt: receipt, Category: category}, nil
}

// add stages a new budget and returns the name of the category made for it.
func (in *saved) add(tx *kernel.Tx, draft Draft) (string, error) {
	b, category, err := in.record(tx, draft, domain.Budget{})
	var problems kernel.Problems
	var invalid *kernel.InvalidError
	if err != nil {
		if !errors.As(err, &invalid) {
			return "", err
		}
		for _, p := range invalid.Problems {
			problems.Add(p.Field, p.Code, p.Args...)
		}
	}
	if b.Limit = draft.Amount; b.Limit.Currency == "" {
		problems.Add("amount", ProblemCurrency, in.base)
	} else if !b.Limit.IsPositive() {
		problems.Add("amount", ProblemAmount)
	} else if b.Limit.ExceedsMax() {
		problems.Add("amount", ProblemTooLarge)
	}
	if err == nil {
		b.Period = domain.Period(draft.Period)
		if b.CategoryID != "" {
			if other, ok := kernel.Twin(kernel.Budgets, domain.Budget{}, b, in.budgets, budgeting.SameScope); ok {
				if !other.EffectiveFrom.IsZero() && dateutil.DayStart(other.EffectiveFrom).After(in.day) {
					problems.Add("categories", ProblemStartsLater, other.Name, dateutil.DayStart(other.EffectiveFrom))
				} else {
					problems.Add("categories", ProblemDuplicate)
				}
			}
		}
	}
	if err := problems.Err(); err != nil {
		return "", err
	}
	begins := in.day
	if month := dateutil.MonthStart(in.day); month.After(in.now) {
		begins = budgeting.AmountStart(b, in.day, in.weekStart, in.payday) // Planned for a later month, it stays out of this one.
	}
	b = budgeting.StartBudget(b, begins, in.weekStart, in.payday)
	b.EffectiveFrom = b.RolloverStart
	if err := kernel.Create(tx, kernel.Budgets, b); err != nil {
		return "", err
	}
	in.budgets = append(in.budgets, b)
	if category == nil {
		return "", nil
	}
	in.categories = append(in.categories, *category)
	return category.Name, kernel.Create(tx, kernel.Categories, *category)
}

func (s service) StartNow(ctx context.Context, day time.Time) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.startNow", func(tx *kernel.Tx) error {
		in, err := s.saved(tx, day)
		if err != nil {
			return err
		}
		for _, b := range in.budgets {
			if !dateutil.DayStart(b.EffectiveFrom).After(in.day) {
				continue
			}
			if b, err = budgeting.StartEarlier(b, in.day, in.weekStart, in.payday); err != nil {
				return err
			}
			if err := kernel.Put(tx, kernel.Budgets, b); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s service) Edit(ctx context.Context, edit Edit) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.edit", func(tx *kernel.Tx) error {
		before, err := kernel.RequireStamp(tx, kernel.Budgets, edit.ID, edit.Stamp)
		if err != nil {
			return err
		}
		if !before.EndedOn.IsZero() {
			return kernel.ErrNotFound
		}
		in, err := s.saved(tx, edit.Day)
		if err != nil {
			return err
		}
		before = before.WithBaseCurrency(in.base)
		edit.NewCategory = ""
		b, _, err := in.record(tx, edit.Draft, before)
		if err != nil {
			return err
		}
		b, err = in.of(before).withAmount(b, before, domain.Period(edit.Period), edit.Amount)
		if err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Budgets, b)
	})
}

// withAmount gives b, whose history is still that of before, its period and amount.
func (in calendar) withAmount(b, before domain.Budget, period domain.Period, amount money.Money) (domain.Budget, error) {
	unusable := budgeting.Unusable(before) != nil
	var current money.Money
	var err error
	if unusable {
		current = before.Limit
	} else if current, err = in.standing(before); err != nil {
		return b, err
	}
	changed, rhythm := amount != current, budgeting.RhythmOn(before, in.day)
	if unusable {
		changed = true
	}
	var problems kernel.Problems
	switch {
	case amount.Currency != before.Limit.Currency:
		problems.Add("amount", ProblemCurrency, before.Limit.Currency)
	case amount.IsNegative(), amount.IsZero() && (changed || period != rhythm) && !before.TrackingOnly:
		problems.Add("amount", ProblemAmount)
	case amount.ExceedsMax():
		problems.Add("amount", ProblemTooLarge)
	}
	if err := problems.Err(); err != nil {
		return b, err
	}
	if unusable {
		b = repairUnusable(b, period, amount)
		if !b.Rollover {
			return b, nil
		}
		return in.changeCarry(b, b, in.carries(b))
	}
	b.Period = before.Period
	if period != rhythm {
		if b, err = budgeting.ChangePeriod(b, period, amount.Amount, in.day, in.now, in.weekStart, in.payday); err != nil {
			return b, err
		}
	} else if changed {
		if b, err = in.newAmount(b, amount.Amount); err != nil {
			return b, err
		}
	}
	return in.changeCarry(b, before, in.carries(before))
}

// repairUnusable drops unreadable periods, directions, history dates, covers, and out-of-range
// limits so saving the edit form leaves a usable budget with the chosen period and amount.
func repairUnusable(b domain.Budget, period domain.Period, amount money.Money) domain.Budget {
	b.Period, b.Limit = period, amount
	if b.Direction != "" && b.Direction != domain.DirectionSpend && b.Direction != domain.DirectionSave {
		b.Direction = domain.DirectionSpend
	}
	if len(b.PeriodHistory) > 0 {
		clean := make(map[string]domain.Period, len(b.PeriodHistory))
		for day, p := range b.PeriodHistory {
			if _, err := time.Parse(dateutil.Layout, day); err == nil && p.Valid() {
				clean[day] = p
			}
		}
		if len(clean) == 0 {
			clean = nil
		}
		b.PeriodHistory = clean
	}
	if len(b.DirectionHistory) > 0 {
		clean := make(map[string]domain.BudgetDirection, len(b.DirectionHistory))
		for day, dir := range b.DirectionHistory {
			if _, err := time.Parse(dateutil.Layout, day); err == nil && (dir == "" || dir == domain.DirectionSpend || dir == domain.DirectionSave) {
				clean[day] = dir
			}
		}
		if len(clean) == 0 {
			clean = nil
		}
		b.DirectionHistory = clean
	}
	if len(b.PeriodCovers) > 0 {
		clean := make(map[string]map[string]int64, len(b.PeriodCovers))
		for day, covers := range b.PeriodCovers {
			if _, err := time.Parse(dateutil.Layout, day); err != nil {
				continue
			}
			inner := make(map[string]int64, len(covers))
			for other, v := range covers {
				if v != 0 && money.Keepable(v) {
					inner[other] = v
				}
			}
			if len(inner) > 0 {
				clean[day] = inner
			}
		}
		if len(clean) == 0 {
			clean = nil
		}
		b.PeriodCovers = clean
	}
	if len(b.CarriedUntil) > 0 {
		clean := make(map[string]domain.CarriedOver, len(b.CarriedUntil))
		for day, was := range b.CarriedUntil {
			if _, err := time.Parse(dateutil.Layout, day); err == nil && was.CapPeriods >= 0 {
				clean[day] = was
			}
		}
		if len(clean) == 0 {
			clean = nil
		}
		b.CarriedUntil = clean
	}
	b.LimitHistory = cleanAmounts(b.LimitHistory)
	b.ReleasedCarry = cleanAmounts(b.ReleasedCarry)
	return b
}

func cleanAmounts(values map[string]int64) map[string]int64 {
	if len(values) == 0 {
		return nil
	}
	clean := make(map[string]int64, len(values))
	for day, v := range values {
		if _, err := time.Parse(dateutil.Layout, day); err == nil && money.Keepable(v) {
			clean[day] = v
		}
	}
	if len(clean) == 0 {
		return nil
	}
	return clean
}

func hasEndedMonth(b domain.Budget, today time.Time) bool {
	month := dateutil.MonthStart(dateutil.DayStart(today))
	return b.EffectiveFrom.IsZero() || dateutil.DayStart(b.EffectiveFrom).Before(month)
}

func (s service) Remove(ctx context.Context, id string, stamp kernel.Stamp) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.remove", func(tx *kernel.Tx) error {
		b, err := kernel.RequireStamp(tx, kernel.Budgets, id, stamp)
		if err != nil {
			return err
		}
		if !b.EndedOn.IsZero() {
			return kernel.ErrNotFound
		}
		if ended, err := hasEndedPeriod(tx, b, tx.Today()); err != nil {
			return err
		} else if !ended {
			if err := Forget(tx, id); err != nil {
				return err
			}
			_, err = kernel.Delete(tx, kernel.Budgets, id)
			return err
		}
		in, err := s.view(tx, tx.Today())
		if err != nil {
			return err
		}
		if b, err = reverseOwnCoversAndPool(tx, b, in); err != nil {
			return err
		}
		month := dateutil.MonthStart(dateutil.DayStart(tx.Today()))
		if releaseEligible(b, month, dateutil.AddMonths(month, 1)) && in.carries(b) {
			b = budgeting.StopCarry(b, b, in.of(b).day, in.weekStart, in.payday)
		}
		b.EndedOn = month
		if err := kernel.Put(tx, kernel.Budgets, b); err != nil { // first, because Activity names what is written first
			return err
		}
		if err := errors.Join(Forget(tx, id), reverseCovers(tx, id, tx.Today())); err != nil {
			return err
		}
		return kernel.LetGo(tx, kernel.Budgets.Table(), id, "")
	})
}

func (s service) RemoveWithHistory(ctx context.Context, id string, stamp kernel.Stamp) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.removeWithHistory", func(tx *kernel.Tx) error {
		b, err := kernel.RequireStamp(tx, kernel.Budgets, id, stamp)
		if err != nil {
			return err
		}
		if err := errors.Join(Forget(tx, id), reverseCovers(tx, id, tx.Today()), removeBudgetPoolDraws(tx, id)); err != nil {
			return err
		}
		if _, err := kernel.Delete(tx, kernel.Budgets, id); err != nil {
			return err
		}
		return s.checkPoolAfterRemoval(tx, b)
	})
}

// reverseOwnCovers undoes every non-permanent Cover leg on b with a live partner whose period
// touches the running month or later, so recordRemovedCarry matches reverseCovers.
func reverseOwnCovers(tx *kernel.Tx, b domain.Budget, today time.Time) (domain.Budget, error) {
	if len(b.PeriodCovers) == 0 {
		return b, nil
	}
	month := dateutil.MonthStart(dateutil.DayStart(today))
	prefs, err := kernelread.Preferences(tx)
	if err != nil {
		return b, err
	}
	weekStart, payday := prefs.WeekStartWeekday(), prefs.PayAnchor()
	all, err := kernel.List(tx, kernel.Budgets)
	if err != nil {
		return b, err
	}
	live := make(map[string]bool, len(all))
	for _, other := range all {
		if other.ID != b.ID && other.EndedOn.IsZero() {
			live[other.ID] = true
		}
	}
	for _, key := range slices.Sorted(maps.Keys(b.PeriodCovers)) {
		start, err := time.Parse(time.DateOnly, key)
		if err != nil {
			continue
		}
		_, end := budgeting.RangeOn(b, start, weekStart, payday)
		if !end.After(month) {
			continue
		}
		for _, partner := range slices.Sorted(maps.Keys(b.PeriodCovers[key])) {
			if !live[partner] {
				continue
			}
			b, _, err = reverseCoverLeg(b, key, start, partner)
			if err != nil {
				return b, err
			}
		}
	}
	return b, nil
}

// reverseCovers undoes every non-permanent Cover leg on remaining budgets whose period touches
// the running month or later, keeping past-only periods untouched and the running month balanced.
func reverseCovers(tx *kernel.Tx, id string, today time.Time) error {
	month := dateutil.MonthStart(dateutil.DayStart(today))
	prefs, err := kernelread.Preferences(tx)
	if err != nil {
		return err
	}
	weekStart, payday := prefs.WeekStartWeekday(), prefs.PayAnchor()
	all, err := kernel.List(tx, kernel.Budgets)
	if err != nil {
		return err
	}
	for _, other := range all {
		if other.ID == id || !other.EndedOn.IsZero() || len(other.PeriodCovers) == 0 {
			continue
		}
		changed := false
		for _, key := range slices.Sorted(maps.Keys(other.PeriodCovers)) {
			start, err := time.Parse(time.DateOnly, key)
			if err != nil {
				continue
			}
			_, end := budgeting.RangeOn(other, start, weekStart, payday)
			if !end.After(month) {
				continue
			}
			var did bool
			if other, did, err = reverseCoverLeg(other, key, start, id); err != nil {
				return err
			}
			changed = changed || did
		}
		if changed {
			if err := kernel.Put(tx, kernel.Budgets, other); err != nil {
				return err
			}
		}
	}
	return nil
}

func reverseCoverLeg(b domain.Budget, key string, start time.Time, partner string) (domain.Budget, bool, error) {
	delta := b.PeriodCovers[key][partner]
	if delta == 0 {
		return b, false, nil
	}
	boost := b.PeriodBoosts[key]
	otherCovers, ok := otherCoverSum(b.PeriodCovers[key], partner)
	if !money.Keepable(delta) || !ok || (boost == 0 && otherCovers == 0) {
		return dropCoverNote(b, key, partner), true, nil
	}
	var err error
	if b, err = b.WithPeriodMoveChecked(start, -delta); err != nil {
		return b, false, err
	}
	if b, err = b.WithPeriodCover(start, partner, -delta); err != nil {
		return b, false, err
	}
	return b, true, nil
}

func otherCoverSum(covers map[string]int64, exclude string) (int64, bool) {
	var sum int64
	for otherID, amt := range covers {
		if otherID == exclude {
			continue
		}
		if !money.Keepable(amt) {
			return 0, false
		}
		next, err := money.Add(sum, amt)
		if err != nil {
			return 0, false
		}
		sum = next
	}
	return sum, true
}

func dropCoverNote(b domain.Budget, key, id string) domain.Budget {
	covers := maps.Clone(b.PeriodCovers)
	inner := maps.Clone(covers[key])
	delete(inner, id)
	if len(inner) == 0 {
		delete(covers, key)
	} else {
		covers[key] = inner
	}
	if len(covers) == 0 {
		covers = nil
	}
	b.PeriodCovers = covers
	return b
}

// Forget takes a budget that is being deleted out of everything that refers to it.
func Forget(tx *kernel.Tx, id string) error {
	budgets, err := kernel.List(tx, kernel.Budgets)
	if err != nil {
		return err
	}
	for _, b := range budgets {
		if b.RecurringCover == nil || !b.EndedOn.IsZero() {
			continue
		}
		cover := *b.RecurringCover
		cover.Sources = slices.DeleteFunc(slices.Clone(cover.Sources), func(s domain.CoverShare) bool { return s.BudgetID == id })
		if len(cover.Sources) == len(b.RecurringCover.Sources) {
			continue
		}
		if b.RecurringCover = &cover; len(cover.Sources) == 0 {
			b.RecurringCover = nil
		}
		if err := kernel.Put(tx, kernel.Budgets, b); err != nil {
			return err
		}
	}
	allGoals, err := goalbook.All(tx, tx.Today())
	if err != nil {
		return err
	}
	for _, goal := range allGoals {
		if !slices.Contains(goal.BudgetIDs, id) {
			continue
		}
		goal.BudgetIDs = slices.DeleteFunc(slices.Clone(goal.BudgetIDs), func(other string) bool { return other == id })
		if err := goalbook.Put(tx, goal); err != nil {
			return err
		}
	}
	tasks, err := kernel.List(tx, kernel.Tasks)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if task.RelatedType != domain.RelatedBudget || task.RelatedID != id {
			continue
		}
		task.RelatedType, task.RelatedID = domain.RelatedNone, ""
		if err := kernel.Put(tx, kernel.Tasks, task); err != nil {
			return err
		}
	}
	return nil
}

func (s service) PauseTarget(ctx context.Context, id string, paused bool) (kernel.Receipt, error) {
	return s.change(ctx, "budgets.pauseTarget", id, func(tx *kernel.Tx, b domain.Budget) (domain.Budget, error) {
		b.TargetSnoozedUntil = time.Time{}
		if paused {
			b.TargetSnoozedUntil = dateutil.AddMonthsClamped(tx.Today(), 1)
		}
		return b, nil
	})
}

func (s service) StartCarryOver(ctx context.Context, id string, day time.Time) (kernel.Receipt, error) {
	return s.change(ctx, "budgets.startCarryOver", id, func(tx *kernel.Tx, b domain.Budget) (domain.Budget, error) {
		in, err := s.view(tx, day)
		if err != nil {
			return b, err
		}
		if dateutil.DayStart(in.day).After(dateutil.DayStart(in.now)) {
			var problems kernel.Problems
			problems.Add("day", ProblemFutureDay)
			return b, problems.Err()
		}
		start := in.of(b).start(b)
		txns, err := kernel.List(tx, kernel.Transactions)
		if err != nil {
			return b, err
		}
		earliest := time.Time{}
		if first, ok := cashflow.FirstDay(txns); ok {
			earliest = first
		}
		if !b.EffectiveFrom.IsZero() {
			eff := dateutil.DayStart(b.EffectiveFrom)
			if earliest.IsZero() || eff.Before(earliest) {
				earliest = eff
			}
		}
		if !earliest.IsZero() && start.Before(earliest) {
			start, _ = budgeting.RangeOn(b, earliest, in.weekStart, in.payday)
		}
		b.RolloverStart = start
		return b, nil
	})
}

func (s service) StopStandingCover(ctx context.Context, id string) (kernel.Receipt, error) {
	return s.change(ctx, "budgets.stopStandingCover", id, func(_ *kernel.Tx, b domain.Budget) (domain.Budget, error) {
		b.RecurringCover = nil
		return b, nil
	})
}

// change sets something on one budget that does not depend on what the person saw.
func (s service) change(ctx context.Context, name, id string, change func(*kernel.Tx, domain.Budget) (domain.Budget, error)) (kernel.Receipt, error) {
	return s.do(ctx, name, func(tx *kernel.Tx) error {
		b, err := kernel.Require(tx, kernel.Budgets, id)
		if err != nil {
			return err
		}
		if !b.EndedOn.IsZero() {
			return kernel.ErrNotFound
		}
		if b, err = change(tx, b); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Budgets, b)
	})
}
