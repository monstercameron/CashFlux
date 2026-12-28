// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/plainname"
)

type heldReport struct {
	version  kernel.Version
	today    time.Time
	memberID string
	canEdit  bool
	view     View
	report   *report
	summary  Page
}

type service struct {
	k    *kernel.Kernel
	mu   sync.Mutex
	held *heldReport
}

var _ API = (*service)(nil)

// New returns the reports area on k.
func New(k *kernel.Kernel) API { return &service{k: k} }

// ask answers a question about the facts.
func ask[T any](ctx context.Context, s *service, answer func(*facts) (T, error)) (T, error) {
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
func askView[T any](ctx context.Context, s *service, view View, answer func(*report) (T, error)) (T, error) {
	return ask(ctx, s, func(f *facts) (T, error) {
		r, err := f.reportOf(view)
		if err != nil {
			var none T
			return none, err
		}
		return answer(r)
	})
}

func sameView(a, b View) bool {
	return a.Time.Kind == b.Time.Kind &&
		a.Time.Months == b.Time.Months &&
		a.Time.From.Equal(b.Time.From) &&
		a.Time.To.Equal(b.Time.To) &&
		a.Against == b.Against &&
		a.BankID == b.BankID &&
		a.Kind == b.Kind &&
		a.By == b.By &&
		a.MostChanged == b.MostChanged &&
		slices.Equal(a.AccountIDs, b.AccountIDs) &&
		slices.Equal(a.MemberIDs, b.MemberIDs)
}

func (s *service) Page(ctx context.Context, view View) (Page, error) {
	return ask(ctx, s, func(f *facts) (Page, error) { return f.page(view, s.k.Allows(kernel.EditRecords)) })
}

func (s *service) Summary(ctx context.Context, view View) (Page, error) {
	return ask(ctx, s, func(f *facts) (Page, error) {
		canEdit := s.k.Allows(kernel.EditRecords)
		r, out, err := f.summary(view, canEdit)
		if err != nil {
			return Page{}, err
		}
		s.mu.Lock()
		if out.Empty || r == nil {
			s.held = nil
		} else {
			r.r = nil // never retain a query's Reader past its Query call
			s.held = &heldReport{
				version:  out.Version,
				today:    f.today,
				memberID: f.memberID,
				canEdit:  canEdit,
				view:     r.view,
				report:   r,
				summary:  out,
			}
		}
		s.mu.Unlock()
		return out, nil
	})
}

func (s *service) Section(ctx context.Context, view View, wantVersion kernel.Version, section Section) (Page, error) {
	stale := false
	out, err := kernel.Query(ctx, s.k, func(reader kernel.Reader) (Page, error) {
		curVersion := kernel.SnapshotVersion(reader)
		now := s.k.Now()
		today := dateutil.CalendarDayUTC(now)
		memberID := s.k.Actor().MemberID
		canEdit := s.k.Allows(kernel.EditRecords)

		if wantVersion != 0 && curVersion != wantVersion {
			s.mu.Lock()
			if s.held != nil && s.held.version != curVersion {
				s.held = nil
			}
			s.mu.Unlock()
			// Signal mismatch outside kernel.Query so Query does not retry it into ErrBusy.
			stale = true
			return Page{}, nil
		}

		// Fast path: reuse the single held report snapshot when version, day, actor, and settled view match.
		s.mu.Lock()
		h := s.held
		if h != nil && h.version == curVersion && h.today.Equal(today) && h.memberID == memberID && h.canEdit == canEdit {
			h.report.r = reader
			settled, err := h.report.settle(view)
			if err == nil && sameView(h.view, settled) {
				defer func() {
					h.report.r = nil
					s.mu.Unlock()
				}()
				return fillSection(h.report, h.summary, section)
			}
			h.report.r = nil
		}
		s.mu.Unlock()

		f, err := read(reader, now, memberID)
		if err != nil {
			return Page{}, err
		}
		r, sum, err := f.summary(view, canEdit)
		if err != nil || sum.Empty {
			return sum, err
		}
		return fillSection(r, sum, section)
	})
	if err != nil {
		return Page{}, err
	}
	if stale {
		return Page{}, kernel.ErrStale
	}
	return out, nil
}

func fillSection(r *report, sum Page, section Section) (Page, error) {
	out := Page{
		Version:     sum.Version,
		Today:       sum.Today,
		CanEdit:     sum.CanEdit,
		Span:        sum.Span,
		StepKind:    sum.StepKind,
		Before:      sum.Before,
		Against:     sum.Against,
		In:          sum.In,
		Out:         sum.Out,
		Kept:        sum.Kept,
		KeptPercent: sum.KeptPercent,
	}
	switch section {
	case SectionSummary:
		return sum, nil
	case SectionChart:
		if err := r.fillChart(&out); err != nil {
			return Page{}, err
		}
		return out, nil
	case SectionReasons:
		if err := r.fillReasons(&out); err != nil {
			return Page{}, err
		}
		return out, nil
	default:
		return Page{}, kernel.ErrNotFound
	}
}

func (s *service) Line(ctx context.Context, view View, lineID string, payments int) (Detail, error) {
	return askView(ctx, s, view, func(r *report) (Detail, error) { return r.detail(lineID, payments) })
}

func (s *service) Table(ctx context.Context, view View) (Table, error) {
	return askView(ctx, s, view, (*report).table)
}

func (s *service) Full(ctx context.Context, view View) (Full, error) {
	return askView(ctx, s, view, (*report).full)
}

func (s *service) File(ctx context.Context, view View, request FileRequest) (File, error) {
	return ask(ctx, s, func(f *facts) (File, error) { return f.file(view, request) })
}

func (s *service) Tax(ctx context.Context, year int) (Tax, error) {
	return ask(ctx, s, func(f *facts) (Tax, error) { return f.tax(year, s.k.Allows(kernel.EditRecords)) })
}

func (s *service) Copies(ctx context.Context) ([]Copy, error) {
	return kernel.Query(ctx, s.k, readCopies)
}

// do runs a command that needs the facts.
func (s *service) do(ctx context.Context, name string, needs kernel.Access, plan func(*kernel.Tx, *facts) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: needs, Plan: func(tx *kernel.Tx) error {
		f, err := read(tx, tx.Now(), tx.Actor().MemberID)
		if err != nil {
			return err
		}
		return plan(tx, f)
	}})
}

