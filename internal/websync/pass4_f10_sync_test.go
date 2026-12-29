// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

func f10USD(m int64) money.Money { return money.New(m, "USD") }
func f10Day(m time.Month, d int) time.Time {
	return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC)
}

func f10SetupTwoDevices(t *testing.T, ctx context.Context, user string, now time.Time) (*r2Device, *r2Device, *apphost.Host, *apphost.Host, *time.Time) {
	t.Helper()
	clock := now
	srv := newR2ServerWay(t, false)
	a := bootR2Device(t, ctx, srv, user+"-a", r2BootOpts{setPasscode: true})
	a.app.SetClock(func() time.Time { return clock })
	a.signInAndStart(ctx, srv, user, true, "")
	b := bootR2Device(t, ctx, srv, user+"-b", r2BootOpts{setPasscode: true})
	b.app.SetClock(func() time.Time { return clock })
	b.signInAndStart(ctx, srv, user, false, r2ServerWorkspaceID(t, ctx, a))

	devA, devB := new(household.Memory), new(household.Memory)
	ha, err := apphost.New(a.app, apphost.Options{Device: devA, Observers: []kernel.Observer{a.keeper, a.syncer}})
	if err != nil {
		t.Fatal(err)
	}
	hb, err := apphost.New(b.app, apphost.Options{Device: devB, Observers: []kernel.Observer{b.keeper, b.syncer}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ha.Household.AddPerson(ctx, household.PersonDraft{ID: "ann", Name: "Ann", Role: domain.RoleOwner}); err != nil {
		t.Fatal(err)
	}
	_ = devA.Choose("ann")
	_ = devB.Choose("ann")
	if _, err := ha.Kernel.Do(ctx, kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, c := range []domain.Category{
			{ID: "food", Name: "Food", Kind: domain.KindExpense},
			{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		} {
			if err := kernel.Create(tx, kernel.Categories, c); err != nil {
				return err
			}
		}
		if err := kernel.Create(tx, kernel.Accounts, domain.Account{
			ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
			Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: f10USD(50000_00),
		}); err != nil {
			return err
		}
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "sep", AccountID: "chk", CategoryID: "food", Date: f10Day(9, 5), Amount: f10USD(-1_00),
		})
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ha.Budgets.SetMethod(ctx, budgets.ZeroBased); err != nil {
		t.Fatal(err)
	}
	if _, err := ha.Budgets.SetIncome(ctx, budgets.Income{Kind: budgets.FixedIncome, Fixed: f10USD(2000_00)}); err != nil {
		t.Fatal(err)
	}
	if _, err := ha.Budgets.SetPoolLeftover(ctx, true); err != nil {
		t.Fatal(err)
	}
	f10SyncBoth(t, ctx, a, b)
	return a, b, ha, hb, &clock
}

func f10SyncBoth(t *testing.T, ctx context.Context, a, b *r2Device) {
	t.Helper()
	for i, d := range []*r2Device{a, b, a, b} {
		if err := d.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		if err := d.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("sync step %d: %v", i, err)
		}
	}
}

func TestPass4Sync_F3_DeleteBookedPaymentVsConcurrentCancel(t *testing.T) {
	for _, tc := range []struct {
		name      string
		pushFirst string
		how       settings.Resolution
	}{
		{"A-first/combine", "A", settings.ResolveCombine},
		{"A-first/here", "A", settings.ResolveHere},
		{"A-first/server", "A", settings.ResolveServer},
		{"B-first/combine", "B", settings.ResolveCombine},
		{"B-first/here", "B", settings.ResolveHere},
		{"B-first/server", "B", settings.ResolveServer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			a, b, ha, hb, clock := f10SetupTwoDevices(t, ctx, "pass4-f3-"+tc.pushFirst+"-"+string(tc.how), f10Day(1, 2).Add(12*time.Hour))
			if _, err := ha.Budgets.Add(ctx, budgets.Draft{
				ID: "food", Name: "Food", CategoryIDs: []string{"food"}, OwnerID: budgets.Shared,
				Period: budgets.Monthly, Amount: f10USD(5000_00), Day: f10Day(1, 1),
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := ha.Recurring.Add(ctx, recurring.Draft{
				ID: "ins", Name: "Insurance", Amount: f10USD(-600_00), Cadence: domain.CadenceYearly,
				NextDue: f10Day(2, 28), AccountID: "chk", CategoryID: "food", SetAside: true,
			}); err != nil {
				t.Fatal(err)
			}
			*clock = f10Day(2, 28).Add(12 * time.Hour)
			if _, err := ha.Recurring.Pay(ctx, recurring.Payment{ID: "ins", Due: f10Day(2, 28), Amount: f10USD(600_00)}); err != nil {
				t.Fatal(err)
			}
			f10SyncBoth(t, ctx, a, b)

			*clock = f10Day(3, 5).Add(12 * time.Hour)
			all, err := kernel.Query(ctx, ha.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) {
				return kernel.List(r, kernel.Transactions)
			})
			if err != nil {
				t.Fatal(err)
			}
			var payID string
			for _, x := range all {
				if x.Amount.Amount == -600_00 {
					payID = x.ID
				}
			}
			if payID == "" {
				t.Fatal("booked payment not found")
			}
			refs, err := ha.Transactions.Refs(ctx, []string{payID})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ha.Transactions.Remove(ctx, refs); err != nil {
				t.Fatal(err)
			}
			if _, err := hb.Recurring.Cancel(ctx, "Insurance"); err != nil {
				t.Fatal(err)
			}
			order := []*r2Device{a, b, a, b}
			if tc.pushFirst == "B" {
				order = []*r2Device{b, a, b, a}
			}
			for i, d := range order {
				if err := d.keeper.Save(ctx); err != nil {
					t.Fatal(err)
				}
				if err := d.syncer.SyncNow(ctx); err != nil {
					t.Fatalf("sync step %d: %v", i, err)
				}
			}
			for _, d := range []*r2Device{b, a} {
				if c, err := d.syncer.Conflict(ctx); err == nil && c.ID != "" {
					if err := d.syncer.Resolve(ctx, c.ID, tc.how); err != nil {
						t.Fatal(err)
					}
				}
			}
			f10SyncBoth(t, ctx, a, b)

			*clock = f10Day(5, 3).Add(12 * time.Hour)
			for label, h := range map[string]*apphost.Host{"A": ha, "B": hb} {
				txns, err := kernel.Query(ctx, h.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) {
					return kernel.List(r, kernel.Transactions)
				})
				if err != nil {
					t.Fatal(err)
				}
				cancels, err := kernel.Query(ctx, h.Kernel, func(r kernel.Reader) ([]domain.SubscriptionCancellation, error) {
					return kernel.List(r, kernel.Cancellations)
				})
				if err != nil {
					t.Fatal(err)
				}
				var total int64
				for _, m := range []time.Month{1, 2, 3, 4} {
					first := f10Day(m, 1)
					last := first.AddDate(0, 1, -1)
					pg, err := h.Budgets.Page(ctx, budgets.View{From: first, To: last})
					if err != nil {
						t.Fatal(err)
					}
					for _, l := range pg.Budgets {
						if l.ID == "food" {
							total += l.Spent.Amount + l.SetAside.Amount + l.PaidByTransfer.Amount
						}
					}
				}
				hasPayment := len(txns) == 2
				isCancelled := len(cancels) == 1
				t.Logf("Device %s: hasPayment=%v isCancelled=%v total=%d", label, hasPayment, isCancelled, total)
				if !hasPayment && isCancelled && total != 0 {
					t.Errorf("Device %s: ORPHANED FUND! payment deleted + bill cancelled left %d cents stuck", label, total)
				}
				if hasPayment && isCancelled && total != 600_00 {
					t.Errorf("Device %s: payment exists + cancelled counted %d, want 60000", label, total)
				}
			}
		})
	}
}
