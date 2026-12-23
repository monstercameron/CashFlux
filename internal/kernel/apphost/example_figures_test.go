// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/store"
)

// TestFiguresOfTheExampleAgreeWithTheirPages checks the formulas that the example household wrote. People
// learn from them how a formula is written, so they have to say what the pages say about the same thing.
func TestFiguresOfTheExampleAgreeWithTheirPages(t *testing.T) {
	db, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	clock, owner := new(kerneltest.Clock), new(kerneltest.Identity)
	clock.Set(kerneltest.Now)
	owner.Become(domain.RoleOwner)
	k, err := kernel.New(kernel.Config{Storage: storage{db}, Clock: clock, Identity: owner, Reactions: reactions(), Invariants: invariants()})
	if err != nil {
		t.Fatal(err)
	}
	data := store.SampleDatasetAt(k.Today())
	if err := db.Load(data); err != nil {
		t.Fatal(err)
	}
	if len(data.Formulas) > 0 {
		t.Errorf("the example still has %d figures without an explanation and a unit", len(data.Formulas))
	}
	made := studio.New(k, studio.Deeds{})
	figure := func(name string, kind studio.ValueKind) int64 {
		t.Helper()
		got, err := made.Figure(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		if got.Value == nil || got.Value.Kind != kind || len(got.Missing) > 0 {
			t.Fatalf("%s is %+v without %v: %+v", name, got.Value, got.Missing, got.Problem)
		}
		return got.Value.Hundredths
	}
	score, err := health.New(k).Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	worth, err := networth.New(k).Page(t.Context(), networth.View{})
	if err != nil {
		t.Fatal(err)
	}
	if score.Reserve == nil || score.Kept == nil || !worth.Reserve.Known {
		t.Fatalf("a page says nothing: %+v, %+v, %+v", score.Reserve, score.Kept, worth.Reserve)
	}
	// The pages cut the months to tenths.
	months := figure("months_cash_lasts", studio.InMonths)
	if months/10 != score.Reserve.Tenths || months/10 != worth.Reserve.Tenths {
		t.Errorf("the cash lasts %d hundredths of a month, Health says %d tenths and Net worth %d", months, score.Reserve.Tenths, worth.Reserve.Tenths)
	}
	// Health rounds it to a whole percentage.
	if share := figure("savings_share", studio.Percent); share <= 0 || (share+50)/100*100 != int64(score.Kept.Percent) {
		t.Errorf("the savings rate is %d hundredths of a percent, Health says %d", share, score.Kept.Percent)
	}
	if debt := figure("debt_share", studio.Percent); debt <= 0 {
		t.Errorf("the debt is %d", debt)
	}
}
