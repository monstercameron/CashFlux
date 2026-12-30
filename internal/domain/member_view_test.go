// SPDX-License-Identifier: MIT

package domain

import "testing"

func TestAMembersViewHoldsTheirsAndTheHouseholds(t *testing.T) {
	for _, c := range []struct {
		owner, member   string
		records, inAcct bool
	}{
		{"ana", "", true, true}, {"ana", "ana", true, true}, {"ben", "ana", false, false},
		{GroupOwnerID, "ana", true, true}, {"", "ana", true, true},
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
	if !(Account{}).InViewOf("none") || (Account{OwnerID: "ana"}).InViewOf("none") {
		t.Error("what is shared holds the account without an owner and not the account of one member")
	}
	co := Account{OwnerID: "ana", Scope: ScopeIndividual, OwnershipShares: map[string]int{"ana": 60, "ben": 40, "zero": 0}}
	for member, want := range map[string]bool{"": true, "ana": true, "ben": true, "cleo": false, "zero": false} {
		if got := co.InViewOf(member); got != want {
			t.Errorf("co-owned account in view of %q: got %v, want %v", member, got, want)
		}
	}
}
