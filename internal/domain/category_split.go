// SPDX-License-Identifier: MIT

package domain

import "github.com/monstercameron/CashFlux/internal/money"

// CategorySplit assigns part of a transaction's amount to a category. A
// transaction with one bank charge but several categorized lines (a grocery
// receipt: produce, dairy, household) carries its breakdown as Splits, so it
// counts once against the account yet reports per-category spend.
//
// # The split contract — who attributes per line, and who must not
//
// A split transaction is ONE cash movement with MANY category meanings. Every
// consumer of transactions falls on one side of that line, and getting a
// consumer on the wrong side either double-counts money or hides it:
//
// Cash-side consumers read the WHOLE transaction and must IGNORE Splits —
// the charge hit the account exactly once:
//   - account/cleared/running balances + net worth (ledger.Balance and friends)
//   - duplicate detection (dedupe.Signature keys on the parent's date+amount+desc)
//   - transfers, forecasting, reconcile — anything answering "where is the money"
//
// Category-side consumers answer "what was the money FOR" and MUST attribute
// each split line to its own category (falling back to the whole-transaction
// CategoryID only when there are no splits — the pattern in each site below):
//   - budget consumption: budgeting.spentCovered (feeds Spent / Evaluate /
//     EvaluateRollup — the budget bars and over-limit checks)
//   - report aggregation: reports.categoryTotals (feeds SpendingByCategory,
//     Trends, Rollup, TopMovers)
//   - the UI surfaces that display the breakdown (row badge, category-cell CSV
//     list, the split editors)
//
// Writers must keep Σ(Splits) == Amount (SplitsReconcile): the split editor
// gates Save on it, the receipt importer validates it, and the transaction
// edit form blocks an amount change that would desync an existing breakdown.
// Merge (fingerprint) carries a breakdown onto the surviving duplicate.
//
// # Known gaps (category-side consumers still reading only CategoryID)
//
// Audited 2026-07-14. Each of these misattributes split lines today; fix by
// mirroring the HasSplits branch used in budgeting.spentCovered /
// reports.categoryTotals:
//   - txnfilter.ApplyWithLabels: the category filter matches only the parent's
//     CategoryID, so a split line's category won't surface its transaction in
//     the list — and a budget's drill-through can disagree with its own bar.
//   - smartengine (budgets.go and siblings): re-derives per-category spend
//     directly from CategoryID, so Smart insights can contradict the budget page
//     for split transactions.
//   - reports/deductible.go, income.go, yeartax.go: a deductible/income split
//     line inside a mixed receipt is not counted.
//   - widgetsource: widget-builder category aggregations read CategoryID only.
//   - store/csv.go: CSV export writes one category column — a breakdown is
//     silently dropped on a CSV round-trip (the JSON dataset export keeps it).
//
// # Per-line owner (XC10)
//
// A split line may carry a MemberID, decoupling "whose budget the line hits"
// from "whose card paid the charge." The Costco run — half household groceries,
// half a member's personal hobby — is one transaction (paid by one member) whose
// hobby line is attributed to a different member. An owner-carrying line
// attributes to that member; a line with an empty MemberID falls back to the
// transaction's own MemberID (the payer), the pre-XC10 behavior. Owner-aware
// category-side consumers must resolve the line owner via LineOwner:
//   - budget consumption: budgeting.spentCovered attributes each line to its
//     effective owner, so an individual budget counts a line whose owner matches
//     it even when the transaction's payer is someone else.
//   - reports.categoryTotals is NOT member-scoped internally (report member
//     scoping happens upstream on whole transactions); the per-line owner is a
//     documented limitation there, not enforced.
type CategorySplit struct {
	CategoryID string      `json:"categoryId"`
	Amount     money.Money `json:"amount"`
	// MemberID optionally attributes this line to a household member (its owner),
	// independent of the transaction's payer. Empty means "same as the
	// transaction" — attribution falls back to the transaction's MemberID.
	MemberID string `json:"memberId,omitempty"`
}

// LineOwner returns the effective owner of a split line: the line's own MemberID
// when set, otherwise txnMember (the transaction's payer). This is the single
// resolution point owner-aware consumers use to attribute a line.
func (s CategorySplit) LineOwner(txnMember string) string {
	if s.MemberID != "" {
		return s.MemberID
	}
	return txnMember
}

// SplitLineHasOwner reports whether split line s belongs to member id. A line
// with an explicit MemberID attributes only to that member; an empty MemberID
// inherits the transaction's owners.
func (t Transaction) SplitLineHasOwner(s CategorySplit, id string) bool {
	if s.MemberID != "" {
		return s.MemberID == id
	}
	return t.HasOwner(id)
}

