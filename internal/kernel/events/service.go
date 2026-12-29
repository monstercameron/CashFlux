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
	return s.save(ctx, "events.add", func(tx *kernel.Tx) (outcome, error) {
		event, err := draft.event()
		if err != nil {
			return outcome{}, err
		}
		if event.Planned, err = draft.plan(tx, nil); err != nil {
			return outcome{}, err
		}
		event.CreatedAt = tx.Now()
		if err := kernel.Create(tx, kernel.Events, event, func(e *domain.Event) { e.CreatedAt = time.Time{} }); err != nil {
			return outcome{}, err
		}
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return outcome{}, err
		}
		return b.suggest(tx, event)
	})
}

func (s service) Edit(ctx context.Context, edit Edit) (Tagged, error) {
	return s.save(ctx, "events.edit", func(tx *kernel.Tx) (outcome, error) {
		before, err := kernel.RequireStamp(tx, kernel.Events, edit.ID, edit.Stamp)
		if err != nil {
			return outcome{}, err
		}
		event, err := edit.event()
		if err != nil {
			return outcome{}, err
		}
		if event.Planned, err = edit.plan(tx, before.Planned); err != nil {
			return outcome{}, err
		}
		event.Icon, event.CreatedAt = before.Icon, before.CreatedAt
		if err := kernel.Put(tx, kernel.Events, event); err != nil {
			return outcome{}, err
		}
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return outcome{}, err
		}
		return outcome{proposed: b.proposed(event)}, nil
	})
}

// outcome is how many payments a command took, and how many still wait for an answer.
type outcome struct{ taken, proposed int }

func (s service) save(ctx context.Context, name string, plan func(*kernel.Tx) (outcome, error)) (Tagged, error) {
	var done outcome
	receipt, err := s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) (err error) {
		done, err = plan(tx)
		return err
	}})
	if err != nil {
		return Tagged{}, err
	}
	return Tagged{Receipt: receipt, Transactions: done.taken, Proposed: done.proposed}, nil
}

func (s service) Remove(ctx context.Context, id string) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "events.remove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if _, err := kernel.Require(tx, kernel.Events, id); err != nil {
			return err
		}
		if err := Forget(tx, id); err != nil {
			return err
		}
		_, err := kernel.Delete(tx, kernel.Events, id)
		return err
	}})
}

// Forget takes the transactions out of an event that is gone.
func Forget(tx *kernel.Tx, id string) error {
	links, err := kernel.List(tx, kernel.TxnLinks)
	if err != nil {
		return err
	}
	for _, link := range links {
		if link.EventID != id {
			continue
		}
		if _, err := kernel.Delete(tx, kernel.TxnLinks, link.ID); err != nil {
			return err
		}
	}
	return nil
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
		problems.CheckDay("firstDay", event.Start)
	}
	if !d.LastDay.IsZero() {
		event.End = dateutil.DayStart(d.LastDay)
		problems.CheckDay("lastDay", event.End)
		if event.End.Before(event.Start) {
			problems.Add("lastDay", ProblemLastDay, event.Start)
		}
	}
	return event, problems.Err()
}
