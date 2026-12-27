// SPDX-License-Identifier: MIT

package dues

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/subscriptions"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// ConfirmedKey is where the names of the charges that somebody confirmed as subscriptions are
// stored: a JSON list of subscriptions.ConfirmKey.
const ConfirmedKey = "cashflux:subs:confirmed"

// ConfirmedNames reads the names of the charges that somebody confirmed as subscriptions.
func ConfirmedNames(r kernel.Reader) (map[string]bool, error) {
	raw, ok, err := kernel.Value(r, kernel.Values, ConfirmedKey)
	out := map[string]bool{}
	if err != nil || !ok || raw == "" {
		return out, err
	}
	var names []string
	if err := json.Unmarshal([]byte(raw), &names); err != nil {
		return nil, fmt.Errorf("dues: read the confirmed subscriptions: %w", err)
	}
	for _, name := range names {
		out[name] = true
	}
	return out, nil
}

// DebtAnchors returns the debt account each recurring item pays off, however far away its next day is.
func (b Book) DebtAnchors() map[string]string {
	out := bills.LiabilityAnchors(b.Accounts, b.Items, b.Today, b.Today.AddDate(0, 0, Longest), b.Rates)
	for _, account := range b.Accounts {
		if item, ok := b.payable.Item(account); ok && out[item.ID] == "" && !account.Archived {
			out[item.ID] = account.ID
		}
	}
	return out
}

// IsSubscription reports whether item is a subscription commitment: money going out, not anchored
// to a debt, and matching the subscription lens rules.
func IsSubscription(item domain.Recurring, categoryName string, debts map[string]string, confirmed map[string]bool) bool {
	return item.Amount.IsNegative() && debts[item.ID] == "" && subscriptions.IsSubscriptionCommitment(item.Label, categoryName, confirmed)
}

// Subscriptions returns the active recurring items that are subscriptions.
func (b Book) Subscriptions(categoryNames map[string]string) ([]domain.Recurring, error) {
	confirmed, err := ConfirmedNames(b.r)
	if err != nil {
		return nil, err
	}
	debts := b.DebtAnchors()
	return slices.DeleteFunc(slices.Clone(b.Items), func(item domain.Recurring) bool {
		return !item.Active() || txnclassify.PaysArchived(item, b.Accounts) || !IsSubscription(item, categoryNames[item.CategoryID], debts, confirmed)
	}), nil
}

// SubscriptionTotal returns what the given subscription items cost a month and a year, in the
// household's currency, with missing exchange rates named. The yearly amounts are summed first and
// divided by twelve once at the end so three yearly fees of $10.00 give $2.50 a month instead of
// $2.49 (#573).
func (b Book) SubscriptionTotal(items []domain.Recurring) (Regular, error) {
	var each []Due
	for _, item := range items {
		_, year, err := b.Worth(item.Amount, item.Cadence)
		if err != nil {
			return Regular{}, err
		}
		each = append(each, Due{Amount: item.Amount, Value: year})
	}
	_, yearly, err := b.Sums(each)
	if err != nil {
		return Regular{}, err
	}
	month, err := monthlyOf(yearly)
	if err != nil {
		return Regular{}, err
	}
	return Regular{
		Month: month,
		Year:  yearly,
	}, nil
}
