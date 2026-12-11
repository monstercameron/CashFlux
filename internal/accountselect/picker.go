// SPDX-License-Identifier: MIT

package accountselect

import (
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Active returns the accounts that are not archived, in their given order.
func Active(accounts []domain.Account) []domain.Account {
	out := make([]domain.Account, 0, len(accounts))
	for _, a := range accounts {
		if !a.Archived {
			out = append(out, a)
		}
	}
	return out
}

// SweepPairAccounts narrows the sweep pickers to pairs a rule can hold, using
// the rule PutSweepRule applies (appstate.SweepPairError): distinct, active
// accounts in one currency, with a source that is not a liability. from and to
// are the accounts each side may offer (see TransferAccounts). With a source
// chosen, the destinations are the accounts it can sweep into. With a
// destination chosen, the sources are the accounts that can sweep into it. With
// neither chosen, a source with no valid destination in to is not offered.
func SweepPairAccounts(from, to []domain.Account, srcID, dstID string) (fromOut, toOut []domain.Account) {
	byID := make(map[string]domain.Account, len(from)+len(to))
	for _, a := range from {
		byID[a.ID] = a
	}
	for _, a := range to {
		byID[a.ID] = a
	}
	pairOK := func(srcAcct, dstAcct string) bool {
		s, sok := byID[srcAcct]
		d, dok := byID[dstAcct]
		return sok && dok && appstate.SweepPairError(s, d) == nil
	}
	hasPartner := func(id string) bool {
		for _, d := range to {
			if pairOK(id, d.ID) {
				return true
			}
		}
		return false
	}
	for _, s := range from {
		if dstID != "" && !pairOK(s.ID, dstID) {
			continue
		}
		if dstID == "" && !hasPartner(s.ID) {
			continue
		}
		fromOut = append(fromOut, s)
	}
	for _, d := range to {
		if srcID != "" && !pairOK(srcID, d.ID) {
			continue
		}
		toOut = append(toOut, d)
	}
	return fromOut, toOut
}

// ProtectableAccounts lists the accounts a "never draw from" instruction can
// still protect: active assets that mayDrawFrom says are not protected yet.
// Liabilities are never drawn from, so they are not offered.
func ProtectableAccounts(accounts []domain.Account, mayDrawFrom func(id string) bool) []domain.Account {
	var out []domain.Account
	for _, a := range accounts {
		if a.Archived || a.Class == domain.ClassLiability || !mayDrawFrom(a.ID) {
			continue
		}
		out = append(out, a)
	}
	return out
}
