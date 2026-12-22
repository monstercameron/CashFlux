// SPDX-License-Identifier: MIT

package kernel

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// TestStricterIsBoth goes through every pair of accesses and every role. stricter compares by hand, so
// an access that is added later has to be thought about here.
func TestStricterIsBoth(t *testing.T) {
	var all []Access
	for access := range accessNames {
		all = append(all, access)
	}
	roles := []domain.MemberRole{domain.RoleOwner, domain.RoleAdmin, domain.RoleViewer, "", "nobody"}
	for a := Access(0); int(a) <= len(all)+1; a++ {
		if _, named := accessNames[a]; named != a.permits(domain.RoleOwner) {
			t.Errorf("access %d: has a name %v, and the owner has it %v", a, named, !named)
		}
	}
	for _, a := range all {
		for _, b := range all {
			for _, role := range roles {
				got, want := stricter(a, b).permits(role), a.permits(role) && b.permits(role)
				if got != want {
					t.Errorf("%s and %s for role %q: permitted %v, want %v", accessNames[a], accessNames[b], role, got, want)
				}
			}
		}
		// Unset is the start of a series, before any command has said what it needs.
		if stricter(accessUnset, a) != a || stricter(a, accessUnset) != a {
			t.Errorf("%s with nothing before it became something else", accessNames[a])
		}
	}
}
