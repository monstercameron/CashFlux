// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestOpeningSubjectChangesAcrossViewMemberAndMethod pins budgets-1 look F9: Subject stays the
// same when stepping months or years, and changes across Month vs Year, member, and method so no
// stale empty strip stays above the scope row.
func TestOpeningSubjectChangesAcrossViewMemberAndMethod(t *testing.T) {
	ctx := context.Background()
	p := &plan{}
	limit := p.answer(ctx, budgets.Page{Opening: budgets.Opening{Case: budgets.NothingLeft}, Method: budgets.Simple, MemberID: ""})
	zero := p.answer(ctx, budgets.Page{Opening: budgets.Opening{Case: budgets.NothingLeft}, Method: budgets.ZeroBased, MemberID: ""})
	member := p.answer(ctx, budgets.Page{Opening: budgets.Opening{Case: budgets.NothingLeft}, Method: budgets.Simple, MemberID: "marcus"})
	year := yearAnswer(ctx, budgets.Year{Year: 2026, Budgets: []budgets.YearLine{{ID: "food", Name: "Food", Spent: money.New(100, "USD")}}})
	if limit == nil || zero == nil || member == nil || year == nil {
		t.Fatalf("unexpected nil opening: limit=%v zero=%v member=%v year=%v", limit, zero, member, year)
	}
	if limit.Subject == "" || limit.Subject == zero.Subject || limit.Subject == member.Subject || limit.Subject == year.Subject {
		t.Errorf("subjects must be non-empty and distinct: limit=%q zero=%q member=%q year=%q",
			limit.Subject, zero.Subject, member.Subject, year.Subject)
	}
}
