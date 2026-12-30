// SPDX-License-Identifier: MIT

package goals

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// A member's view holds theirs and the household's: goals, and the money that is there for them. Ben, who has no goal
// of their own, can be chosen too.
func TestTheViewOfAMemberHoldsTheirsAndTheHouseholds(t *testing.T) {
	june := on(2026, 6, 30)
	anns := wish("ann's", june)
	anns.OwnerID, anns.Scope = "ann", domain.ScopeIndividual
	ours := wish("ours", june)
	ours.AccountID = "ann-cash" // Ann keeps the shared money, and Ben sets theirs aside elsewhere.
	f, area := household(t, anns, ours)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "ann-cash", Name: "Ann", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: "ann", Scope: domain.ScopeIndividual, OpeningBalance: usd(110000)},
		domain.Account{ID: "ben-cash", Name: "Ben", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: "ben", Scope: domain.ScopeIndividual, OpeningBalance: usd(7000)})
	all, err := area.Page(t.Context(), View{})
	ok(t, err)
	same(t, "members", all.Members, []Choice{{ID: "ann", Name: "Ann"}, {ID: "ben", Name: "Ben"}})
	joint := all.Opening.Spendable.Amount + 2*30000 - 110000 - 7000 // what is in the accounts of both
	for member, want := range map[string]struct {
		goals     int
		asks, has int64
	}{"ann": {2, 60000, joint + 110000}, "ben": {1, 30000, joint + 7000}} {
		page, err := area.Page(t.Context(), View{MemberID: member})
		ok(t, err)
		if o := page.Opening; o.Case != Open || o.Amount.Amount != usd(want.asks) || o.Spendable != usd(want.has-want.asks) || o.Free != usd(want.has) {
			t.Errorf("%s: %+v; want to set aside %d of %d", member, o, want.asks, want.has)
		}
		same(t, member+"'s goals", len(rowsOf(page)), want.goals)
		proposal := propose(t, area, ProposalAsk{MemberID: member})
		same(t, "what is free for "+member, proposal.Free.Amount, usd(want.has))
		same(t, "goals proposed for "+member, len(proposal.Rows), want.goals)
		for _, row := range proposal.Rows {
			if other := map[string]string{"ann": "ben-cash", "ben": "ann-cash"}[member]; row.AccountID == other {
				t.Errorf("%s would set aside the money in %s", member, other)
			}
		}
	}
}
