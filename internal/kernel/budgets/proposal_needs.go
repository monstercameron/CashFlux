// SPDX-License-Identifier: MIT

package budgets

import (
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

type needInfo struct {
	byID  map[string]domain.Category
	bills map[string]bool
	needs map[string]bool
}

// needIndex builds the need/want classification lookup for every category in view.
func (p *planner) needIndex() needInfo {
	info := needInfo{
		byID:  make(map[string]domain.Category, len(p.figures.Categories)),
		bills: make(map[string]bool),
		needs: make(map[string]bool, len(p.figures.Categories)),
	}
	for _, bill := range p.figures.Recurring {
		if bill.Active() && bill.Amount.IsNegative() {
			info.bills[bill.CategoryID] = true
		}
	}
	for _, c := range p.figures.Categories {
		info.byID[c.ID] = c
		info.needs[c.ID] = budgeting.CategoryIsNeed(c, info.bills[c.ID])
	}
	return info
}

// basePart determines a row's stored 50/30/20 part before any in-drawer override.
// Explicit Need/Want marks on the budget's own tracked categories take precedence;
// otherwise any covered category that counts as a need makes the row Needs.
func (info needInfo) basePart(b domain.Budget, covers map[string]bool) PlanPart {
	if b.IsSaving() {
		return Saving
	}
	primary := b.TrackedCategoryIDs()
	allExplicitWant := len(primary) > 0
	for _, id := range primary {
		c, ok := info.byID[id]
		if !ok {
			allExplicitWant = false
			continue
		}
		if c.Need == domain.NeedNeed {
			return Needs
		}
		if c.Need != domain.NeedWant {
			allExplicitWant = false
		}
	}
	if allExplicitWant {
		return Wants
	}
	for id := range covers {
		if info.needs[id] {
			return Needs
		}
	}
	return Wants
}

// writeNeeds appends NeedChange entries for rows whose Need/Want part was toggled in the plan.
func (p *planner) writeNeeds(r kernel.Reader, out *Proposal) error {
	if len(p.ask.Parts) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	for _, row := range p.rows {
		if row.Part == Saving {
			continue
		}
		override, ok := p.ask.Parts[row.ID]
		if !ok || (override != Needs && override != Wants) || override == row.basePart {
			continue
		}
		for _, catID := range row.budget.TrackedCategoryIDs() {
			if catID == "" || seen[catID] {
				continue
			}
			stamp, err := kernel.StampOf(r, kernel.Categories, catID)
			if err != nil {
				return err
			}
			seen[catID] = true
			out.Plan.Needs = append(out.Plan.Needs, NeedChange{CategoryID: catID, Stamp: stamp, Part: override})
		}
	}
	return nil
}
