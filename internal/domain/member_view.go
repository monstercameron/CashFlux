// SPDX-License-Identifier: MIT

package domain

// InViewOf reports whether a member's view holds what belongs to an owner: it holds what is theirs and what is
// the household's, which has no owner or GroupOwnerID. Without a member the view holds everything. It is the
// one rule for budgets, goals and to-dos; an account can be shared in another way, see Account.InViewOf.
func InViewOf(ownerID, memberID string) bool {
	return memberID == "" || ownerID == memberID || ownerID == "" || ownerID == GroupOwnerID
}

// InViewOf reports whether a member's view holds the account: it is theirs, they own a part of it,
// it is the household's, or it was shared by the member who added it. "none" selects only shared
// and household accounts.
func (a Account) InViewOf(memberID string) bool {
	switch memberID {
	case "":
		return true
	case "none":
		return a.IsShared()
	default:
		if a.OwnerID == GroupOwnerID || a.Scope == ScopeShared {
			return true
		}
		if len(a.OwnershipShares) > 0 {
			return a.OwnershipShares[memberID] > 0
		}
		return a.OwnerID == memberID
	}
}
