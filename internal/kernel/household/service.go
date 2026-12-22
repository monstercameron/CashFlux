// SPDX-License-Identifier: MIT

package household

import (
	"context"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

type service struct {
	k      *kernel.Kernel
	device Device
	// changed tells the pages that something changed that is not a record, the way a commit does.
	changed func(ctx context.Context, command string)
	// pins is held while who is using the app or a PIN changes.
	pins *sync.Mutex
}

var _ API = service{}

// New returns the household area on k. device is where PINs and the person using the app are kept, and
// changed is called with the name of the command when one of them is another.
func New(k *kernel.Kernel, device Device, changed func(ctx context.Context, command string)) API {
	return service{k: k, device: device, changed: changed, pins: new(sync.Mutex)}
}

func query[T any](ctx context.Context, s service, run func(*facts) (T, error)) (T, error) {
	today := s.k.Today()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (T, error) {
		f, err := read(r, today)
		if err != nil {
			var none T
			return none, err
		}
		return run(f)
	})
}

func (s service) do(ctx context.Context, name string, needs kernel.Access, plan func(*kernel.Tx, *facts) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: needs, Plan: func(tx *kernel.Tx) error {
		f, err := read(tx, tx.Today())
		if err != nil {
			return err
		}
		return plan(tx, f)
	}})
}

func (s service) Page(ctx context.Context, view View) (Page, error) {
	return query(ctx, s, func(f *facts) (Page, error) {
		out, err := f.page(view)
		out.CanEdit, out.CanManage = s.k.Allows(kernel.EditRecords), s.k.Allows(kernel.ManageMembers)
		out.CanSplit = out.CanEdit && len(f.people) > 1
		return out, err
	})
}

func (s service) Open(ctx context.Context, id string) (Details, error) {
	out, err := query(ctx, s, func(f *facts) (Details, error) { return f.open(id) })
	if err != nil || out.Person == nil {
		return out, err
	}
	a, err := s.acting(ctx)
	if err != nil {
		return Details{}, err
	}
	_, out.Person.HasPIN = a.pins[id]
	out.Person.CanSetPIN = a.maySet(id)
	out.Person.AsksPIN = out.Person.CanSetPIN && a.asksPresent(id)
	return out, nil
}

func (s service) CostForm(ctx context.Context, costID string) (CostForm, error) {
	actorID := s.k.Actor().MemberID
	return query(ctx, s, func(f *facts) (CostForm, error) {
		if costID == "" {
			return f.costForm(nil, "", actorID)
		}
		saved, err := kernel.Require(f.r, kernel.SharedExpenses, costID)
		if err != nil {
			return CostForm{}, err
		}
		stamp, err := kernel.StampOf(f.r, kernel.SharedExpenses, costID)
		if err != nil {
			return CostForm{}, err
		}
		return f.costForm(&saved, stamp, actorID)
	})
}

func (s service) Parts(ctx context.Context, draft CostDraft) ([]Part, error) {
	return query(ctx, s, func(f *facts) ([]Part, error) { return f.partsOfDraft(draft) })
}

func (s service) Split(ctx context.Context, draft CostDraft) (kernel.Receipt, error) {
	return s.do(ctx, "household.split", kernel.EditRecords, func(tx *kernel.Tx, f *facts) error {
		c, err := f.check(draft, nil)
		if err != nil {
			return err
		}
		cost := c.record(domain.SharedExpense{ID: draft.ID, CreatedAt: tx.Now()})
		return kernel.Create(tx, kernel.SharedExpenses, cost, func(e *domain.SharedExpense) { e.CreatedAt = time.Time{} })
	})
}

func (s service) EditCost(ctx context.Context, edit CostEdit) (kernel.Receipt, error) {
	return s.do(ctx, "household.editCost", kernel.EditRecords, func(tx *kernel.Tx, f *facts) error {
		before, err := kernel.RequireStamp(tx, kernel.SharedExpenses, edit.ID, edit.Stamp)
		if err != nil {
			return err
		}
		c, err := f.check(edit.CostDraft, &before)
		if err != nil {
			return err
		}
		return kernel.Put(tx, kernel.SharedExpenses, c.record(before))
	})
}

func (s service) Pay(ctx context.Context, payment PaymentDraft) (kernel.Receipt, error) {
	return s.do(ctx, "household.pay", kernel.EditRecords, func(tx *kernel.Tx, f *facts) error { return f.pay(tx, payment) })
}

func (s service) RemoveEntry(ctx context.Context, id string) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "household.removeEntry", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		cost, err := kernel.Delete(tx, kernel.SharedExpenses, id)
		if err != nil || cost {
			return err
		}
		payment, err := kernel.Delete(tx, kernel.Settlements, id)
		if err == nil && !payment {
			err = kernel.ErrNotFound
		}
		return err
	}})
}

func (s service) Export(ctx context.Context) (File, error) {
	return query(ctx, s, (*facts).export)
}

func (s service) PersonForm(ctx context.Context, personID string) (PersonForm, error) {
	return query(ctx, s, func(f *facts) (PersonForm, error) { return f.personForm(personID) })
}

func (s service) AddPerson(ctx context.Context, draft PersonDraft) (kernel.Receipt, error) {
	return s.do(ctx, "household.addPerson", kernel.ManageMembers, func(tx *kernel.Tx, f *facts) error {
		return f.savePerson(tx, draft, nil)
	})
}

func (s service) EditPerson(ctx context.Context, edit PersonEdit) (kernel.Receipt, error) {
	return s.do(ctx, "household.editPerson", kernel.ManageMembers, func(tx *kernel.Tx, f *facts) error {
		before, err := kernel.RequireStamp(tx, kernel.Members, edit.ID, edit.Stamp)
		if err != nil {
			return err
		}
		return f.savePerson(tx, edit.PersonDraft, &before)
	})
}

func (s service) UseForNew(ctx context.Context, personID string) (kernel.Receipt, error) {
	return s.do(ctx, "household.useForNew", kernel.EditRecords, func(tx *kernel.Tx, f *facts) error {
		if !f.has(personID) {
			return kernel.ErrNotFound
		}
		return f.useForNew(tx, personID)
	})
}

func (s service) Leaving(ctx context.Context, personID string) (Leaving, error) {
	return query(ctx, s, func(f *facts) (Leaving, error) { return f.leaving(personID) })
}

func (s service) RemovePerson(ctx context.Context, personID, heirID string) (kernel.Receipt, error) {
	return s.do(ctx, "household.removePerson", kernel.ManageMembers, func(tx *kernel.Tx, f *facts) error {
		return f.remove(tx, personID, heirID)
	})
}
