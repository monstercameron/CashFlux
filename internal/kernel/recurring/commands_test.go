// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Every command of the recurring area refuses a viewer, leaves nothing behind when a commit fails,
// and restores the household when undone.
func TestEveryCommand(t *testing.T) {
	type command struct {
		prepare func(*testing.T) (*kerneltest.Fixture, API)
		run     func(context.Context, API) (kernel.Receipt, error)
	}
	commands := map[string]command{
		"Add": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) { return setup(t) },
			run:     func(ctx context.Context, api API) (kernel.Receipt, error) { return api.Add(ctx, draft("ins")) },
		},
		"Edit": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) { return setup(t, bill("gym", day(3, 15))) },
			run: func(ctx context.Context, api API) (kernel.Receipt, error) {
				form, err := api.Form(ctx, "gym")
				if err != nil {
					return kernel.Receipt{}, err
				}
				form.Name = "Club"
				return api.Edit(ctx, form)
			},
		},
		"Remove": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) { return setup(t, bill("gym", day(3, 15))) },
			run:     func(ctx context.Context, api API) (kernel.Receipt, error) { return api.Remove(ctx, "gym") },
		},
		"Pause": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) { return setup(t, bill("gym", day(3, 15))) },
			run:     func(ctx context.Context, api API) (kernel.Receipt, error) { return api.Pause(ctx, "gym", true) },
		},
		"Pay": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) { return setup(t, bill("gym", day(3, 15))) },
			run: func(ctx context.Context, api API) (kernel.Receipt, error) {
				paid, err := api.Pay(ctx, Payment{ID: "gym", Due: day(3, 15)})
				return paid.Receipt, err
			},
		},
		"MarkPaid": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) { return setup(t, bill("gym", day(3, 15))) },
			run: func(ctx context.Context, api API) (kernel.Receipt, error) {
				return api.MarkPaid(ctx, bills.RecurringBill("gym"), day(3, 15))
			},
		},
		"MarkAllPaid": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) { return setup(t, bill("gym", day(3, 15))) },
			run: func(ctx context.Context, api API) (kernel.Receipt, error) {
				return api.MarkAllPaid(ctx, Bill{ID: bills.RecurringBill("gym"), Due: day(3, 15)})
			},
		},
		"Skip": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) { return setup(t, bill("gym", day(3, 15))) },
			run:     func(ctx context.Context, api API) (kernel.Receipt, error) { return api.Skip(ctx, "gym", day(3, 15)) },
		},
		"Move": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) { return setup(t, bill("gym", day(3, 25))) },
			run: func(ctx context.Context, api API) (kernel.Receipt, error) {
				return api.Move(ctx, "gym", day(3, 25), day(3, 28))
			},
		},
		"SetKeep": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) { return setup(t) },
			run:     func(ctx context.Context, api API) (kernel.Receipt, error) { return api.SetKeep(ctx, usd(50000)) },
		},
		"PostDue": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) {
				g := bill("gym", day(3, 15))
				g.Autopost = true
				return setup(t, g)
			},
			run: func(ctx context.Context, api API) (kernel.Receipt, error) {
				posted, err := api.PostDue(ctx)
				return posted.Receipt, err
			},
		},
		"Match": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) {
				f, api := setup(t, bill("gym", day(3, 15)))
				kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "bank", AccountID: "chk",
					Date: day(3, 16), Desc: "GYM", Amount: usd(-3000), Source: domain.TxnSourceImported})
				return f, api
			},
			run: func(ctx context.Context, api API) (kernel.Receipt, error) { return api.Match(ctx) },
		},
		"Unmatch": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) {
				f, api := setup(t, bill("gym", day(3, 15)))
				kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "bank", AccountID: "chk",
					Date: day(3, 16), Desc: "GYM", Amount: usd(-3000), Source: domain.TxnSourceImported})
				kerneltest.Seed(t, f, kernel.TxnLinks, matched("gym", day(3, 15), "bank", kerneltest.Now))
				return f, api
			},
			run: func(ctx context.Context, api API) (kernel.Receipt, error) {
				return api.Unmatch(ctx, Match{TransactionID: "bank"})
			},
		},
		"AcceptPrice": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) { return setup(t, bill("gym", day(3, 15))) },
			run: func(ctx context.Context, api API) (kernel.Receipt, error) {
				return api.AcceptPrice(ctx, PriceChange{ID: "gym", Price: usd(3500)})
			},
		},
		"QuestionPrice": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) { return setup(t, bill("gym", day(3, 15))) },
			run: func(ctx context.Context, api API) (kernel.Receipt, error) {
				return api.QuestionPrice(ctx, PriceQuestion{TaskID: "t1", ID: "gym", OldPrice: usd(2500)})
			},
		},
		"Track": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) { return setup(t) },
			run: func(ctx context.Context, api API) (kernel.Receipt, error) {
				return api.Track(ctx, Charge{ID: "radio", Name: "Radio", Amount: usd(-1000),
					Cadence: domain.CadenceMonthly, LastSeen: day(3, 10), AccountID: "chk"})
			},
		},
		"Dismiss": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) { return setup(t) },
			run: func(ctx context.Context, api API) (kernel.Receipt, error) {
				return api.Dismiss(ctx, "sig-radio", "Radio")
			},
		},
		"Restore": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) {
				f, api := setup(t)
				if _, err := api.Dismiss(t.Context(), "sig-radio", "Radio"); err != nil {
					t.Fatal(err)
				}
				return f, api
			},
			run: func(ctx context.Context, api API) (kernel.Receipt, error) { return api.Restore(ctx, "sig-radio") },
		},
		"Confirm": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) { return setup(t) },
			run:     func(ctx context.Context, api API) (kernel.Receipt, error) { return api.Confirm(ctx, "Radio") },
		},
		"Cancel": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) { return setup(t) },
			run:     func(ctx context.Context, api API) (kernel.Receipt, error) { return api.Cancel(ctx, "Radio") },
		},
		"Uncancel": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) {
				f, api := setup(t)
				kerneltest.Seed(t, f, kernel.Cancellations, domain.SubscriptionCancellation{ID: "c1", SubName: "Radio", CancelledOn: day(1, 1)})
				return f, api
			},
			run: func(ctx context.Context, api API) (kernel.Receipt, error) { return api.Uncancel(ctx, "Radio") },
		},
		"Ignore": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) { return setup(t) },
			run:     func(ctx context.Context, api API) (kernel.Receipt, error) { return api.Ignore(ctx, "Bakery") },
		},
		"Unignore": {
			prepare: func(t *testing.T) (*kerneltest.Fixture, API) {
				f, api := setup(t)
				kerneltest.Seed(t, f, kernel.Ignores, domain.SubscriptionIgnore{ID: "i1", SubName: "Bakery", IgnoredOn: day(1, 1)})
				return f, api
			},
			run: func(ctx context.Context, api API) (kernel.Receipt, error) { return api.Unignore(ctx, "Bakery") },
		},
	}
	for _, name := range slices.Sorted(maps.Keys(commands)) {
		t.Run(name, func(t *testing.T) {
			f, api := commands[name].prepare(t)
			before := f.Store.Dump()

			f.Identity.Become(domain.RoleViewer)
			if _, err := commands[name].run(t.Context(), api); !errors.Is(err, kernel.ErrForbidden) {
				t.Errorf("viewer: got %v, want ErrForbidden", err)
			}
			f.Identity.Become(domain.RoleOwner)
			full := errors.New("disk full")
			f.Store.FailCommits(full)
			if _, err := commands[name].run(t.Context(), api); !errors.Is(err, full) {
				t.Errorf("disk full: got %v, want %v", err, full)
			}
			f.Store.FailCommits(nil)
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Fatal("a refused or failed command changed something")
			}

			receipt, err := commands[name].run(t.Context(), api)
			if err != nil || !receipt.Changed() {
				t.Fatalf("command: receipt %+v, err %v", receipt, err)
			}
			if _, err := f.Undo(t.Context(), receipt); err != nil {
				t.Fatalf("undo: %v", err)
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("undo left something behind:\ngot  %v\nwant %v", f.Store.Dump(), before)
			}
		})
	}
}