func (s *service) Choose(ctx context.Context, time Time, against Against) (kernel.Receipt, error) {
	return s.do(ctx, "reports.choose", kernel.EditOwn, func(tx *kernel.Tx, f *facts) error {
		if err := time.check(); err != nil {
			return err
		}
		if !against.known() {
			return kernel.ErrInvalid
		}
		return f.change(tx, func(own kept) (kept, error) {
			own.Time, own.Against = keep(time), against
			return own, nil
		})
	})
}

func (s *service) SaveView(ctx context.Context, viewID, name string, view View) (kernel.Receipt, error) {
	return s.do(ctx, "reports.saveView", kernel.EditOwn, func(tx *kernel.Tx, f *facts) error {
		name := plainname.Clean(name)
		var problems kernel.Problems
		if !kernel.Seen(name) {
			problems.Add("name", ProblemName)
		}
		if err := problems.Err(); err != nil {
			return err
		}
		if err := view.Time.check(); err != nil {
			return err
		}
		if !view.Against.known() {
			return kernel.ErrInvalid
		}
		view, err := f.settle(view)
		if err != nil {
			return err
		}
		return f.change(tx, func(own kept) (kept, error) { return own.with(viewID, name, view) })
	})
}

func (s *service) ForgetView(ctx context.Context, viewID string) (kernel.Receipt, error) {
	return s.do(ctx, "reports.forgetView", kernel.EditOwn, func(tx *kernel.Tx, f *facts) error {
		return f.change(tx, func(own kept) (kept, error) { return own.without(viewID) })
	})
}

func (s *service) EditTax(ctx context.Context, edit TaxEdit) (kernel.Receipt, error) {
	return s.do(ctx, "reports.editTax", kernel.EditRecords, func(tx *kernel.Tx, f *facts) error { return f.editTax(tx, edit) })
}

func (s *service) RemoveCopy(ctx context.Context, copyID string) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "reports.removeCopy", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return removeCopy(tx, copyID)
	}})
}
