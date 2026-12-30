// SPDX-License-Identifier: MIT

package budgetview

import (
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/reports"
)

// FundingInput contains the already selected income lines and monthly plan facts
// needed to prepare the budget summary's funding read.
type FundingInput struct {
	IncomeLines []reports.CategorySpend
	IncomeError error
	Method      budgeting.Methodology
	Expected    int64
	RolledOver  int64
	Budgeted    int64
	Fixed       int64
	PlanKnown   bool
}

// FundingPreparation preserves the availability of income and assignments
// independently. A zero Received amount is meaningful only when IncomeKnown is
// true; Funding is usable only when both facts are known and the selected method
// has a funding read.
type FundingPreparation struct {
	IncomeKnown         bool
	Received            int64
	IncomeError         error
	AssignmentsKnown    bool
	Assigned            int64
	AssignmentError     error
	FundingKnown        bool
	FundingEligible     bool
	Funding             budgeting.FundingRead
	OverAssignedKnown   bool
	OverAssigned        int64
	OverAssignmentError error
}
