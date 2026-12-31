// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

func (s service) Forms(ctx context.Context, day time.Time) ([]Form, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]Form, error) {
		in, err := s.view(r, day)
		if err != nil {
			return nil, err
		}
		budgets, err := kernelread.LiveBudgets(r)
		if err != nil {
			return nil, err
		}
		forms := make([]Form, len(budgets))
		for i, b := range budgets {
			if forms[i], err = form(r, b, in); err != nil {
				return nil, err
			}
		}
		return forms, nil
	})
}

func (s service) Form(ctx context.Context, id string, day time.Time) (Form, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Form, error) {
		in, err := s.view(r, day)
		if err != nil {
			return Form{}, err
		}
		b, err := kernel.Require(r, kernel.Budgets, id)
		if err != nil {
			return Form{}, err
		}
		if !b.EndedOn.IsZero() {
			return Form{}, kernel.ErrNotFound
		}
		return form(r, b, in)
	})
}

func form(r kernel.Reader, b domain.Budget, in calendar) (Form, error) {
	stamp, err := kernel.StampOf(r, kernel.Budgets, b.ID)
	if err != nil {
		return Form{}, err
	}
	b = b.WithBaseCurrency(in.base)
	period := b.Period
	if !period.Valid() {
		period = domain.PeriodMonthly
	}
	amount := b.Limit
	saving := b.IsSaving()
	if budgeting.Unusable(b) == nil {
		var err error
		if amount, err = in.standing(b); err != nil {
			return Form{}, err
		}
		period = budgeting.RhythmOn(b, in.of(b).day)
		saving = budgeting.DirectionOn(b, in.of(b).day).IsSaving()
	}
	mode := RolloverMode(budgeting.RolloverModeOn(b, in.of(b).day, in.method))
	out := Form{
		Draft: Draft{
			ID: b.ID, Name: b.Name, FormulaName: b.VarName, OwnerID: b.OwnerID,
			CategoryIDs: slices.Clone(b.TrackedCategoryIDs()), Tags: slices.Clone(b.TrackedTags),
			Period: Period(period), Amount: amount, Day: in.day, Saving: saving, Method: Method(b.Methodology),
			RolloverMode: mode, CarryOver: mode == RolloverCategory, CarryPeriods: b.RolloverCapPeriods, Note: b.Notes, Custom: cloneMap(b.Custom),
			Target: Target{Kind: TargetKind(b.TargetKind), Amount: b.TargetAmount, Date: b.TargetDate, GoalID: b.LinkedGoalID},
		},
		Stamp: stamp, CountsFrom: budgeting.AmountCounts(b, in.of(b).day, in.now, in.weekStart, in.payday), StandingCover: b.RecurringCover != nil,
	}
	if in.carries(b) {
		out.CarriesFrom = b.RolloverStart
	}
	if b.TargetSnoozed(in.now) {
		out.PausedUntil = b.TargetSnoozedUntil
	}
	return out, nil
}

// saved is what a draft is checked against and turned into a record with.
type saved struct {
	calendar
	budgets    []domain.Budget
	categories []domain.Category
	fields     []customfields.Def
	// lenient accepts a formula name that another budget has, for budgets the app proposed itself.
	lenient bool
}

func (s service) saved(tx kernel.Reader, day time.Time) (saved, error) {
	in, err := s.view(tx, day)
	if err != nil {
		return saved{}, err
	}
	out := saved{calendar: in}
	if out.budgets, err = kernelread.LiveBudgets(tx); err != nil {
		return saved{}, err
	}
	if out.categories, err = kernel.List(tx, kernel.Categories); err != nil {
		return saved{}, err
	}
	fields, err := kernel.List(tx, kernel.CustomFields)
	out.fields = customfields.Of(fields, "budget")
	return out, err
}

