// SPDX-License-Identifier: MIT

package events

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

func (s service) Choosing(ctx context.Context, eventID string) (Choosing, error) {
	today := s.k.Today()
	out, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (Choosing, error) {
		event, err := kernel.Require(r, kernel.Events, eventID)
		if err != nil {
			return Choosing{}, err
		}
		b, err := readBooks(r, today)
		if err != nil {
			return Choosing{}, err
		}
		row, err := b.row(event, today)
		if err != nil {
			return Choosing{}, err
		}
		out := Choosing{Event: row, Short: isShort(event)}
		words := wordsOf(event.Name)
		for _, t := range b.newest() {
			place, on := b.placeOf(event, t)
			if !on {
				continue
			}
			ref, others, err := b.ref(event.ID, t.ID)
			if err != nil {
				return Choosing{}, err
			}
			later := isLater(t, b.today)
			payment := Payment{Ref: ref, Events: others, Day: dateutil.DayStart(t.Date), Payee: b.payee(t), Category: b.categories[t.CategoryID].Name,
				Account: b.accounts[t.AccountID].Name, Amount: t.Amount, LeftOut: isLeftOut(t, b.today), Later: later, Place: place}
			if place == Proposed {
				payment.Why = b.why(words, t)
				payment.Suggested = suggested(event, payment.Why)
			}
			out.Payments = append(out.Payments, payment)
		}
		return out, nil
	})
	out.CanEdit = s.k.Allows(kernel.EditRecords)
	return out, err
}

func (s service) Choose(ctx context.Context, choice Choice) (Tagged, error) {
	return s.save(ctx, "events.choose", func(tx *kernel.Tx) (outcome, error) {
		event, err := kernel.Require(tx, kernel.Events, choice.EventID)
		if err != nil {
			return outcome{}, err
		}
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return outcome{}, err
		}
		if err := b.check(event, choice); err != nil {
			return outcome{}, err
		}
		done := outcome{}
		for _, ref := range choice.Take {
			taken, err := b.take(tx, event.ID, ref.ID)
			if err != nil {
				return outcome{}, err
			}
			if taken {
				done.taken++
			}
		}
		for _, ref := range choice.Leave {
			if err := b.leave(tx, event.ID, ref.ID); err != nil {
				return outcome{}, err
			}
		}
		done.proposed = b.proposed(event)
		return done, nil
	})
}

func (s service) SetTagged(ctx context.Context, eventID, transactionID string, tagged bool) (kernel.Receipt, error) {
	name := "events.untag"
	if tagged {
		name = "events.tag"
	}
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if _, err := kernel.Require(tx, kernel.Events, eventID); err != nil {
			return err
		}
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return err
		}
		if !tagged {
			return b.leave(tx, eventID, transactionID)
		}
		_, err = b.take(tx, eventID, transactionID)
		return err
	}})
}

func (s service) Cost(ctx context.Context, transactionIDs []string) (kernel.Total, error) {
	today := s.k.Today()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (kernel.Total, error) {
		b, err := readBooks(r, today)
		if err != nil {
			return kernel.Total{}, err
		}
		chosen := make(map[string]bool, len(transactionIDs))
		for _, id := range transactionIDs {
			chosen[id] = true
		}
		_, _, _, net, err := b.sum(chosen)
		return net, err
	})
}

// check refuses an answer about anything else than what Choosing shows now.
func (b *books) check(event domain.Event, choice Choice) error {
	asked := make(map[string]bool)
	for i, ref := range slices.Concat(choice.Take, choice.Leave) {
		taking := i < len(choice.Take)
		if before, twice := asked[ref.ID]; twice && before != taking {
			return fmt.Errorf("%w: transaction %q is taken and left out", kernel.ErrInvalid, ref.ID)
		}
		asked[ref.ID] = taking
		t, ok := b.byID[ref.ID]
		if !ok {
			return fmt.Errorf("%w: transaction %q", kernel.ErrNotFound, ref.ID)
		}
		now, _, err := b.ref(event.ID, t.ID)
		if err != nil {
			return err
		}
		if now.Stamp != ref.Stamp {
			return fmt.Errorf("%w: transaction %q", kernel.ErrConflict, ref.ID)
		}
		if _, on := b.placeOf(event, t); !on {
			return fmt.Errorf("%w: transaction %q is no payment of event %q", kernel.ErrInvalid, ref.ID, event.ID)
		}
	}
	return nil
}

// ref returns how a payment stands now, and the names of the other events it is part of.
func (b *books) ref(eventID, transactionID string) (Ref, []string, error) {
	stamp, err := kernel.StampOf(b.r, kernel.Transactions, transactionID)
	if err != nil {
		return Ref{}, nil, err
	}
	var others []domain.Event
	for id, has := range b.taken {
		if event, ok := b.events[id]; ok && id != eventID && has[transactionID] {
			others = append(others, event)
		}
	}
	slices.SortFunc(others, func(x, y domain.Event) int {
		return cmp.Or(strings.Compare(x.Name, y.Name), strings.Compare(x.ID, y.ID))
	})
	var names []string
	for _, event := range others {
		stamp += kernel.Stamp(" " + event.ID)
		names = append(names, event.Name)
	}
	return Ref{ID: transactionID, Stamp: stamp}, names, nil
}

// suggest takes the payments that most likely belong to a new event. The others stay proposed.
func (b *books) suggest(tx *kernel.Tx, event domain.Event) (outcome, error) {
	words, done := wordsOf(event.Name), outcome{}
	for _, t := range b.transactions {
		if place, on := b.placeOf(event, t); !on || place != Proposed || !suggested(event, b.why(words, t)) {
			continue
		}
		if _, err := b.take(tx, event.ID, t.ID); err != nil {
			return outcome{}, err
		}
		done.taken++
	}
	done.proposed = b.proposed(event)
	return done, nil
}

// take makes a transaction part of an event, and reports whether it was not before.
func (b *books) take(tx *kernel.Tx, eventID, transactionID string) (bool, error) {
	if _, ok := b.byID[transactionID]; !ok {
		return false, kernel.ErrNotFound
	}
	if b.taken[eventID][transactionID] {
		return false, nil
	}
	if err := b.unlink(tx, domain.TxnLinkNotInEvent, eventID, transactionID); err != nil {
		return false, err
	}
	put(b.taken, eventID, transactionID)
	delete(b.left[eventID], transactionID)
	return true, kernel.Put(tx, kernel.TxnLinks, domain.EventLink(eventID, transactionID, tx.Now()))
}

// leave takes a transaction out of an event, and remembers it, so that it is not proposed again.
func (b *books) leave(tx *kernel.Tx, eventID, transactionID string) error {
	if _, ok := b.byID[transactionID]; !ok {
		return kernel.ErrNotFound
	}
	if err := b.unlink(tx, domain.TxnLinkEventTxn, eventID, transactionID); err != nil {
		return err
	}
	delete(b.taken[eventID], transactionID)
	if b.left[eventID][transactionID] {
		return nil
	}
	put(b.left, eventID, transactionID)
	return kernel.Put(tx, kernel.TxnLinks, domain.NotInEventLink(eventID, transactionID, tx.Now()))
}

// unlink deletes the links of one kind between an event and a transaction. Older ones can have any id.
func (b *books) unlink(tx *kernel.Tx, kind domain.TxnLinkKind, eventID, transactionID string) error {
	for _, link := range b.links {
		if link.Kind != kind || link.EventID != eventID || link.Primary() != transactionID {
			continue
		}
		if _, err := kernel.Delete(tx, kernel.TxnLinks, link.ID); err != nil {
			return err
		}
	}
	return nil
}
