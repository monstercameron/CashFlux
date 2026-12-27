// SPDX-License-Identifier: MIT

package domain

// InViewOf reports whether a member's view holds what belongs to an owner: it holds what is theirs and what is
// the household's, which has no owner or GroupOwnerID. Without a member the view holds everything. It is the
// one rule for budgets, goals and to-dos; an account can be shared in another way, see Account.InViewOf.
func InViewOf(ownerID, memberID string) bool {
	return memberID == "" || ownerID == memberID || ownerID == "" || ownerID == GroupOwnerID
}

// OwnedBy reports whether the account is a member's own, or a part of it is. With shares they alone say whose it is.
func (a Account) OwnedBy(memberID string) bool {
	if len(a.OwnershipShares) > 0 {
		return a.OwnershipShares[memberID] > 0
	}
	return memberID != "" && a.OwnerID == memberID
}

// InViewOf reports whether a member's view holds the account: it is theirs, they own a part of it,
// it is the household's (which includes one without an owner), or it was shared by the member who added
// it. "none" selects only what belongs to more than one person or to nobody.
func (a Account) InViewOf(memberID string) bool {
	switch {
	case memberID == "" || a.OwnerID == "" && len(a.OwnershipShares) == 0:
		return true
	case memberID == "none":
		return a.IsShared()
	default:
		return a.OwnerID == GroupOwnerID || a.Scope == ScopeShared || a.OwnedBy(memberID)
	}
}
