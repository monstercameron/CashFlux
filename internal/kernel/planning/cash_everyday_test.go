// SPDX-License-Identifier: MIT

package planning

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCashEverydayShortfall(t *testing.T) {
	t.Run("temporary dip before payday", func(t *testing.T) {
		f, api := months(t, 100000, 300000, 300000)
		kerneltest.Seed(t, f, kernel.Recurring,
			item("bill", -60000, day(3, 20)),
			item("pay", 500000, day(3, 28)),
		)
		got := must(api.Cash(t.Context(), 30))(t)
		if got.State != CashLasts {
			t.Fatalf("state = %s, want %s", got.State, CashLasts)
		}
		if got.WithEveryday == nil || *got.WithEveryday != usd(244110) {
			t.Fatalf("WithEveryday = %v, want %v", got.WithEveryday, usd(244110))
		}
		wantOut := DayAmount{Day: day(3, 23), Amount: usd(9315)}
		if got.EverydayRunsOut == nil || *got.EverydayRunsOut != wantOut {
			t.Fatalf("EverydayRunsOut = %v, want %v", got.EverydayRunsOut, wantOut)
		}
		wantLow := DayAmount{Day: day(3, 27), Amount: usd(-48767)}
		if got.LowWithEveryday == nil || *got.LowWithEveryday != wantLow {
			t.Fatalf("LowWithEveryday = %v, want %v", got.LowWithEveryday, wantLow)
		}
	})

	t.Run("negative end balance", func(t *testing.T) {
		f, api := months(t, 100000, 300000, 300000)
		kerneltest.Seed(t, f, kernel.Recurring, item("bill", -60000, day(3, 20)))
		got := must(api.Cash(t.Context(), 30))(t)
		if got.State != CashLasts {
			t.Fatalf("state = %s, want %s", got.State, CashLasts)
		}
		if got.WithEveryday == nil || *got.WithEveryday != usd(-255890) {
			t.Fatalf("WithEveryday = %v, want %v", got.WithEveryday, usd(-255890))
		}
		wantOut := DayAmount{Day: day(3, 23), Amount: usd(9315)}
		if got.EverydayRunsOut == nil || *got.EverydayRunsOut != wantOut {
			t.Fatalf("EverydayRunsOut = %v, want %v", got.EverydayRunsOut, wantOut)
		}
		wantLow := DayAmount{Day: day(4, 17), Amount: usd(-255890)}
		if got.LowWithEveryday == nil || *got.LowWithEveryday != wantLow {
			t.Fatalf("LowWithEveryday = %v, want %v", got.LowWithEveryday, wantLow)
		}
	})

	t.Run("scheduled already runs out", func(t *testing.T) {
		f, api := months(t, 100000, 300000, 300000)
		kerneltest.Seed(t, f, kernel.Recurring, item("bill", -120000, day(3, 20)))
		got := must(api.Cash(t.Context(), 30))(t)
		if got.State != CashRunsOut {
			t.Fatalf("state = %s, want %s", got.State, CashRunsOut)
		}
		if got.EverydayRunsOut != nil {
			t.Fatalf("EverydayRunsOut = %v, want nil when scheduled runs out", got.EverydayRunsOut)
		}
		wantLow := DayAmount{Day: day(4, 17), Amount: usd(-315890)}
		if got.LowWithEveryday == nil || *got.LowWithEveryday != wantLow {
			t.Fatalf("LowWithEveryday = %v, want %v", got.LowWithEveryday, wantLow)
		}
	})

	t.Run("no spending history", func(t *testing.T) {
		f, api := setup(t, account("chk", domain.TypeChecking, usd(100000)))
		kerneltest.Seed(t, f, kernel.Recurring, item("bill", -60000, day(3, 25)))
		got := must(api.Cash(t.Context(), 30))(t)
		if got.Everyday != nil || got.WithEveryday != nil || got.DaysWithEveryday != nil || got.LowWithEveryday != nil || got.EverydayRunsOut != nil {
			t.Fatalf("expected no everyday fields without history, got Everyday=%v With=%v Low=%v Out=%v",
				got.Everyday, got.WithEveryday, got.LowWithEveryday, got.EverydayRunsOut)
		}
	})

	t.Run("missing currency rate for all cash accounts", func(t *testing.T) {
		_, api := setup(t, account("gbp", domain.TypeChecking, money.New(100000, "GBP")))
		got := must(api.Cash(t.Context(), 30))(t)
		if got.State != CashNoAccount || !slices.Equal(got.Missing, []string{"GBP"}) {
			t.Fatalf("got state=%s missing=%v", got.State, got.Missing)
		}
		if got.LowWithEveryday != nil || got.EverydayRunsOut != nil {
			t.Fatalf("expected nil everyday fields, got Low=%v Out=%v", got.LowWithEveryday, got.EverydayRunsOut)
		}
	})

	t.Run("missing currency rate leaves out foreign account", func(t *testing.T) {
		f, api := months(t, 100000, 300000, 300000, account("gbp", domain.TypeSavings, money.New(50000, "GBP")))
		kerneltest.Seed(t, f, kernel.Recurring,
			item("bill", -60000, day(3, 20)),
			item("pay", 500000, day(3, 28)),
		)
		got := must(api.Cash(t.Context(), 30))(t)
		if got.State != CashLasts || !slices.Equal(got.Missing, []string{"GBP"}) {
			t.Fatalf("got state=%s missing=%v", got.State, got.Missing)
		}
		wantOut := DayAmount{Day: day(3, 23), Amount: usd(9315)}
		if got.EverydayRunsOut == nil || *got.EverydayRunsOut != wantOut {
			t.Fatalf("EverydayRunsOut = %v, want %v", got.EverydayRunsOut, wantOut)
		}
		wantLow := DayAmount{Day: day(3, 27), Amount: usd(-48767)}
		if got.LowWithEveryday == nil || *got.LowWithEveryday != wantLow {
			t.Fatalf("LowWithEveryday = %v, want %v", got.LowWithEveryday, wantLow)
		}
	})
}
