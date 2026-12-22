// SPDX-License-Identifier: MIT

package events

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the events area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) Add(ctx context.Context, draft Draft) (Tagged, error) {
	return s.save(ctx, "events.add", func(tx *kernel.Tx) (int, error) {
		event, err := draft.event()
		if err != nil {
			return 0, err
		}
		event.CreatedAt = tx.Now()
		if err := kernel.Create(tx, kernel.Events, event, func(e *domain.Event) { e.CreatedAt = time.Time{} }); err != nil {
			return 0, err
		}
		return tag(tx, event, func(time.Time) bool { return false })
	})
}

func (s service) Edit(ctx context.Context, edit Edit) (Tagged, error) {
	return s.save(ctx, "events.edit", func(tx *kernel.Tx) (int, error) {
		before, err := kernel.RequireStamp(tx, kernel.Events, edit.ID, edit.Stamp)
		if err != nil {
			return 0, err
		}
		event, err := edit.event()
		if err != nil {
			return 0, err
		}
		event.Icon, event.CreatedAt = before.Icon, before.CreatedAt
		if err := kernel.Put(tx, kernel.Events, event); err != nil {
			return 0, err
		}
		return tag(tx, event, before.Covers)
	})
}

func (s service) save(ctx context.Context, name string, plan func(*kernel.Tx) (int, error)) (Tagged, error) {
	var tagged int
	receipt, err := s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		n, err := plan(tx)
		tagged = n
		return err
	}})
	if err != nil {
		return Tagged{}, err
	}
	return Tagged{Receipt: receipt, Transactions: tagged}, nil
}

func (s service) Remove(ctx context.Context, id string) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "events.remove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if _, err := kernel.Require(tx, kernel.Events, id); err != nil {
			return err
		}
		links, err := kernel.List(tx, kernel.TxnLinks)
		if err != nil {
			return err
		}
		for _, link := range links {
			if !belongsTo(link, id) {
				continue
			}
			if _, err := kernel.Delete(tx, kernel.TxnLinks, link.ID); err != nil {
				return err
			}
		}
		_, err = kernel.Delete(tx, kernel.Events, id)
		return err
	}})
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
		if _, err := kernel.Require(tx, kernel.Transactions, transactionID); err != nil {
			return err
		}
		links, err := kernel.List(tx, kernel.TxnLinks)
		if err != nil {
			return err
		}
		already := false
		for _, link := range links {
			if !belongsTo(link, eventID) || link.Primary() != transactionID {
				continue
			}
			already = true
			if tagged {
				continue
			}
			if _, err := kernel.Delete(tx, kernel.TxnLinks, link.ID); err != nil {
				return err
			}
		}
		if tagged && !already {
			return kernel.Put(tx, kernel.TxnLinks, newLink(eventID, transactionID, tx.Now()))
		}
		return nil
	}})
}

// event checks a draft and turns it into a record.
func (d Draft) event() (domain.Event, error) {
	event := domain.Event{ID: d.ID, Name: strings.TrimSpace(d.Name), Note: strings.TrimSpace(d.Note)}
	var problems kernel.Problems
	if event.Name == "" {
		problems.Add("name", ProblemName)
	}
	if d.FirstDay.IsZero() {
		problems.Add("firstDay", ProblemFirstDay)
	} else {
		event.Start = dateutil.DayStart(d.FirstDay)
	}
	if !d.LastDay.IsZero() {
		event.End = dateutil.DayStart(d.LastDay)
		if event.End.Before(event.Start) {
			problems.Add("lastDay", ProblemLastDay, event.Start)
		}
	}
	return event, problems.Err()
}

// tag links every untagged transaction the event covers, except on days covered says were
// already part of it: the person has had the chance to take those out. Transfers move money
// between the household's own accounts and income arrives whether or not there is an event, so
// neither is part of what an event cost. A refund is: its category is one for spending.
func tag(tx *kernel.Tx, event domain.Event, covered func(time.Time) bool) (int, error) {
	transactions, err := kernel.List(tx, kernel.Transactions)
	if err != nil {
		return 0, err
	}
	categories, err := kernel.ByID(tx, kernel.Categories)
	if err != nil {
		return 0, err
	}
	links, err := kernel.List(tx, kernel.TxnLinks)
	if err != nil {
		return 0, err
	}
	tagged := members(links)[event.ID]
	count := 0
	for _, txn := range transactions {
		if txn.IsTransfer() || categories[txn.CategoryID].Kind == domain.KindIncome || !event.Covers(txn.Date) || covered(txn.Date) || tagged[txn.ID] {
			continue
		}
		if err := kernel.Put(tx, kernel.TxnLinks, newLink(event.ID, txn.ID, tx.Now())); err != nil {
			return 0, err
		}
		count++
	}
	return count, nil
}

// newLink has an id made from both ends, so the same pair can never be linked twice.
func newLink(eventID, transactionID string, now time.Time) domain.TxnLink {
	return domain.TxnLink{
		ID:        "event-" + eventID + "-" + transactionID,
		Kind:      domain.TxnLinkEventTxn,
		TxnIDs:    []string{transactionID},
		EventID:   eventID,
		CreatedAt: now,
	}
}

func belongsTo(link domain.TxnLink, eventID string) bool {
	return link.Kind == domain.TxnLinkEventTxn && link.EventID == eventID
}
