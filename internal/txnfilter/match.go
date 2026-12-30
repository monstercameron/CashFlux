// SPDX-License-Identifier: MIT

package txnfilter

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

type compiledCriteria struct {
	criteria                            Criteria
	labels                              Labels
	text, tag, tagQuery                 string
	textASCII, tagASCII                 bool
	minMinor, maxMinor                  int64
	hasMin, hasMax                      bool
	from, to, toExclusive               time.Time
	searchAmount                        int64
	hasSearchAmount                     bool
	accounts, categories, sources, tags criterionSet
	members                             []string
}

// criterionSet is owned by one invocation, never retained beyond its compiled
// matcher. Raw criterion strings still decide whether a dimension is engaged:
// a non-empty CSV containing only commas must keep matching nothing.
type criterionSet map[string]struct{}

func (s criterionSet) contains(value string) bool { _, ok := s[value]; return ok }

func compileSelection(csv string, lower bool) criterionSet {
	values := splitCSV(csv)
	if len(values) == 0 {
		return nil
	}
	set := make(criterionSet, len(values))
	for _, value := range values {
		if lower {
			value = strings.ToLower(value)
		}
		set[value] = struct{}{}
	}
	return set
}

func compileCriteria(c Criteria, labels Labels) compiledCriteria {
	c = c.Normalize()
	filter := compiledCriteria{
		criteria: c,
		labels:   labels,
		text:     strings.ToLower(strings.TrimSpace(c.Text)),
		tag:      strings.ToLower(strings.TrimSpace(c.Tag)),
	}
	filter.tagQuery = strings.TrimPrefix(filter.text, "#")
	filter.textASCII = isASCII(filter.text)
	filter.tagASCII = isASCII(filter.tag)
	filter.minMinor, filter.hasMin = parseAmountBound(c.AmountMin, labels.BaseCurrency, labels.TwoDecimals)
	filter.maxMinor, filter.hasMax = parseAmountBound(c.AmountMax, labels.BaseCurrency, labels.TwoDecimals)
	if filter.text != "" {
		filter.searchAmount, filter.hasSearchAmount = parseSearchAmount(filter.text, labels.BaseCurrency, labels.TwoDecimals)
	}
	filter.accounts = compileSelection(c.Accounts, false)
	filter.categories = compileSelection(c.Categories, false)
	filter.sources = compileSelection(c.Sources, false)
	filter.tags = compileSelection(c.Tags, true)
	memberSelection := c.Members
	if memberSelection == "" {
		memberSelection = c.Member
	}
	filter.members = splitCSV(memberSelection)
	if d, err := dateutil.ParseDate(strings.TrimSpace(c.From)); err == nil {
		filter.from = d
	}
	if d, err := dateutil.ParseDate(strings.TrimSpace(c.To)); err == nil {
		filter.to = d
		u := d.UTC()
		filter.toExclusive = time.Date(u.Year(), u.Month(), u.Day()+1, 0, 0, 0, 0, time.UTC)
	}
	return filter
}

func (f compiledCriteria) matches(t domain.Transaction) bool {
	c, labels := f.criteria, f.labels
	// Reject rows by ordinary scope before attempting currency conversion, so an FX
	// warning is only reported for a row the other active filters would show.
	if c.Accounts != "" && !f.accounts.contains(t.AccountID) && !f.accounts.contains(t.BillAccountID) || c.Accounts == "" && c.Account != "" && t.AccountID != c.Account && t.BillAccountID != c.Account {
		return false
	}
	if c.BillAccount != "" && t.BillAccountID != c.BillAccount || c.Subscription != "" && t.SubscriptionName != c.Subscription {
		return false
	}
	if !c.ScopeAny && c.Categories != "" && !matchesCategory(t, f.categories.contains) {
		return false
	}
	if !c.ScopeAny && c.Categories == "" && c.Category != "" && !matchesCategory(t, func(id string) bool { return id == c.Category }) {
		return false
	}
	if c.HideAdjustments && isAdjustmentTransaction(t) {
		return false
	}
	if c.HideTransfers && isTransferNoise(t, labels) {
		return false
	}
	if c.HideExcluded && t.ExcludeFromReports {
		return false
	}
	if c.Uncategorized && (!hasUncategorizedCategory(t) || t.IsTransfer() || !t.CountsInReports()) {
		return false
	}
	if c.ChargesOnly && (!t.IsExpense() || !t.CountsInReports() || lookback.ChargeOf(t.Desc, t.Payee, labels.Category[t.CategoryID]) == lookback.NoCharge) {
		return false
	}
	if (c.Members != "" || c.Member != "") && !f.matchesMembers(t) {
		return false
	}
	if c.Sources != "" && !f.sources.contains(string(t.Source)) || c.Sources == "" && c.Source != "" && string(t.Source) != c.Source {
		return false
	}
	if !c.ScopeAny && c.Tags != "" && !f.matchesTags(t) || !c.ScopeAny && c.Tags == "" && f.tag != "" && !hasTag(t, f.tag) {
		return false
	}
	if c.ScopeAny && !f.matchesScopeAny(t) {
		return false
	}
	if !f.from.IsZero() && t.Date.Before(f.from) || !f.toExclusive.IsZero() && !t.Date.UTC().Before(f.toExclusive) {
		return false
	}
	if c.Cleared == "yes" && !t.Cleared || c.Cleared == "no" && t.Cleared {
		return false
	}
	// Direction follows the domain's income/expense definitions, which exclude
	// transfer legs even when a leg's signed amount looks like income or spend.
	if c.Flow == "out" && !t.IsExpense() || c.Flow == "in" && !t.IsIncome() {
		return false
	}
	if c.CustomKey != "" && c.CustomVal != "" && customString(t.Custom[c.CustomKey]) != c.CustomVal {
		return false
	}
	if f.hasMin || f.hasMax {
		amount, err := amountInBase(t, labels)
		if err != nil {
			if labels.OnConversionError != nil {
				labels.OnConversionError(t, err)
			}
			return false
		}
		if f.hasMin && amount < f.minMinor || f.hasMax && amount > f.maxMinor {
			return false
		}
	}
	return f.text == "" || f.matchesText(t)
}