// record checks a draft and lays it over before, which is empty for a new budget. The amount and
// what depends on its history are left to the caller. The result names a category to create.
func (in saved) record(tx *kernel.Tx, d Draft, before domain.Budget) (domain.Budget, *domain.Category, error) {
	var problems kernel.Problems
	b := before
	b.ID, b.Name, b.VarName = d.ID, strings.TrimSpace(d.Name), strings.TrimSpace(d.FormulaName)
	b.Notes = strings.TrimSpace(d.Note)
	nextDir := domain.DirectionSpend
	if d.Saving {
		nextDir = domain.DirectionSave
	}
	if before.ID == "" {
		b.Direction = nextDir
	} else {
		b = budgeting.ChangeDirection(b, nextDir, in.day)
	}
	category, badCategory := in.setCounted(tx, &problems, &b, d, before)
	if b.Name == "" {
		b.Name = in.categoryName(b.CategoryID, category)
	}
	if err := setOwner(tx, &problems, &b, d.OwnerID); err != nil {
		return b, nil, err
	}
	if !domain.Period(d.Period).Valid() {
		problems.Add("period", ProblemPeriod)
	}
	b.Period = domain.Period(d.Period)
	_, dupConflict := kernel.Twin(kernel.Budgets, before, b, in.budgets, budgeting.SameScope)
	if before.ID != "" || b.CategoryID == "" {
		dupConflict = false
	}
	if b.Name == "" && !badCategory && (b.CategoryID != "" || len(b.TrackedTags) > 0) {
		problems.Add("name", ProblemName)
	} else if utf8.RuneCountInString(b.Name) > maxNameLen {
		problems.Add("name", problemNameTooLong, maxNameLen)
	} else if b.Name != "" && !dupConflict {
		if other, taken := kernel.Twin(kernel.Budgets, before, b, in.budgets, sameFormulaName); taken && !in.lenient {
			problems.Add("formulaName", ProblemFormulaName, other.Name)
		}
	}
	if string(d.Method) != before.Methodology && d.Method != "" && (d.Method == Flex || !budgeting.Methodology(d.Method).Valid()) {
		problems.Add("method", ProblemMethod)
	}
	b.Methodology = string(d.Method)
	if d.RolloverMode != "" && !domain.RolloverMode(d.RolloverMode).Valid() {
		problems.Add("rolloverMode", ProblemRolloverMode)
	}
	modeDay := in.day
	if before.ID != "" {
		modeDay = in.of(before).day
	}
	nextMode, modeChanged := resolveRolloverMode(d, before, modeDay, in.method)
	effectiveMode := nextMode
	if before.ID != "" && !modeChanged {
		effectiveMode = budgeting.RolloverModeOn(before, modeDay, in.method)
	}
	if d.Saving && effectiveMode == domain.RolloverPool {
		problems.Add("rolloverMode", ProblemRolloverMode)
	}
	b.RolloverCapPeriods = d.CarryPeriods
	if before.ID == "" {
		b.RolloverMode = nextMode
		b.Rollover = nextMode == domain.RolloverCategory
	} else if modeChanged {
		b = budgeting.ChangeRolloverMode(b, nextMode, modeDay, in.method, in.weekStart, in.payday)
	}
	if d.CarryPeriods < 0 {
		problems.Add("carryPeriods", ProblemCarryPeriods)
	}
	if err := in.setTarget(tx, &problems, &b, d, before); err != nil {
		return b, nil, err
	}
	if b.Custom = cloneMap(d.Custom); len(in.fields) > 0 {
		if issues := customfields.ValidateChanged(in.fields, b.Custom, before.Custom); len(issues) > 0 {
			problems.Add("custom", ProblemCustom, strings.Join(issues, " "))
		}
	}
	return b, category, problems.Err()
}

// categoryName is what a budget is called when nobody named it.
func (in saved) categoryName(id string, created *domain.Category) string {
	if created != nil && created.ID == id {
		return created.Name
	}
	for _, c := range in.categories {
		if c.ID == id {
			return c.Name
		}
	}
	return ""
}

func setOwner(tx *kernel.Tx, problems *kernel.Problems, b *domain.Budget, owner string) error {
	unchanged := b.OwnerID != "" && b.OwnerID == owner
	b.OwnerID, b.Scope = owner, domain.ScopeIndividual
	if owner == Shared {
		b.Scope = domain.ScopeShared
		return nil
	}
	_, exists, err := kernel.Get(tx, kernel.Members, owner)
	if err == nil && !exists && !unchanged {
		problems.Add("owner", ProblemOwner)
	}
	return err
}

const (
	maxNameLen         = 120
	problemNameTooLong = "categories.problem.nameTooLong"
)

// setCounted sets the categories and tags. What the budget counted before is kept even when the
// category is gone, so an unrelated edit does not fail.
func (in saved) setCounted(tx *kernel.Tx, problems *kernel.Problems, b *domain.Budget, d Draft, before domain.Budget) (*domain.Category, bool) {
	var create *domain.Category
	ids := slices.Clone(d.CategoryIDs)
	fromNew := false
	if name := strings.TrimSpace(d.NewCategory); name != "" {
		found, ok := existingCategory(in.categories, name)
		if !ok {
			if utf8.RuneCountInString(name) > maxNameLen {
				problems.Add("categories", problemNameTooLong, maxNameLen)
				return nil, true
			}
			// Never recreate a merged category ID as a new category named after its ID.
			if succ, err := kernel.Successor(tx, kernel.Categories.Table(), name); err == nil && succ != "" {
				problems.Add("categories", ProblemCategory)
				return nil, true
			}
			found = domain.Category{ID: d.ID + "-category", Name: name, Kind: domain.KindExpense}
			create = &found
		}
		ids = append([]string{found.ID}, ids...)
		fromNew = true
	}
	var counted []string
	var bad bool
	for _, id := range ids {
		if id == "" || slices.Contains(counted, id) {
			continue
		}
		counted = append(counted, id)
		if before.TracksCategory(id) || create != nil && create.ID == id {
			continue
		}
		i := slices.IndexFunc(in.categories, func(c domain.Category) bool { return c.ID == id })
		if i < 0 || !d.Saving && in.categories[i].Kind != domain.KindExpense {
			field := "categories"
			if fromNew || len(counted) > 1 {
				field = "also"
			}
			problems.Add(field, ProblemCategory)
			bad = true
			break
		}
	}
	b.CategoryID, b.CategoryIDs = "", nil
	if len(counted) > 0 {
		b.CategoryID = counted[0]
	}
	if len(counted) > 1 {
		b.CategoryIDs = counted
	}
	b.TrackedTags = cleanTags(d.Tags)
	if len(counted) == 0 && len(b.TrackedTags) == 0 {
		problems.Add("categories", ProblemCounts)
	}
	return create, bad
}

