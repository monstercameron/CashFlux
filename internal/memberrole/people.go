// SPDX-License-Identifier: MIT

package memberrole

import (
	"cmp"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// Ordered returns people in the order in which they were added. Those from before CashFlux kept it
// come first, by id.
func Ordered(members []domain.Member) []domain.Member {
	out := slices.Clone(members)
	slices.SortStableFunc(out, func(a, b domain.Member) int {
		return cmp.Or(cmp.Compare(a.Order, b.Order), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// Default returns the person new entries belong to at first: the one who is marked, else the first.
func Default(members []domain.Member) string {
	ordered := Ordered(members)
	for _, m := range ordered {
		if m.IsDefault {
			return m.ID
		}
	}
	if len(ordered) == 0 {
		return ""
	}
	return ordered[0].ID
}

// Owned reports whether somebody is an owner by their own role, and not only because nobody else is.
func Owned(members []domain.Member) bool {
	return slices.ContainsFunc(members, func(m domain.Member) bool { return Resolve(m) == domain.RoleOwner })
}

// Roles returns what everyone may do, by id. A role nobody knows, for example from another version,
// allows only looking. When nobody would be an owner, the person used for new entries is: otherwise
// nobody could ever change who is in the household.
func Roles(members []domain.Member) map[string]domain.MemberRole {
	out := make(map[string]domain.MemberRole, len(members))
	owners := 0
	for _, m := range members {
		role := Resolve(m)
		if !Valid(role) {
			role = domain.RoleViewer
		}
		if role == domain.RoleOwner {
			owners++
		}
		out[m.ID] = role
	}
	if id := Default(members); owners == 0 && id != "" {
		out[id] = domain.RoleOwner
	}
	return out
}

// Acting returns who is using the app and what they may do. chosen is who was chosen on this device,
// and hasPIN says whether somebody set a PIN here.
//
// The only person in the household needs no choosing. Without a choice, or when the person who was
// chosen has left, the id is empty, and everything is allowed as long as no owner has a PIN: that is a
// household that does not tell people apart. As soon as an owner has one, it allows only looking until
// somebody is chosen. Otherwise leaving the choice open would be a way around the PIN.
func Acting(members []domain.Member, chosen string, hasPIN func(memberID string) bool) (string, domain.MemberRole) {
	if len(members) == 0 {
		return "", domain.RoleOwner
	}
	roles := Roles(members)
	if len(members) == 1 {
		return members[0].ID, roles[members[0].ID]
	}
	if role, ok := roles[chosen]; ok {
		return chosen, role
	}
	for id, role := range roles {
		if role == domain.RoleOwner && hasPIN(id) {
			return "", domain.RoleViewer
		}
	}
	return "", domain.RoleOwner
}

// MayReplace reports whether somebody with this role may put a household with the members after in the
// place of the one with before. An editor may, as long as everybody stays and may do what they may do now;
// otherwise it takes an owner. A household in which nobody is an owner by name is open to every editor.
func MayReplace(role domain.MemberRole, before, after []domain.Member) bool {
	if CanManageMembers(role) || len(before) == 0 {
		return true
	}
	return CanEditEntities(role) && (!Owned(before) || maps.Equal(Roles(before), Roles(after)))
}