func (f compiledCriteria) matchesScopeAny(t domain.Transaction) bool {
	c := f.criteria
	categorySelected := c.Categories != "" || c.Category != ""
	tagSelected := c.Tags != "" || f.tag != ""
	if !categorySelected && !tagSelected {
		return true
	}
	if categorySelected {
		if c.Categories != "" && matchesCategory(t, f.categories.contains) || c.Categories == "" && matchesCategory(t, func(id string) bool { return id == c.Category }) {
			return true
		}
	}
	return tagSelected && f.matchesTags(t)
}

func (f compiledCriteria) matchesTags(t domain.Transaction) bool {
	if f.criteria.Tags == "" {
		return hasTag(t, f.tag)
	}
	for _, tag := range t.Tags {
		// Selected values are trimmed by splitCSV; stored tags deliberately are
		// not trimmed, matching the existing exact-facet semantics.
		if f.tags.contains(strings.ToLower(tag)) {
			return true
		}
	}
	return false
}

func (f compiledCriteria) matchesMembers(txn domain.Transaction) bool {
	for _, id := range f.members {
		if id == UnassignedMemberID {
			if txn.HasUnassignedSplit() {
				return true
			}
			continue
		}
		if txn.MatchesMember(id) {
			return true
		}
	}
	return false
}

// isAdjustmentTransaction reports whether t is a balance adjustment or
// reconciliation checkpoint that users may hide visually from the ledger.
func isAdjustmentTransaction(t domain.Transaction) bool {
	if !t.BalanceCheckpointAt.IsZero() {
		return true
	}
	if hasTag(t, "account-adjustment") || hasTag(t, "reconciliation-checkpoint") {
		return true
	}
	if t.ExcludeFromReports && !t.IsTransfer() {
		if containsLower(t.Desc, "balance adjustment", true) || containsLower(t.Desc, "balance checkpoint", true) {
			return true
		}
	}
	return false
}

// isTransferNoise reports whether t is a linked transfer or a transaction filed
// under a transfer category (e.g. "Transfer", "Transfer Inbound", "Balance Transfer").
func isTransferNoise(t domain.Transaction, labels Labels) bool {
	if t.IsTransfer() {
		return true
	}
	if cat := strings.TrimSpace(labels.category(t)); cat != "" {
		if containsLower(cat, "transfer", true) {
			return true
		}
	}
	return false
}

// hasUncategorizedCategory reports whether a transaction has at least one
// uncategorized category line. For split transactions the lines, rather than
// the parent category, determine whether the breakdown is incomplete.
func hasUncategorizedCategory(t domain.Transaction) bool {
	if len(t.Splits) == 0 {
		return t.CategoryID == ""
	}
	for _, split := range t.Splits {
		if split.CategoryID == "" {
			return true
		}
	}
	return false
}

// matchesCategory reports whether a transaction belongs to a category selection.
//
// It answers for the WHOLE transaction: its own category, or — when it carries a
// breakdown — any of its split lines' categories. That is the category-side
// reading of the split contract (domain/category_split.go), the same one
// budgeting.spentCovered and reports.categoryTotals use. Matching only the
// parent's CategoryID is what let a split receipt count toward a budget's bar
// while vanishing from the ledger that bar links to (C585).
//
// A transaction with splits keeps its own CategoryID as a fallback match, so a
// breakdown never makes a row LESS findable than it was before it was split.
func matchesCategory(t domain.Transaction, want func(categoryID string) bool) bool {
	if want(t.CategoryID) {
		return true
	}
	for _, s := range t.Splits {
		if want(s.CategoryID) {
			return true
		}
	}
	return false
}

