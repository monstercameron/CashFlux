// SPDX-License-Identifier: MIT

package recurring

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestReviewCacheDeps(t *testing.T) {
	ctx := t.Context()
	base := time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC)
	f := kerneltest.New(t)
	f.Clock.Set(base)
	svc := New(f.Kernel).(service)

	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(100_000, "USD")},
		domain.Account{ID: "eur", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR", OpeningBalance: money.New(20_000, "EUR")},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "subs", Name: "Subscriptions", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b1", CategoryID: "subs", Limit: money.New(5_000, "USD"), Period: domain.PeriodMonthly},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rec1", Label: "Streambox", Amount: money.New(-1500, "USD"), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.April, 10, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "subs", Autopost: true},
	)
	kerneltest.Seed(t, f, kernel.Cancellations,
		domain.SubscriptionCancellation{ID: "c1", SubName: "OldMag", CancelledOn: time.Date(2026, time.February, 1, 0, 0, 0, 0, time.UTC)},
	)
	kerneltest.Seed(t, f, kernel.PayeeAliases,
		domain.PayeeAlias{ID: "pa1", RawPayee: "STRMBX", Display: "Streambox"},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "chk", CategoryID: "subs", Payee: "Streambox", Date: time.Date(2026, time.January, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-1500, "USD")},
		domain.Transaction{ID: "t2", AccountID: "chk", CategoryID: "subs", Payee: "Streambox", Date: time.Date(2026, time.February, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-1500, "USD")},
		domain.Transaction{ID: "t3", AccountID: "chk", CategoryID: "subs", Payee: "STRMBX", Date: time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-1500, "USD")},
		domain.Transaction{ID: "t4", AccountID: "chk", CategoryID: "subs", Payee: "OldMag", Date: time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC), Amount: money.New(-900, "USD")},
	)

	_, calls, err := kernel.CheckCachedDeps(ctx, f.Kernel, func(r kernel.Reader) (Review, error) {
		return svc.review(r)
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps failed: %v (calls=%+v)", err, calls)
	}
	var reviewCall *kernel.CheckedCall
	for i := range calls {
		if calls[i].Name == "recurring.review" {
			reviewCall = &calls[i]
		}
	}
	if reviewCall == nil || reviewCall.Hit {
		t.Fatalf("expected 1 cold recurring.review call, got %+v", calls)
	}
	t.Logf("recurring.review read tables: %v", reviewCall.Read)
}
