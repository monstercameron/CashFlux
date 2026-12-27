// SPDX-License-Identifier: MIT

package recurring

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// cardOfferDismissedKey remembers the bills whose offered card the person declined, so each is
// offered at most once.
const cardOfferDismissedKey = "cashflux:recurring:cardOfferDismissed"

func dismissedCardOffers(r kernel.Reader) (map[string]bool, error) {
	raw, ok, err := kernel.Value(r, kernel.Values, cardOfferDismissedKey)
	if err != nil || !ok || raw == "" {
		return map[string]bool{}, err
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, fmt.Errorf("recurring: read the declined card offers: %w", err)
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// cardOffers finds active bills without an account whose payments were all made with one active
// card in the bill's currency. Nothing is changed without the person (DECISIONS.md, section 2).
func (b records) cardOffers(r kernel.Reader, resolve func(string) string) ([]CardOffer, error) {
	dismissed, err := dismissedCardOffers(r)
	if err != nil {
		return nil, err
	}
	var open []domain.Recurring
	for _, item := range b.Items {
		if item.Active() && item.Amount.IsNegative() && item.AccountID == "" && !dismissed[item.ID] {
			open = append(open, item)
		}
	}
	if len(open) == 0 {
		return nil, nil
	}
	joined := b.joinedPayments()
	byName := b.expensesByName(resolve)
	var out []CardOffer
	for _, item := range open {
		txns := joined[item.ID]
		if len(txns) == 0 {
			txns = byName[normalizedName(resolve, item.Label)]
		}
		if len(txns) == 0 {
			continue
		}
		cardID := txns[0].AccountID
		if cardID == "" || slices.ContainsFunc(txns[1:], func(t domain.Transaction) bool { return t.AccountID != cardID }) {
			continue
		}
		card, ok := b.Account(cardID)
		if !ok || card.Archived || accountkind.OfType(card.Type) != accountkind.Cards || card.Currency != item.Amount.Currency {
			continue
		}
		out = append(out, CardOffer{ItemID: item.ID, Name: item.Label, CardID: card.ID, Card: card.Name, Count: len(txns)})
	}
	slices.SortStableFunc(out, func(a, b CardOffer) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ItemID, b.ItemID))
	})
	return out, nil
}

// joinedPayments collects transactions joined to each item by a match or a booking.
func (b records) joinedPayments() map[string][]domain.Transaction {
	out := map[string][]domain.Transaction{}
	seen := map[string]map[string]bool{}
	add := func(itemID string, t domain.Transaction) {
		if seen[itemID] == nil {
			seen[itemID] = map[string]bool{}
		}
		if seen[itemID][t.ID] {
			return
		}
		seen[itemID][t.ID] = true
		out[itemID] = append(out[itemID], t)
	}
	for key, txnID := range b.Matched {
		itemID, _, ok := strings.Cut(key, "|")
		if !ok {
			continue
		}
		if t, ok := b.Payment(txnID); ok {
			add(itemID, t)
		}
	}
	for key := range b.Marked {
		billID, dayText, ok := strings.Cut(key, "|")
		if !ok {
			continue
		}
		itemID, ok := bills.RecurringIDFromAccount(billID)
		if !ok {
			continue
		}
		due, err := time.Parse(time.DateOnly, dayText)
		if err != nil {
			continue
		}
		for _, side := range []string{"transaction", "out"} {
			if t, ok := b.Payment(transfer.RowID(bills.BookingID(itemID, due), side)); ok {
				add(itemID, t)
			}
		}
	}
	return out
}

// paymentsOf returns the transactions joined to one item by link, booking or match.
func (b records) paymentsOf(itemID string) []domain.Transaction {
	var out []domain.Transaction
	seen := map[string]bool{}
	add := func(t domain.Transaction) {
		if seen[t.ID] {
			return
		}
		seen[t.ID] = true
		out = append(out, t)
	}
	prefix := itemID + "|"
	for key, txnID := range b.Matched {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		if t, ok := b.Payment(txnID); ok {
			add(t)
		}
	}
	markedPrefix := bills.RecurringBill(itemID) + "|"
	for key := range b.Marked {
		dayText, ok := strings.CutPrefix(key, markedPrefix)
		if !ok {
			continue
		}
		due, err := time.Parse(time.DateOnly, dayText)
		if err != nil {
			continue
		}
		for _, side := range []string{"transaction", "out", "in"} {
			if t, ok := b.Payment(transfer.RowID(bills.BookingID(itemID, due), side)); ok {
				add(t)
			}
		}
	}
	return out
}

// expensesByName groups non-transfer expense transactions through today by their resolved name.
func (b records) expensesByName(resolve func(string) string) map[string][]domain.Transaction {
	out := map[string][]domain.Transaction{}
	for _, t := range b.Transactions {
		if !t.Amount.IsNegative() || t.IsTransfer() || t.IsBalanceCheckpoint() || dateutil.CalendarDayUTC(t.Date).After(b.Today) {
			continue
		}
		key := normalizedName(resolve, cmp.Or(t.Payee, t.Desc))
		if key == "" {
			continue
		}
		out[key] = append(out[key], t)
	}
	return out
}

func normalizedName(resolve func(string) string, raw string) string {
	name := strings.TrimSpace(raw)
	if name == "" {
		return ""
	}
	if resolve != nil {
		name = resolve(name)
	}
	return strings.ToLower(strings.TrimSpace(name))
}

func (s service) UseCard(ctx context.Context, itemID, cardID string) (kernel.Receipt, error) {
	return s.do(ctx, "useCard", func(tx *kernel.Tx) error {
		item, err := kernel.Require(tx, kernel.Recurring, itemID)
		if err != nil {
			return err
		}
		card, ok, err := kernel.Get(tx, kernel.Accounts, cardID)
		if err != nil {
			return err
		}
		switch {
		case !ok || card.Archived || accountkind.OfType(card.Type) != accountkind.Cards:
			return problem("account", ProblemAccount)
		case !item.Amount.IsNegative():
			return problem("account", ProblemAccount)
		case card.Currency != item.Amount.Currency:
			return problem("amount", ProblemCurrency, card.Name, card.Currency)
		case item.AccountID == cardID:
			return nil
		case item.AccountID != "":
			return kernel.ErrConflict
		}
		item.AccountID = cardID
		return kernel.Put(tx, kernel.Recurring, item)
	})
}

func (s service) DismissCardOffer(ctx context.Context, itemID string) (kernel.Receipt, error) {
	return s.do(ctx, "dismissCardOffer", func(tx *kernel.Tx) error {
		if _, err := kernel.Require(tx, kernel.Recurring, itemID); err != nil {
			return err
		}
		dismissed, err := dismissedCardOffers(tx)
		if err != nil {
			return err
		}
		if dismissed[itemID] {
			return nil
		}
		dismissed[itemID] = true
		raw, err := json.Marshal(slices.Sorted(maps.Keys(dismissed)))
		if err != nil {
			return fmt.Errorf("recurring: remember the declined card offer: %w", err)
		}
		return kernel.SetValue(tx, kernel.Values, cardOfferDismissedKey, string(raw))
	})
}