// SplitLineIsUnassigned reports whether split line s has no explicit owner and
// the parent transaction is also unassigned.
func (t Transaction) SplitLineIsUnassigned(s CategorySplit) bool {
	return s.MemberID == "" && t.IsUnassigned()
}

// EffectiveLineOwners returns who a payment line belongs to:
//  1. the member named on the split line, if any;
//  2. else the members named on the payment, if any;
//  3. else, when the account belongs to one person alone (no shares), that person;
//  4. else nil, meaning nobody (the household).
func (t Transaction) EffectiveLineOwners(s CategorySplit, acct Account) []string {
	if s.MemberID != "" {
		return []string{s.MemberID}
	}
	if owners := t.Owners(); len(owners) > 0 {
		return owners
	}
	if solo := acct.SoloOwner(); solo != "" {
		return []string{solo}
	}
	return nil
}

// LineBelongsTo reports whether a payment line belongs to memberID under EffectiveLineOwners.
func (t Transaction) LineBelongsTo(s CategorySplit, acct Account, memberID string) bool {
	if memberID == "" {
		return false
	}
	if s.MemberID != "" {
		return s.MemberID == memberID
	}
	if !t.IsUnassigned() {
		return t.HasOwner(memberID)
	}
	return acct.SoloOwner() == memberID
}

// LineBelongsToHousehold reports whether a payment line belongs to nobody ("No one" / household)
// under EffectiveLineOwners: no split member, no payment members, and no solo account owner.
func (t Transaction) LineBelongsToHousehold(s CategorySplit, acct Account) bool {
	return s.MemberID == "" && t.IsUnassigned() && acct.SoloOwner() == ""
}

// BelongsTo reports whether any line of the transaction belongs to memberID under EffectiveLineOwners.
func (t Transaction) BelongsTo(acct Account, memberID string) bool {
	if !t.HasSplits() {
		return t.LineBelongsTo(CategorySplit{}, acct, memberID)
	}
	for _, s := range t.Splits {
		if t.LineBelongsTo(s, acct, memberID) {
			return true
		}
	}
	return false
}

// MatchesMember reports whether the transaction belongs to member id, checking
// per-line owners when the transaction is split.
func (t Transaction) MatchesMember(id string) bool {
	if !t.HasSplits() {
		return t.HasOwner(id)
	}
	for _, s := range t.Splits {
		if t.SplitLineHasOwner(s, id) {
			return true
		}
	}
	return false
}

// HasUnassignedSplit reports whether a transaction is unassigned or has at
// least one split line that resolves to unassigned.
func (t Transaction) HasUnassignedSplit() bool {
	if !t.HasSplits() {
		return t.IsUnassigned()
	}
	for _, s := range t.Splits {
		if t.SplitLineIsUnassigned(s) {
			return true
		}
	}
	return false
}

// SplitsTotalChecked returns the sum of the splits, in the currency of the first
// split (an empty list totals zero with an empty currency). Splits are assumed to
// share a currency; mixed currencies are summed by minor amount only.
func SplitsTotalChecked(splits []CategorySplit) (money.Money, error) {
	if len(splits) == 0 {
		return money.Money{}, nil
	}
	total := money.Zero(splits[0].Amount.Currency)
	for _, s := range splits {
		amount, err := money.Add(total.Amount, s.Amount.Amount)
		if err != nil {
			return money.Money{}, err
		}
		total.Amount = amount
	}
	return total, nil
}

// SplitsTotal returns the sum of the splits, or the zero Money value if the
// total overflows. Callers that need to distinguish overflow should use
// SplitsTotalChecked.
func SplitsTotal(splits []CategorySplit) money.Money {
	total, err := SplitsTotalChecked(splits)
	if err != nil {
		return money.Money{}
	}
	return total
}

// SplitsReconcile reports whether the splits sum exactly to amount (to the minor
// unit). A transaction with no splits reconciles trivially — it simply isn't
// split. The comparison is on the integer minor amount, so an unset split
// currency still reconciles against amount when the totals match.
func SplitsReconcile(amount money.Money, splits []CategorySplit) bool {
	if len(splits) == 0 {
		return true
	}
	total, err := SplitsTotalChecked(splits)
	return err == nil && total.Amount == amount.Amount
}

// HasSplits reports whether the transaction carries a category breakdown.
func (t Transaction) HasSplits() bool { return len(t.Splits) > 0 }

// SplitsReconcile reports whether this transaction's splits sum to its amount.
func (t Transaction) SplitsReconcile() bool { return SplitsReconcile(t.Amount, t.Splits) }
