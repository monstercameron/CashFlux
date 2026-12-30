// SPDX-License-Identifier: MIT

package apphost

import (
	"os"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/store"
)

// TestExternalDatasetBenchmark loads any local CashFlux JSON export pointed to by
// CASHFLUX_REAL_BENCH_JSON (skipped when unset) and exercises every transaction-touching
// kernel area so real-world edge cases surface without ever storing personal data in git.
func TestExternalDatasetBenchmark(t *testing.T) {
	path := os.Getenv("CASHFLUX_REAL_BENCH_JSON")
	if path == "" {
		t.Skip("set CASHFLUX_REAL_BENCH_JSON to run against a local dataset")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read dataset: %v", err)
	}
	ds, err := store.Import(raw)
	if err != nil {
		t.Fatalf("store.Import: %v", err)
	}
	now := time.Date(2026, time.November, 30, 12, 0, 0, 0, time.UTC)
	app := loadParityApp(t, ds, now)
	host, err := New(app, Options{})
	if err != nil {
		t.Fatalf("apphost.New: %v", err)
	}
	ctx := t.Context()

	measure := func(name string, fn func() error) {
		t.Helper()
		start := time.Now()
		if err := fn(); err != nil {
			t.Errorf("AREA %s FAILED (%s): %v", name, time.Since(start), err)
			return
		}
		t.Logf("AREA %-28s OK (%s)", name, time.Since(start).Round(time.Microsecond))
	}

	// Run the same startup debt-sign conversion that internal/routines/debts.go runs on browser boot.
	measure("Accounts.DebtRepairs+Repair", func() error {
		rep, err := host.Accounts.DebtRepairs(ctx, accounts.DebtQuery{Scope: accounts.OpenDebts})
		if err != nil {
			return err
		}
		for _, row := range rep.Rows {
			t.Logf("  debt-repair[%s] state=%v before=%v after=%v", row.Account, row.State, row.Before, row.After)
			if row.State == accounts.DebtReady {
				exp := row.Full.After
				if _, err := host.Accounts.RepairDebt(ctx, row.AccountID, accounts.DebtRepair{Copy: "bench-copy", Expected: &exp}); err != nil {
					return err
				}
			}
		}
		return nil
	})

	measure("Accounts.Page", func() error {
		p, err := host.Accounts.Page(ctx, accounts.View{})
		if err == nil {
			t.Logf("  accounts active=%d putAway=%d owned=%v owed=%v", p.Accounts, p.PutAway, p.Opening.Owned.Amount, p.Opening.Owed.Amount)
		}
		return err
	})
	measure("Dashboard.Page", func() error {
		p, err := host.Dashboard.Page(ctx, dashboard.View{})
		if err == nil {
			t.Logf("  home spendable=%+v needs=%d", p.Spendable, len(p.Needs))
		}
		return err
	})
	measure("Transactions.Page(AllDays)", func() error {
		p, err := host.Transactions.Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}})
		if err == nil {
			t.Logf("  txns(All): count=%d case=%v in=%v out=%v spent=%v moved=%v leftOut=%d",
				p.Count, p.Answer.Case, p.Answer.In.Amount, p.Answer.Out.Amount, p.Answer.Spent.Amount, p.Answer.Moved.Amount, p.Answer.LeftOut)
		}
		return err
	})
	for _, m := range []time.Month{time.August, time.September, time.October, time.November} {
		month := m
		measure("Transactions.Page("+month.String()[:3]+")", func() error {
			from := time.Date(2026, month, 1, 0, 0, 0, 0, time.UTC)
			p, err := host.Transactions.Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.Month, From: from}})
			if err == nil {
				t.Logf("  txns(%s): count=%d in=%v out=%v spent=%v moved=%v leftOut=%d",
					month.String()[:3], p.Count, p.Answer.In.Amount, p.Answer.Out.Amount, p.Answer.Spent.Amount, p.Answer.Moved.Amount, p.Answer.LeftOut)
			}
			return err
		})
	}
	measure("Transactions.OneAccount(All)", func() error {
		for _, a := range ds.Accounts {
			p, err := host.Transactions.Page(ctx, transactions.View{
				AccountIDs: []string{a.ID},
				Time:       transactions.Time{Kind: transactions.AllDays},
			})
			if err != nil {
				return err
			}
			var bal any = "<nil>"
			if p.Answer.Balance != nil {
				bal = *p.Answer.Balance
			}
			t.Logf("  acct[%-11s] count=%3d bal=%v in=%v out=%v", a.Type, p.Count, bal, p.Answer.In.Amount, p.Answer.Out.Amount)
		}
		return nil
	})
	measure("Transactions.Review", func() error {
		r, err := host.Transactions.Review(ctx, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}})
		if err == nil {
			t.Logf("  review: count=%d tiers=%d", r.Count, len(r.Tiers))
		}
		return err
	})
	measure("Transactions.Calendar(Oct)", func() error {
		_, err := host.Transactions.Calendar(ctx, transactions.View{Time: transactions.Time{Kind: transactions.Month, From: time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC)}})
		return err
	})
	measure("Transactions.Export(CSV)", func() error {
		f, err := host.Transactions.Export(ctx, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}}, nil)
		if err == nil {
			t.Logf("  export csv bytes=%d name=%s", len(f.Data), f.Name)
		}
		return err
	})
	measure("Budgets.Page(Oct)", func() error {
		p, err := host.Budgets.Page(ctx, budgets.View{
			From: time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC),
			To:   time.Date(2026, time.October, 31, 0, 0, 0, 0, time.UTC),
		})
		if err == nil {
			t.Logf("  budgets(Oct): method=%v phase=%v whole=%+v", p.Method, p.Phase, p.Whole)
		}
		return err
	})
	measure("Categories.Page", func() error {
		_, err := host.Categories.Page(ctx, categories.View{})
		return err
	})
	measure("Recurring.Page", func() error {
		_, err := host.Recurring.Page(ctx, recurring.View{})
		return err
	})
	measure("Debt.Page", func() error {
		p, err := host.Debt.Page(ctx, debt.View{})
		if err == nil {
			t.Logf("  debt: answer=%+v", p.Answer)
		}
		return err
	})
	measure("Loans.Page", func() error {
		p, err := host.Loans.Page(ctx, loans.View{})
		if err == nil {
			t.Logf("  loans: count=%d", len(p.Loans))
		}
		return err
	})
	measure("Credit.Page", func() error {
		p, err := host.Credit.Page(ctx, credit.View{})
		if err == nil {
			t.Logf("  credit: cards=%d answer=%+v", len(p.Cards), p.Answer)
		}
		return err
	})
	measure("Goals.Page", func() error {
		_, err := host.Goals.Page(ctx, goals.View{})
		return err
	})
	measure("Allocation.Sources", func() error {
		sources, err := host.Allocation.Sources(ctx, "")
		if err == nil {
			t.Logf("  allocation sources=%d", len(sources))
		}
		return err
	})
	measure("Planning.All", func() error {
		if _, err := host.Planning.Cash(ctx, 90); err != nil {
			return err
		}
		if _, err := host.Planning.Year(ctx, ""); err != nil {
			return err
		}
		_, err := host.Planning.Retirement(ctx, nil)
		return err
	})
	measure("Reports.Page(AllDays)", func() error {
		p, err := host.Reports.Page(ctx, reports.View{Time: reports.Time{Kind: reports.AllDays}})
		if err == nil {
			t.Logf("  reports(All): in=%v out=%v", p.In.Amount, p.Out.Amount)
		}
		return err
	})
	measure("NetWorth.Page", func() error {
		p, err := host.NetWorth.Page(ctx, networth.View{})
		if err == nil {
			t.Logf("  networth: net=%v missing=%v", p.Net.Amount, p.Missing)
		}
		return err
	})
	measure("Investments.Page", func() error {
		p, err := host.Investments.Page(ctx, investments.View{})
		if err == nil {
			t.Logf("  investments: opening=%+v", p.Opening)
		}
		return err
	})
	measure("Duplicates.Page", func() error {
		p, err := host.Duplicates.Page(ctx, duplicates.View{})
		if err == nil {
			t.Logf("  duplicates: likely=%d unclear=%d kept=%d", len(p.Likely), len(p.Unclear), len(p.Kept))
		}
		return err
	})
	measure("Rules.Page", func() error {
		_, err := host.Rules.Page(ctx, rules.View{})
		return err
	})
	measure("Health.Page", func() error {
		p, err := host.Health.Page(ctx)
		if err == nil {
			t.Logf("  health: score=%+v", p.Score)
		}
		return err
	})
	measure("FixPlan.Page", func() error {
		_, err := host.FixPlan.Page(ctx)
		return err
	})
	measure("Notifications.Page", func() error {
		p, err := host.Notifications.Page(ctx, notifications.Lens{})
		if err == nil {
			t.Logf("  notifications: total=%d needsYou=%d watching=%d", p.Total, p.NeedsYou, p.Watching)
		}
		return err
	})
	measure("Documents.Page", func() error {
		_, err := host.Documents.Page(ctx, documents.View{})
		return err
	})
	measure("Events.Page", func() error {
		_, err := host.Events.Page(ctx)
		return err
	})
	measure("Tasks.Page", func() error {
		_, err := host.Tasks.Page(ctx, tasks.View{})
		return err
	})
	measure("Household.Page", func() error {
		_, err := host.Household.Page(ctx, household.View{})
		return err
	})
	measure("Activity.Page", func() error {
		_, err := host.Activity.Page(ctx, activity.View{Limit: 50})
		return err
	})
	measure("Search.Names", func() error {
		_, err := host.Search.Names(ctx)
		return err
	})
	measure("Studio.Page", func() error {
		_, err := host.Studio.Page(ctx)
		return err
	})
	measure("Workflows.Page", func() error {
		_, err := host.Workflows.Page(ctx)
		return err
	})
	measure("ExportAllCSV(ZIP)", func() error {
		rawJSON, err := app.ExportJSON()
		if err != nil {
			return err
		}
		exported, err := store.Import(rawJSON)
		if err != nil {
			return err
		}
		zipBytes, err := store.ExportAllCSV(exported)
		if err == nil {
			t.Logf("  export all-csv zip bytes=%d, json bytes=%d", len(zipBytes), len(rawJSON))
		}
		return err
	})
}
