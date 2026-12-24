// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the reports area on k.
func New(k *kernel.Kernel) API { return service{k} }

// ask answers a question about the facts.
func ask[T any](ctx context.Context, s service, answer func(*facts) (T, error)) (T, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (T, error) {
		f, err := read(r, s.k.Now(), s.k.Actor().MemberID)
		if err != nil {
			var none T
			return none, err
		}
		return answer(f)
	})
}

// askView answers a question about a view.
func askView[T any](ctx context.Context, s service, view View, answer func(*report) (T, error)) (T, error) {
	return ask(ctx, s, func(f *facts) (T, error) {
		r, err := f.reportOf(view)
		if err != nil {
			var none T
			return none, err
		}
		return answer(r)
	})
}

func (s service) Page(ctx context.Context, view View) (Page, error) {
	return ask(ctx, s, func(f *facts) (Page, error) { return f.page(view, s.k.Allows(kernel.EditRecords)) })
}

func (s service) Line(ctx context.Context, view View, lineID string, payments int) (Detail, error) {
	return askView(ctx, s, view, func(r *report) (Detail, error) { return r.detail(lineID, payments) })
}

func (s service) Table(ctx context.Context, view View) (Table, error) {
	return askView(ctx, s, view, (*report).table)
}

func (s service) Full(ctx context.Context, view View) (Full, error) {
	return askView(ctx, s, view, (*report).full)
}

func (s service) File(ctx context.Context, view View, request FileRequest) (File, error) {
	return ask(ctx, s, func(f *facts) (File, error) { return f.file(view, request) })
}

func (s service) Tax(ctx context.Context, year int) (Tax, error) {
	return ask(ctx, s, func(f *facts) (Tax, error) { return f.tax(year, s.k.Allows(kernel.EditRecords)) })
}

func (s service) Copies(ctx context.Context) ([]Copy, error) {
	return kernel.Query(ctx, s.k, readCopies)
}

// do runs a command that needs the facts.
func (s service) do(ctx context.Context, name string, needs kernel.Access, plan func(*kernel.Tx, *facts) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: needs, Plan: func(tx *kernel.Tx) error {
		f, err := read(tx, tx.Now(), tx.Actor().MemberID)
		if err != nil {
			return err
		}
		return plan(tx, f)
	}})
}

func (s service) Choose(ctx context.Context, time Time, against Against) (kernel.Receipt, error) {
	return s.do(ctx, "reports.choose", kernel.EditOwn, func(tx *kernel.Tx, f *facts) error {
		own, err := f.kept()
		if err != nil {
			return err
		}
		own.Time, own.Against = keep(time), against
		return f.save(tx, own)
	})
}

func (s service) SaveView(ctx context.Context, viewID, name string, view View) (kernel.Receipt, error) {
	return s.do(ctx, "reports.saveView", kernel.EditOwn, func(tx *kernel.Tx, f *facts) error {
		var problems kernel.Problems
		if strings.TrimSpace(name) == "" {
			problems.Add("name", ProblemName)
		}
		if err := problems.Err(); err != nil {
			return err
		}
		own, err := f.kept()
		if err != nil {
			return err
		}
		if view, err = f.settle(view); err != nil {
			return err
		}
		if own, err = own.with(viewID, name, view); err != nil {
			return err
		}
		return f.save(tx, own)
	})
}

func (s service) ForgetView(ctx context.Context, viewID string) (kernel.Receipt, error) {
	return s.do(ctx, "reports.forgetView", kernel.EditOwn, func(tx *kernel.Tx, f *facts) error {
		own, err := f.kept()
		if err != nil {
			return err
		}
		if own, err = own.without(viewID); err != nil {
			return err
		}
		return f.save(tx, own)
	})
}

func (s service) EditTax(ctx context.Context, edit TaxEdit) (kernel.Receipt, error) {
	return s.do(ctx, "reports.editTax", kernel.EditRecords, func(tx *kernel.Tx, f *facts) error { return f.editTax(tx, edit) })
}

func (s service) RemoveCopy(ctx context.Context, copyID string) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "reports.removeCopy", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return removeCopy(tx, copyID)
	}})
}
