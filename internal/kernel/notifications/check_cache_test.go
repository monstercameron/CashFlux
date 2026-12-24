// SPDX-License-Identifier: MIT

package notifications

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
)

func TestCheckSkipsUnchangedAndRerunsOnDaySettingOrDataChange(t *testing.T) {
	f := kerneltest.New(t)
	start := time.Date(2026, 3, 18, 9, 0, 0, 0, time.UTC)
	f.Clock.Set(start)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(1000_00, "USD"), BalanceAsOf: start,
	})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "big", AccountID: "chk", Date: start, Payee: "Store", Desc: "TV",
		Amount: money.New(-600_00, "USD"), Source: domain.TxnSourceManual,
	})

	svc := New(f.Kernel).(service)
	runs := func() int64 {
		svc.cache.mu.Lock()
		defer svc.cache.mu.Unlock()
		return svc.cache.findRuns
	}

	// First check writes the alert; second check confirms clean state and caches it.
	if _, err := svc.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	afterWarm := runs()

	// Repeated checks on the same version and day MUST skip Find.
	if _, err := svc.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := runs(); got != afterWarm {
		t.Fatalf("unchanged Check ran Find %d times after warm, want 0", got-afterWarm)
	}

	// A new day (same data version) MUST re-run Find.
	f.Clock.Set(start.AddDate(0, 0, 1))
	if _, err := svc.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	afterNewDay := runs()
	if afterNewDay != afterWarm+1 {
		t.Fatalf("new-day Check ran Find %d times, want 1", afterNewDay-afterWarm)
	}

	// Same new day again skips Find.
	if _, err := svc.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := runs(); got != afterNewDay {
		t.Fatalf("repeat Check on new day ran Find %d times, want 0", got-afterNewDay)
	}

	// A changed notification setting MUST re-run Find.
	cfg := notify.DefaultRuleConfig()
	cfg.Thresholds[notify.RuleLarge] = 100 // lower threshold so setting visibly changes
	rawCfg := notify.MarshalRuleConfig(cfg)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.setting", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.SettingValues, notify.RuleConfigKey(), rawCfg)
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	afterSetting := runs()
	if afterSetting <= afterNewDay {
		t.Fatalf("setting-change Check did not re-run Find: before=%d after=%d", afterNewDay, afterSetting)
	}

	// A changed data record MUST re-run Find.
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "big2", AccountID: "chk", Date: start.AddDate(0, 0, 1), Payee: "Travel", Desc: "Flight",
		Amount: money.New(-700_00, "USD"), Source: domain.TxnSourceManual,
	})
	if _, err := svc.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := runs(); got <= afterSetting {
		t.Fatalf("data-change Check did not re-run Find: before=%d after=%d", afterSetting, got)
	}
}
