// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// maxIncomeMonths is the longest stretch an income can be averaged over.
const maxIncomeMonths = 12

// Rules is how the household budgets.
type Rules struct {
	Method Method
	Income Income
	// PoolLeftover adds what last month left in the budgets to this month's income.
	PoolLeftover bool
	// Sources are the categories income can come from.
	Sources []Choice
}

// Income says what income a plan counts on. Only what belongs to its Kind is used and saved; the
// rest is what was set before.
type Income struct {
	Kind IncomeKind
	// AtLeast is the smallest payment that counts as a paycheck.
	AtLeast money.Money
	// CategoryIDs are the ids of the categories that count for IncomeFrom, with those below them.
	CategoryIDs []string
	// Fixed is the monthly amount for FixedIncome.
	Fixed money.Money
	// Months is over how many complete months the income is averaged, 1 to 12. FixedIncome has none.
	Months int
}

// CategoryClass is how the flex method treats a spending category.
type CategoryClass struct {
	ID, Name string
	// Parent is the name of the category above it, if any.
	Parent string
	Class  Class
}

func (s service) Rules(ctx context.Context) (Rules, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Rules, error) {
		p, err := preferences(r)
		if err != nil {
			return Rules{}, err
		}
		household, err := kernel.Settings(r)
		if err != nil {
			return Rules{}, err
		}
		categories, err := kernel.List(r, kernel.Categories)
		if err != nil {
			return Rules{}, err
		}
		kind, months := incomeBasis(p)
		out := Rules{
			Method: Method(budgeting.ParseMethodology(household.BudgetMethodology)), PoolLeftover: p.BudgetRolloverLeftover,
			Income: Income{
				Kind: kind, Months: max(1, months), CategoryIDs: p.BudgetIncomeCategoryIDs,
				AtLeast: money.New(p.BudgetPaycheckMinMinor, household.BaseCurrency), Fixed: money.New(p.MonthlyIncomeMinor, household.BaseCurrency),
			},
		}
		for _, c := range categories {
			if c.Kind == domain.KindIncome {
				out.Sources = append(out.Sources, Choice{ID: c.ID, Name: c.Name})
			}
		}
		slices.SortFunc(out.Sources, byName)
		return out, nil
	})
}

func byName(a, b Choice) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) }

func (s service) SetIncome(ctx context.Context, income Income) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.setIncome", func(tx *kernel.Tx) error {
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		fields := map[string]any{"budgetIncomeMode": string(income.Kind)}
		var problems kernel.Problems
		if income.Kind != FixedIncome {
			fields["budgetIncomeAvgMonths"] = income.Months
			if income.Months < 1 || income.Months > maxIncomeMonths {
				problems.Add("months", ProblemMonths)
			}
		}
		switch income.Kind {
		case AllIncome:
		case FixedIncome:
			fields["monthlyIncomeMinor"] = income.Fixed.Amount
			if err := checkAmount(income.Fixed, household.BaseCurrency); err != nil {
				return err
			}
			if income.Fixed.IsZero() {
				problems.Add("amount", ProblemAmount)
			}
		case Paychecks:
			fields["budgetPaycheckMinMinor"] = income.AtLeast.Amount
			if err := checkAmount(income.AtLeast, household.BaseCurrency); err != nil {
				return err
			}
		case IncomeFrom:
			fields["budgetIncomeCategoryIds"] = income.CategoryIDs
			if len(income.CategoryIDs) == 0 {
				problems.Add("categories", ProblemCategory)
			}
			for _, id := range income.CategoryIDs {
				category, err := kernel.Require(tx, kernel.Categories, id)
				if err != nil {
					return err
				}
				if category.Kind != domain.KindIncome {
					problems.Add("categories", ProblemCategory)
				}
			}
		default:
			problems.Add("kind", ProblemIncome)
		}
		if err := problems.Err(); err != nil {
			return err
		}
		return setPreferences(tx, fields)
	})
}

func (s service) RemoveIncome(ctx context.Context) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.removeIncome", func(tx *kernel.Tx) error {
		p, err := preferences(tx)
		if err != nil || p.MonthlyIncomeMinor == 0 {
			return err
		}
		changes := map[string]any{"monthlyIncomeMinor": nil}
		if kind, _ := incomeBasis(p); kind == FixedIncome {
			changes["budgetIncomeMode"], changes["budgetIncomeAvgMonths"] = nil, nil
		}
		return setPreferences(tx, changes)
	})
}

func (s service) SetPoolLeftover(ctx context.Context, on bool) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.setPoolLeftover", func(tx *kernel.Tx) error {
		return setPreferences(tx, map[string]any{"budgetRolloverLeftover": on})
	})
}

func (s service) Classes(ctx context.Context) ([]CategoryClass, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]CategoryClass, error) {
		categories, err := kernel.List(r, kernel.Categories)
		if err != nil {
			return nil, err
		}
		names := make(map[string]string, len(categories))
		for _, c := range categories {
			names[c.ID] = c.Name
		}
		var out []CategoryClass
		for _, c := range categories {
			if c.Kind != domain.KindExpense {
				continue
			}
			class := Class(c.CategoryClass)
			if !c.CategoryClass.Valid() {
				class = Flexible
			}
			out = append(out, CategoryClass{ID: c.ID, Name: c.Name, Parent: names[c.ParentID], Class: class})
		}
		slices.SortFunc(out, func(a, b CategoryClass) int {
			return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Parent, b.Parent), cmp.Compare(a.ID, b.ID))
		})
		return out, nil
	})
}

func preferences(r kernel.Reader) (prefs.Prefs, error) {
	raw, _, err := kernel.Value(r, kernel.SettingValues, prefs.StorageKey)
	if err != nil {
		return prefs.Prefs{}, err
	}
	return prefs.Parse(raw)
}

// setPreferences changes single preferences and leaves all others as they are, those that this
// version does not know included. One that becomes nil is taken out.
func setPreferences(tx *kernel.Tx, changes map[string]any) error {
	raw, _, err := kernel.Value(tx, kernel.SettingValues, prefs.StorageKey)
	if err != nil {
		return err
	}
	fields := map[string]json.RawMessage{}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &fields); err != nil {
			return fmt.Errorf("read preferences: %w", err)
		}
	}
	for name, value := range changes {
		if value == nil {
			delete(fields, name)
			continue
		}
		if fields[name], err = json.Marshal(value); err != nil {
			return err
		}
	}
	text, err := json.Marshal(fields)
	if err != nil || string(text) == raw {
		return err
	}
	return kernel.SetValue(tx, kernel.SettingValues, prefs.StorageKey, string(text))
}