// existingCategory finds the category a typed name means: a top-level one first, then the only one
// of that name anywhere.
func existingCategory(categories []domain.Category, name string) (domain.Category, bool) {
	spending := slices.DeleteFunc(slices.Clone(categories), func(c domain.Category) bool { return c.Kind != domain.KindExpense })
	if c, ok := catname.FindSibling(spending, "", name); ok {
		return c, true
	}
	if all := catname.FindByName(spending, name); len(all) == 1 {
		return all[0], true
	}
	return domain.Category{}, false
}

func cleanTags(tags []string) []string {
	var out []string
	for _, tag := range tags {
		if tag = strings.TrimSpace(tag); tag != "" && !slices.Contains(out, tag) {
			out = append(out, tag)
		}
	}
	return out
}

func (in saved) setTarget(tx *kernel.Tx, problems *kernel.Problems, b *domain.Budget, d Draft, before domain.Budget) error {
	t := d.Target
	b.TargetKind, b.TargetAmount, b.TargetDate, b.LinkedGoalID = domain.TargetNone, money.Zero(d.Amount.Currency), time.Time{}, ""
	if t.Kind == NoTarget {
		if !before.HasTarget() {
			b.TargetKind, b.TargetAmount = before.TargetKind, before.TargetAmount
		}
		return nil
	}
	if !domain.TargetKind(t.Kind).Valid() {
		problems.Add("target", ProblemTarget)
		return nil
	}
	b.TargetKind, b.TargetAmount = domain.TargetKind(t.Kind), t.Amount
	if t.Kind == ByDate {
		b.LinkedGoalID = t.GoalID
		if !t.Date.IsZero() {
			b.TargetDate = dateutil.DayStart(t.Date)
		}
	}
	if before.TargetKind == b.TargetKind && before.TargetAmount == b.TargetAmount && before.LinkedGoalID == b.LinkedGoalID && before.TargetDate.Equal(b.TargetDate) {
		return nil
	}
	if b.LinkedGoalID != "" {
		if t.Amount.ExceedsMax() {
			problems.Add("targetAmount", ProblemTooLarge)
		}
		_, exists, err := kernel.Get(tx, kernel.Goals, b.LinkedGoalID)
		if err == nil && !exists {
			problems.Add("goal", ProblemGoal)
		}
		return err
	}
	if t.Amount.Amount <= 0 || t.Amount.Currency != d.Amount.Currency {
		problems.Add("targetAmount", ProblemTargetAmount)
	} else if t.Amount.ExceedsMax() {
		problems.Add("targetAmount", ProblemTooLarge)
	}
	if t.Kind == ByDate && b.TargetDate.IsZero() {
		problems.Add("targetDate", ProblemTargetDate)
	} else if t.Kind == ByDate {
		problems.CheckDay("targetDate", b.TargetDate)
	}
	return nil
}

func resolveRolloverMode(d Draft, before domain.Budget, day time.Time, method budgeting.Methodology) (domain.RolloverMode, bool) {
	if before.ID == "" {
		switch {
		case d.RolloverMode != "":
			return domain.RolloverMode(d.RolloverMode), true
		case d.CarryOver:
			return domain.RolloverCategory, true
		default:
			return domain.RolloverInherit, false
		}
	}
	wasEffective := budgeting.RolloverModeOn(before, day, method)
	wasCarry := wasEffective == domain.RolloverCategory
	switch {
	case d.RolloverMode != "" && domain.RolloverMode(d.RolloverMode) != wasEffective:
		return domain.RolloverMode(d.RolloverMode), true
	case d.CarryOver != wasCarry:
		if d.CarryOver {
			return domain.RolloverCategory, true
		}
		return domain.RolloverReset, true
	case d.RolloverMode == "":
		if wasEffective == domain.RolloverCategory || wasEffective == domain.RolloverPool {
			return domain.RolloverReset, true
		}
		return before.RolloverMode, false
	default:
		// RolloverMode matches what Form reported for this period; preserve
		// inherit/explicit state and history untouched.
		return before.RolloverMode, false
	}
}

func cloneMap(values map[string]any) map[string]any {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]any, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}