func amountInBase(t domain.Transaction, labels Labels) (int64, error) {
	amount, err := t.Amount.AbsChecked()
	if err != nil {
		return 0, fmt.Errorf("transaction %q amount magnitude: %w", t.ID, err)
	}
	base := effectiveBaseCurrency(labels.BaseCurrency)
	if base == amount.Currency {
		return amount.Amount, nil
	}
	if labels.ToBase == nil {
		return 0, fmt.Errorf("transaction %q: no conversion from %s to %s", t.ID, amount.Currency, base)
	}
	converted, err := labels.ToBase(amount)
	if err != nil {
		return 0, fmt.Errorf("transaction %q: convert %s to %s: %w", t.ID, amount.Currency, base, err)
	}
	if converted.Currency != base {
		return 0, fmt.Errorf("transaction %q: conversion returned %s, want %s", t.ID, converted.Currency, base)
	}
	return converted.Amount, nil
}

// AbsAmount returns the absolute minor-unit amount of a transaction — its SIZE,
// with the income/expense direction discarded.
//
// It answers "how big is this?", which is the right question for the amount-range
// filter (whose fields are magnitudes with a zero floor), the "Large" quick
// filter, and the edit forms (which pair a magnitude field with a separate
// direction control). It is NOT the right question for the Amount column's sort:
// that column displays a signed figure, so it orders on the signed value.
func AbsAmount(t domain.Transaction) int64 {
	if a := t.Amount.Amount; a < 0 {
		if a == math.MinInt64 {
			return math.MaxInt64
		}
		return -a
	}
	return t.Amount.Amount
}

// matchesText reports whether the prepared query appears in a
// transaction's payee, description, cleaned display name, or any of its tags. Payee
// is a first-class field used by the rules engine and the activity screen, so a payee
// that differs from the description (e.g. a cleaned-up merchant name) must still be
// findable. The optional Payee label maps the raw payee to its cleaned alias so a
// clean-name search still matches without changing the raw payee on the row.
func (f compiledCriteria) matchesText(t domain.Transaction) bool {
	q, labels := f.text, f.labels
	if f.hasSearchAmount {
		actual, err := amountInBase(t, labels)
		if err == nil && actual == f.searchAmount {
			return true
		}
		if err != nil && labels.OnConversionError != nil {
			labels.OnConversionError(t, err)
		}
	}
	if containsLower(t.Payee, q, f.textASCII) {
		return true
	}
	if containsLower(t.Desc, q, f.textASCII) {
		return true
	}
	if labels.Payee != nil {
		if resolved := labels.Payee(t.Payee); resolved != t.Payee && containsLower(resolved, q, f.textASCII) {
			return true
		}
	}
	tagQuery := f.tagQuery
	for _, tag := range t.Tags {
		if hasPrefixLower(strings.TrimSpace(tag), tagQuery, f.textASCII) {
			return true
		}
	}
	return false
}

// parseSearchAmount recognizes an unambiguous exact amount query in major units.
// A leading currency symbol and grouping commas are accepted because they are
// common in the amount column's displayed value.
func parseSearchAmount(q, base string, units currency.Units) (int64, bool) {
	s := strings.TrimSpace(q)
	base = effectiveBaseCurrency(base)
	s = strings.TrimPrefix(s, currency.Symbol(base))
	s = strings.ReplaceAll(s, ",", "")
	if s == "" {
		return 0, false
	}
	v, err := money.ParseMinor(s, units.Decimals(base))
	if err != nil {
		return 0, false
	}
	if v < 0 {
		v = -v
	}
	return v, true
}

// parseAmountBound parses an amount filter bound (major units, e.g. "12.50") to
// base-currency minor units. A blank or unparseable bound returns ok=false so
// it's treated as unset — a half-typed number never hides every row. A negative
// bound is clamped to 0 (the filter compares absolute amounts). (C53)
func parseAmountBound(s, base string, units currency.Units) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	base = effectiveBaseCurrency(base)
	v, err := money.ParseMinor(s, units.Decimals(base))
	if err != nil {
		return 0, false
	}
	if v < 0 {
		v, err = money.Abs(v)
		if err != nil {
			return 0, false
		}
	}
	return v, true
}

func effectiveBaseCurrency(base string) string {
	base = strings.ToUpper(strings.TrimSpace(base))
	if base == "" {
		return "USD"
	}
	return base
}

// hasTag reports whether a transaction carries the given (already-lowercased) tag,
// matched exactly (case-insensitively) against each of its Tags. Exact match — not
// substring — so the tag filter is a precise facet, distinct from free-text search
// which already does substring matching across payee/desc/tags (C49).
func hasTag(t domain.Transaction, tag string) bool {
	for _, tg := range t.Tags {
		if strings.ToLower(tg) == tag {
			return true
		}
	}
	return false
}

// customString renders a transaction custom-field value to the string the filter
// compares against (matching the option strings the UI offers): strings pass
// through, bools become "true"/"false", everything else uses fmt.Sprint, and a
// missing value is "".
func customString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(x)
	}
}
