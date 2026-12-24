// SPDX-License-Identifier: MIT

package recurring_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
)

func seedMonthlyCharge(t *testing.T, f *kerneltest.Fixture, prefix, acct, payee string, amount money.Money, months ...time.Time) {
	t.Helper()
	var txns []domain.Transaction
	for i, d := range months {
		txns = append(txns, domain.Transaction{
			ID:        prefix + string(rune('a'+i)),
			AccountID: acct,
			Date:      d,
			Amount:    amount,
			Payee:     payee,
		})
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)
}

func TestReviewCacheInvalidation(t *testing.T) {
	ctx := t.Context()
	base := time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC)
	f := kerneltest.New(t)
	f.Clock.Set(base)
	api := recurring.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Currency: "USD"})

	// Warm initial cache with empty ledger.
	r0, err := api.Review(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(r0.Found) != 0 {
		t.Fatalf("expected 0 found initially, got %d", len(r0.Found))
	}

	// Unrelated write (Tasks) does not break cache.
	kerneltest.Seed(t, f, kernel.Tasks, domain.Task{ID: "t1", Title: "unrelated"})
	rUnrel, err := api.Review(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rUnrel.Found) != 0 {
		t.Fatalf("expected 0 found after unrelated write, got %d", len(rUnrel.Found))
	}

	// 1. Transactions change invalidates cache.
	seedMonthlyCharge(t, f, "s", "chk", "StreamBox", money.New(-1500, "USD"),
		time.Date(2026, time.January, 10, 0, 0, 0, 0, time.UTC),
		time.Date(2026, time.February, 10, 0, 0, 0, 0, time.UTC),
		time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC),
	)
	r1, err := api.Review(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(r1.Found) != 1 || r1.Found[0].Name != "Streambox" {
		t.Fatalf("after transactions change: got found=%+v", r1.Found)
	}
	sig := r1.Found[0].Signature

	// Caller mutating returned slice must not corrupt cached Review.
	r1.Found[0].Name = "CORRUPTED"
	r1Check, err := api.Review(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r1Check.Found[0].Name != "Streambox" {
		t.Fatalf("caller mutation leaked into cache: got %q", r1Check.Found[0].Name)
	}

	// 2. Bills (Recurring) change invalidates cache.
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
		ID:        "rec-stream",
		Label:     "StreamBox",
		Amount:    money.New(-1500, "USD"),
		Cadence:   domain.CadenceMonthly,
		NextDue:   time.Date(2026, time.April, 10, 0, 0, 0, 0, time.UTC),
		AccountID: "chk",
	})
	r2, err := api.Review(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(r2.Found) != 0 {
		t.Fatalf("after bill added: expected StreamBox tracked (0 found), got %+v", r2.Found)
	}

	// 3. Settings it reads change invalidates cache (both SettingValues via Dismiss/Restore and Settings).
	if _, err := api.Dismiss(ctx, sig, "StreamBox"); err != nil {
		t.Fatal(err)
	}
	r3a, err := api.Review(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(r3a.Dismissed) != 1 || r3a.Dismissed[0].Signature != sig {
		t.Fatalf("after dismiss (SettingValues): got dismissed=%+v", r3a.Dismissed)
	}
	// Seed a EUR repeating charge and change Settings currency/rates.
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "eur", Name: "Euro", Type: domain.TypeChecking, Currency: "EUR"})
	seedMonthlyCharge(t, f, "e", "eur", "EuroNews", money.New(-1000, "EUR"),
		time.Date(2026, time.January, 10, 0, 0, 0, 0, time.UTC),
		time.Date(2026, time.February, 10, 0, 0, 0, 0, time.UTC),
		time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC),
	)
	rBeforeRate, err := api.Review(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.rate", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		s, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		rate, err := money.NewRate(125, 100)
		if err != nil {
			return err
		}
		if s.FXRates == nil {
			s.FXRates = map[string]money.Rate{}
		}
		s.FXRates["EUR"] = rate
		return kernel.PutSettings(tx, s)
	}}); err != nil {
		t.Fatal(err)
	}
	r3b, err := api.Review(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rBeforeRate.Found) != 0 || len(r3b.Found) != 1 || r3b.Found[0].Name != "Euronews" {
		t.Fatalf("after Settings FXRates change: before found=%+v, after found=%+v", rBeforeRate.Found, r3b.Found)
	}

	// 4. Day change invalidates cache: advance well past StreamBox's last charge so it becomes Stopped.
	f.Clock.Set(base.AddDate(0, 3, 0))
	r4, err := api.Review(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(r4.Stopped) == 0 {
		t.Fatalf("after advancing day by 3 months: expected StreamBox in Stopped, got %+v", r4.Stopped)
	}
}
