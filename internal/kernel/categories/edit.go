// SPDX-License-Identifier: MIT

package categories

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/caticon"
	"github.com/monstercameron/CashFlux/internal/plainname"
	"github.com/monstercameron/CashFlux/internal/schedulec"
)

func (s service) Form(ctx context.Context, id, partOfID string) (Form, error) {
	out, err := query(ctx, s, func(b *books) (Form, error) {
		out := Form{Draft: Draft{Kind: Spending}, CanEdit: s.k.Allows(kernel.EditRecords), Glyphs: caticon.Names()}
		for _, line := range schedulec.Form(b.today.Year()) {
			out.TaxLines = append(out.TaxLines, TaxLine{Key: line.Key, Number: line.Code})
		}
		if id == "" {
			if b.exists(partOfID) {
				out.Draft.PartOfID, out.Draft.Kind = partOfID, kindOf(b.byID[partOfID])
			}
			return out, nil
		}
		c, ok := b.byID[id]
		if !ok {
			return Form{}, kernel.ErrNotFound
		}
		stamp, err := kernel.StampOf(b.r, kernel.Categories, id)
		out.Draft = Draft{
			ID: id, Stamp: stamp, Name: c.Name, Kind: kindOf(c), PartOfID: b.parent[id],
			Deductible: deducts(c), TaxLine: string(c.TaxLine), Icon: caticon.Clean(c.Icon),
			Need: needOf(c),
		}
		return out, err
	})
	if err != nil {
		return Form{}, err
	}
	// Nothing is proposed for a category that is not there yet, or whose glyph somebody chose.
	out.CanAsk = id != "" && out.Draft.Icon == "" && s.canAsk(ctx)
	return out, nil
}

func (s service) TryEdit(ctx context.Context, draft Draft) (EditEffects, error) {
	return query(ctx, s, func(b *books) (EditEffects, error) {
		old, ok := b.byID[draft.ID]
		if !ok || draft.Kind != Spending && draft.Kind != Income {
			return EditEffects{}, nil
		}
		before, after := map[string]bool{}, map[string]bool{}
		mark := func(was, is domain.Category) { before[was.ID], after[is.ID] = deducts(was), deducts(is) }
		mark(old, filled(old, draft))
		var out EditEffects
		for _, c := range b.along(old, draft.Kind) {
			mark(b.byID[c.ID], c)
			out.Along = append(out.Along, c.Name)
		}
		var err error
		if out.Tax, err = b.shift(before, after); err != nil {
			return EditEffects{}, err
		}
		afterCats := b.afterEdit(old, draft)
		sameBudget := func(bud domain.Budget) (domain.Budget, error) { return bud, nil }
		if out.Double, err = doubleBudgets(b, afterCats, sameBudget); err != nil {
			return EditEffects{}, err
		}
		if out.Earlier, err = earlierBudgets(b, afterCats, nil, nil, sameBudget); err != nil {
			return EditEffects{}, err
		}
		return out, nil
	})
}

func (s service) Add(ctx context.Context, draft Draft) (kernel.Receipt, error) {
	return s.change(ctx, "add", func(tx *kernel.Tx, b *books) error {
		if strings.TrimSpace(draft.ID) == "" || !utf8.ValidString(draft.ID) {
			return refuse("id", ProblemName)
		}
		if err := b.check(draft, nil); err != nil {
			return err
		}
		return kernel.Create(tx, kernel.Categories, filled(domain.Category{ID: draft.ID}, draft))
	})
}

func (s service) Edit(ctx context.Context, draft Draft) (kernel.Receipt, error) {
	return s.change(ctx, "edit", func(tx *kernel.Tx, b *books) error {
		old, err := kernel.RequireStamp(tx, kernel.Categories, draft.ID, draft.Stamp)
		if err != nil {
			return err
		}
		if err := b.check(draft, &old); err != nil {
			return err
		}
		next := filled(old, draft)
		for _, c := range append(b.along(old, draft.Kind), next) {
			if err := kernel.Put(tx, kernel.Categories, c); err != nil {
				return err
			}
		}
		if old.Name != next.Name && uniqueCategoryName(b.all, old.Name) {
			if err := renameWorkflowCategoryConditions(tx, old.Name, next.Name); err != nil {
				return err
			}
			return pinTileCategoryFilters(tx, old.Name, old.ID)
		}
		return nil
	})
}

// deducts reports whether what is spent in a category is deductible.
func deducts(c domain.Category) bool { return c.Deductible && kindOf(c) == Spending }

// needOf returns the category's explicit need/want mark, or NeedAuto for income or unknown values.
func needOf(c domain.Category) Need {
	if kindOf(c) != Spending {
		return NeedAuto
	}
	if c.Need == domain.NeedNeed || c.Need == domain.NeedWant {
		return Need(c.Need)
	}
	return NeedAuto
}

// filled returns a category with what the form says. What the form does not show stays.
func filled(c domain.Category, draft Draft) domain.Category {
	c.Name, c.ParentID = plainname.Clean(strings.TrimSpace(draft.Name)), draft.PartOfID
	c.Deductible, c.TaxLine, c.Icon = draft.Deductible, domain.TaxLine(draft.TaxLine), draft.Icon
	c.Need = domain.CategoryNeed(draft.Need)
	return turned(c, draft.Kind)
}

