// SPDX-License-Identifier: MIT

package domain

import (
	"slices"
	"strings"
)

// System tags are written by CashFlux for its own bookkeeping and are never shown, offered,
// searched or exported as tags of a person.
const (
	// ReviewTag flags a transaction for a human look in Review.
	ReviewTag = "needs-review"
	// BalanceCheckpointTag marks an automatic balance correction.
	BalanceCheckpointTag = "reconciliation-checkpoint"
	// CardPaymentTag marks an imported payment on a card whose other side is not known yet.
	CardPaymentTag = "card-payment"
)

var systemTags = []string{ReviewTag, BalanceCheckpointTag, CardPaymentTag}

// SystemTags returns a copy of all tags that CashFlux sets for itself.
func SystemTags() []string { return slices.Clone(systemTags) }

// IsSystemTag reports whether tag is one CashFlux sets for itself, ignoring case and outer spaces.
func IsSystemTag(tag string) bool {
	return slices.Contains(systemTags, strings.ToLower(strings.TrimSpace(tag)))
}

// PersonTags returns tags without any that CashFlux sets for itself, preserving order.
// Returns nil when none remain.
func PersonTags(tags []string) []string {
	var out []string
	for _, tag := range tags {
		if !IsSystemTag(tag) {
			out = append(out, tag)
		}
	}
	return out
}

// KeepSystemTags preserves any system tags from before and appends person tags that are not
// system tags.
func KeepSystemTags(before, person []string) []string {
	var out []string
	for _, tag := range before {
		if IsSystemTag(tag) && !slices.Contains(out, tag) {
			out = append(out, tag)
		}
	}
	for _, tag := range person {
		if !IsSystemTag(tag) {
			out = append(out, tag)
		}
	}
	return out
}
