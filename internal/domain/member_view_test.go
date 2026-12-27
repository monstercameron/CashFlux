// SPDX-License-Identifier: MIT

package domain

import "testing"

func TestAMembersViewHoldsTheirsAndTheHouseholds(t *testing.T) {
	for _, c := range []struct {
		owner, member   string
		records, inAcct bool
	}{
		{"ana", "", true, true}, {"ana", "ana", true, true}, {"ben", "ana", false, false},
		{GroupOwnerID, "ana", true, true}, {"", "ana", true, false},
	} {
		if got := InViewOf(c.owner, c.member); got != c.records {
			t.Errorf("a record of %q in the view of %q: %v", c.owner, c.member, got)
		}
		if got := (Account{OwnerID: c.owner, Scope: ScopeIndividual}).InViewOf(c.member); got != c.inAcct {
			t.Errorf("an account of %q in the view of %q: %v", c.owner, c.member, got)
		}
		if !(Account{OwnerID: c.owner, Scope: ScopeShared}).InViewOf(c.member) {
			t.Errorf("a shared account that %q added is not in the view of %q", c.owner, c.member)
		}
	}
}
