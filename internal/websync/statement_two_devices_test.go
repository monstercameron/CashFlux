// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// Two devices that both finish the same statement (including on a Start.Now account with a kept
// correction), or different statements for different days, converge cleanly with identical balances
// and holding reconciliations on both devices.
func TestTwoDevicesFinishSameOrDifferentStatements(t *testing.T) {
	t.Run("same statement on both devices", func(t *testing.T) {
		homeStory(t, "same", 2, func(r *homeRun) {
			r.must(0, "ticks all", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
				return h.Accounts.SetCleared(ctx, "chk", true, "x00000", "x00001", "x00002", "x00003", "x00004", "x00005")
			})
			r.meet()
			bal0, err := r.devs[0].host.Accounts.Balance(r.ctx, "chk")
			r.devs[0].must("balance before", err)

			// Both devices independently finish the exact same statement offline!
			r.must(0, "device A finishes", homeFinish)
			r.must(1, "device B finishes", homeFinish)
			r.meet()

			for i, d := range r.devs {
				gotBal, err := d.host.Accounts.Balance(r.ctx, "chk")
				d.must("balance after", err)
				if gotBal.Now != bal0.Now {
					r.t.Errorf("device %d balance = %v, want %v", i, gotBal.Now, bal0.Now)
				}
				ds := d.data()
				acc, _ := domain.AccountByID(ds.Accounts, "chk")
				if len(acc.Reconciliations) == 0 {
					r.t.Errorf("device %d lost finished reconciliation", i)
				}
				for _, rec := range acc.Reconciliations {
					if !reconcile.Holds(acc, ds.Transactions, rec) {
						r.t.Errorf("device %d reconciliation does not hold: %+v", i, rec)
					}
				}
			}
			// Both devices must agree on the final balance and reconciliation history!
			bA, _ := r.devs[0].host.Accounts.Balance(r.ctx, "chk")
			bB, _ := r.devs[1].host.Accounts.Balance(r.ctx, "chk")
			if bA.Now != bB.Now {
				r.t.Errorf("devices disagree on balance: A=%v B=%v", bA.Now, bB.Now)
			}
		})
	})

	t.Run("different statements on two devices", func(t *testing.T) {
		homeStory(t, "different", 2, func(r *homeRun) {
			r.must(0, "ticks all", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
				return h.Accounts.SetCleared(ctx, "chk", true, "x00000", "x00001", "x00002", "x00003", "x00004", "x00005")
			})
			r.meet()
			today := r.devs[0].host.Kernel.Today()
			earlier := today.AddDate(0, 0, -2)

			finishOn := func(dayFn func(*apphost.Host) accounts.Statement) func(context.Context, *apphost.Host) (kernel.Receipt, error) {
				return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
					st := dayFn(h)
					rec, err := h.Accounts.Reconciliation(ctx, "chk", &st)
					if err != nil {
						return kernel.Receipt{}, err
					}
					st.Balance = &rec.Cleared
					rec2, err := h.Accounts.Reconciliation(ctx, "chk", &st)
					if err != nil {
						return kernel.Receipt{}, err
					}
					out, err := h.Accounts.FinishReconciliation(ctx, "chk", accounts.Finish{Statement: st, After: &rec2.After})
					return out.Receipt, err
				}
			}
			balBefore, err := r.devs[0].host.Accounts.Balance(r.ctx, "chk")
			r.devs[0].must("balance before", err)

			// Device 0 finishes earlier statement; device 1 finishes today's statement.
			r.must(0, "device A finishes earlier", finishOn(func(*apphost.Host) accounts.Statement { return accounts.Statement{Day: earlier} }))
			r.must(1, "device B finishes today", finishOn(func(*apphost.Host) accounts.Statement { return accounts.Statement{Day: today} }))
			r.meet()

			bA, _ := r.devs[0].host.Accounts.Balance(r.ctx, "chk")
			bB, _ := r.devs[1].host.Accounts.Balance(r.ctx, "chk")
			if bA.Now != balBefore.Now || bB.Now != balBefore.Now {
				r.t.Errorf("balances changed across sync: before=%v A=%v B=%v", balBefore.Now, bA.Now, bB.Now)
			}
			for i, d := range r.devs {
				ds := d.data()
				acc, _ := domain.AccountByID(ds.Accounts, "chk")
				for _, rec := range acc.Reconciliations {
					if !reconcile.Holds(acc, ds.Transactions, rec) {
						r.t.Errorf("device %d reconciliation does not hold: %+v", i, rec)
					}
				}
			}
		})
	})

	t.Run("Start.Now account with kept correction synced to second device", func(t *testing.T) {
		homeStory(t, "start-now-sync", 2, func(r *homeRun) {
			today := r.devs[0].host.Kernel.Today()
			r.must(0, "adds Start.Now account", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
				f, err := h.Accounts.Form(ctx, "")
				if err != nil {
					return kernel.Receipt{}, err
				}
				d := f.Draft
				d.ID, d.Name, d.Type, d.Currency = "sn", "StartNow", domain.TypeChecking, "USD"
				d.Start = &accounts.Start{Amount: money.New(500_00, "USD"), Now: true}
				return h.Accounts.Add(ctx, d)
			})
			r.must(0, "imports older payments", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
				return h.Kernel.Do(ctx, kernel.Command{Name: "test.import", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{
						ID: "sn-p1", AccountID: "sn", Date: today.AddDate(0, 0, -5), Payee: "Pay", Amount: money.New(1_000_00, "USD"), Source: domain.TxnSourceImported,
					}); err != nil {
						return err
					}
					return kernel.Create(tx, kernel.Transactions, domain.Transaction{
						ID: "sn-p2", AccountID: "sn", Date: today.AddDate(0, 0, -3), Payee: "Rent", Amount: money.New(-700_00, "USD"), Source: domain.TxnSourceImported,
					})
				}})
			})
			r.meet()

			// Device 0 matches statement of $500 (KeepStatement offers ticks, Finish keeps -$300 correction).
			bal500 := money.New(500_00, "USD")
			stmt := accounts.Statement{Day: today, Balance: &bal500}
			r.must(0, "keep statement", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
				return h.Accounts.KeepStatement(ctx, "sn", stmt)
			})
			r.must(0, "finish statement", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
				rec, err := h.Accounts.Reconciliation(ctx, "sn", nil)
				if err != nil {
					return kernel.Receipt{}, err
				}
				out, err := h.Accounts.FinishReconciliation(ctx, "sn", accounts.Finish{Statement: stmt, After: &rec.After})
				return out.Receipt, err
			})
			r.meet()

			for i, d := range r.devs {
				got, err := d.host.Accounts.Balance(r.ctx, "sn")
				d.must("balance", err)
				if got.Now != bal500 {
					r.t.Errorf("device %d balance = %v, want $500", i, got.Now)
				}
				ds := d.data()
				acc, _ := domain.AccountByID(ds.Accounts, "sn")
				if len(acc.Reconciliations) != 1 || !reconcile.Holds(acc, ds.Transactions, acc.Reconciliations[0]) {
					r.t.Errorf("device %d reconciliation does not hold: %+v", i, acc.Reconciliations)
				}
			}
		})
	})
}