func TestEmptyHousehold(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = Reactions(), Invariants() })
	api := New(f.Kernel)
	if p, err := api.Page(t.Context(), View{}); err != nil || !p.Empty || !p.CanEdit {
		t.Errorf("page: %+v, %v", p, err)
	}
	if r, err := api.Review(t.Context()); err != nil || r.Count != 0 {
		t.Errorf("review: %+v, %v", r, err)
	}
	if _, err := api.Choices(t.Context()); err != nil {
		t.Errorf("choices: %v", err)
	}
	if later, err := api.Later(t.Context()); err != nil || len(later) != 0 {
		t.Errorf("later: %+v, %v", later, err)
	}
	if _, err := api.Export(t.Context(), View{}); err != nil {
		t.Errorf("export: %v", err)
	}
	if _, err := api.Item(t.Context(), "any"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("item: %v", err)
	}
	if _, err := api.Form(t.Context(), "any"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("form: %v", err)
	}
	_, err := api.Moves(t.Context(), bills.RecurringBill("any"), day(3, 18))
	refused(t, err, ProblemNotDue)

	// Commands that need an existing item refuse cleanly.
	for name, err := range map[string]error{
		"Edit":          errOf(api.Edit(t.Context(), Form{Draft: Draft{ID: "any", Name: "X", Amount: usd(-100), Cadence: domain.CadenceMonthly}})),
		"Remove":        errOf(api.Remove(t.Context(), "any")),
		"Pause":         errOf(api.Pause(t.Context(), "any", true)),
		"Pay":           func() error { _, err := api.Pay(t.Context(), Payment{ID: "any", Due: day(3, 18)}); return err }(),
		"Skip":          errOf(api.Skip(t.Context(), "any", day(3, 18))),
		"Move":          errOf(api.Move(t.Context(), "any", day(3, 18), day(3, 20))),
		"AcceptPrice":   errOf(api.AcceptPrice(t.Context(), PriceChange{ID: "any", Price: usd(100)})),
		"QuestionPrice": errOf(api.QuestionPrice(t.Context(), PriceQuestion{TaskID: "t1", ID: "any", OldPrice: usd(100)})),
	} {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s on empty household: %v, want ErrNotFound", name, err)
		}
	}
	_, err = api.Unmatch(t.Context(), Match{TransactionID: "any"})
	refused(t, err, ProblemMatched)

	// No-op commands on an empty household do nothing without error.
	if posted, err := api.PostDue(t.Context()); err != nil || posted.Count != 0 || posted.Changed() {
		t.Errorf("PostDue: %+v, %v", posted, err)
	}
	for name, r := range map[string]func() (kernel.Receipt, error){
		"Match":    func() (kernel.Receipt, error) { return api.Match(t.Context()) },
		"Uncancel": func() (kernel.Receipt, error) { return api.Uncancel(t.Context(), "Radio") },
		"Unignore": func() (kernel.Receipt, error) { return api.Unignore(t.Context(), "Bakery") },
	} {
		if got, err := r(); err != nil || got.Changed() {
			t.Errorf("%s on empty household: %+v, %v", name, got, err)
		}
	}

	// Commands that write without needing an existing item succeed and undo cleanly.
	before := f.Store.Dump()
	writers := map[string]func() (kernel.Receipt, error){
		"Add": func() (kernel.Receipt, error) {
			return api.Add(t.Context(), Draft{ID: "gym", Name: "Gym", Amount: usd(-3000), Cadence: domain.CadenceMonthly})
		},
		"MarkPaid": func() (kernel.Receipt, error) {
			return api.MarkPaid(t.Context(), bills.RecurringBill("any"), day(3, 18))
		},
		"MarkAllPaid": func() (kernel.Receipt, error) {
			return api.MarkAllPaid(t.Context(), Bill{ID: bills.RecurringBill("any"), Due: day(3, 18)})
		},
		"SetKeep": func() (kernel.Receipt, error) { return api.SetKeep(t.Context(), usd(10000)) },
		"Track": func() (kernel.Receipt, error) {
			return api.Track(t.Context(), Charge{ID: "radio", Name: "Radio", Amount: usd(-1000), Cadence: domain.CadenceMonthly, LastSeen: day(3, 10)})
		},
		"Dismiss": func() (kernel.Receipt, error) { return api.Dismiss(t.Context(), "sig", "Radio") },
		"Restore": func() (kernel.Receipt, error) { return api.Restore(t.Context(), "sig") },
		"Confirm": func() (kernel.Receipt, error) { return api.Confirm(t.Context(), "Radio") },
		"Cancel":  func() (kernel.Receipt, error) { return api.Cancel(t.Context(), "Radio") },
		"Ignore":  func() (kernel.Receipt, error) { return api.Ignore(t.Context(), "Bakery") },
	}
	for _, name := range slices.Sorted(maps.Keys(writers)) {
		receipt, err := writers[name]()
		if err != nil {
			t.Errorf("%s on empty household: %v", name, err)
			continue
		}
		if receipt.Changed() {
			if _, err := f.Undo(t.Context(), receipt); err != nil {
				t.Errorf("undo %s: %v", name, err)
			}
		}
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Errorf("%s undo left something behind", name)
		}
	}
}

func errOf(_ kernel.Receipt, err error) error { return err }