// turned gives a category a kind. Income has no marks for taxes or 50/30/20 needs, and only
// deductible spending has a line on the form.
func turned(c domain.Category, kind Kind) domain.Category {
	c.Kind = domain.KindExpense
	if kind == Income {
		c.Kind, c.Deductible, c.Need = domain.KindIncome, false, domain.NeedUnset
	}
	if !c.Deductible {
		c.TaxLine = ""
	}
	return c
}

// along returns what is in a category as it is with a new kind, and nothing when the kind stays.
func (b *books) along(old domain.Category, kind Kind) []domain.Category {
	if kindOf(old) == kind {
		return nil
	}
	var out []domain.Category
	for _, id := range b.within(old.ID)[1:] {
		out = append(out, turned(b.byID[id], kind))
	}
	return out
}

const (
	maxNameLen         = 120
	problemNameTooLong = "categories.problem.nameTooLong"
)

// check returns what keeps a draft from being saved. old is nil for a new category.
func (b *books) check(draft Draft, old *domain.Category) error {
	var problems kernel.Problems
	validUTF8 := utf8.ValidString(draft.Name)
	name := plainname.Clean(strings.TrimSpace(draft.Name))
	above, there := b.byID[draft.PartOfID]
	switch {
	case draft.Kind != Spending && draft.Kind != Income:
		problems.Add("kind", ProblemKind)
	case there && kindOf(above) != draft.Kind:
		problems.Add("kind", ProblemKind)
	case old != nil && kindOf(*old) != draft.Kind:
		ids := b.within(old.ID)
		budget, err := b.countedBy(ids)
		if err != nil {
			return err
		}
		spends, source, err := b.reliesOn(ids)
		switch {
		case err != nil:
			return err
		case budget != "":
			problems.Add("kind", ProblemKindBudget, budget)
		case draft.Kind == Income && b.hasExpenses(ids):
			problems.Add("kind", ProblemKindExpenses)
		case draft.Kind == Income && spends != "":
			problems.Add("kind", ProblemKindUsed, spends)
		case draft.Kind == Spending && source:
			problems.Add("kind", ProblemKindIncome)
		}
	}
	partOf := func(id string) string {
		if id == draft.ID {
			return draft.PartOfID
		}
		return b.byID[id].ParentID
	}
	if draft.PartOfID != "" && (!there || kernel.Ring(draft.ID, partOf) != nil) {
		problems.Add("partOf", ProblemPart)
	}
	moved := old == nil || old.Name != name || b.parent[old.ID] != draft.PartOfID
	switch {
	case !validUTF8 || name == "":
		problems.Add("name", ProblemName)
	case utf8.RuneCountInString(name) > maxNameLen:
		problems.Add("name", problemNameTooLong, maxNameLen)
	case moved && b.taken(name, draft.PartOfID, draft.ID):
		problems.Add("name", ProblemNameTaken, name)
	}
	stays := old != nil && draft.TaxLine == string(old.TaxLine)
	if draft.Kind == Spending && draft.Deductible && draft.TaxLine != "" && !stays && !schedulec.Valid(draft.TaxLine) {
		problems.Add("taxLine", ProblemTaxLine)
	}
	if draft.Icon != "" && !caticon.Valid(draft.Icon) {
		problems.Add("icon", ProblemIcon)
	}
	if !domain.CategoryNeed(draft.Need).Valid() {
		problems.Add("need", ProblemKind)
	}
	return problems.Err()
}

// taken reports whether another category in the same place has a name. except are not counted.
func (b *books) taken(name, place string, except ...string) bool {
	return slices.ContainsFunc(b.in[place], func(id string) bool {
		return !slices.Contains(except, id) && sameName(b.byID[id], domain.Category{Name: name})
	})
}

// countedBy returns the name of the first budget that counts one of the categories, or nothing.
func (b *books) countedBy(ids []string) (string, error) {
	budgets, err := kernelread.LiveBudgets(b.r)
	if err != nil {
		return "", err
	}
	for _, budget := range budgets {
		covered := covers(b.all, budget)
		if slices.ContainsFunc(ids, func(id string) bool { return covered[id] }) {
			return budget.Name, nil
		}
	}
	return "", nil
}

// reliesOn returns the name of the first bill or goal that spends from one of the categories, and whether
// the budgets or the tax estimate take one of them for income.
func (b *books) reliesOn(ids []string) (spends string, source bool, err error) {
	bills, err := kernelread.Recurring(b.r)
	if err != nil {
		return "", false, err
	}
	for _, bill := range bills {
		if spends == "" && slices.Contains(ids, bill.CategoryID) && billSpends(bill) {
			spends = bill.Label
		}
	}
	uses, err := b.uses()
	if err != nil {
		return "", false, err
	}
	for _, id := range ids {
		for _, use := range uses[id] {
			switch use.Kind {
			case UsedByGoal:
				spends = cmp.Or(spends, use.Name)
			case UsedByIncome, UsedByTaxes:
				source = true
			}
		}
	}
	return spends, source, nil
}

// hasExpenses reports whether any outgoing non-transfer transaction uses one of ids directly or
// in a split line, which prevents turning those categories into income categories.
func (b *books) hasExpenses(ids []string) bool {
	in := make(map[string]bool, len(ids))
	for _, id := range ids {
		in[id] = true
	}
	return slices.ContainsFunc(b.transactions, func(t domain.Transaction) bool {
		return spends(t, func(id string) bool { return in[id] })
	})
}
