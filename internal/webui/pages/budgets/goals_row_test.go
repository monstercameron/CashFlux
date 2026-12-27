// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

// The row of the goals says what they ask for, and when saving has arrived that no goal has yet.
func TestGoalsRowNamesSavingThatWaits(t *testing.T) {
	spanish, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	before := design.Language()
	defer design.SetLanguage(before)
	total := func(minor int64) kernel.Total { return kernel.Total{Amount: money.New(minor, "USD")} }
	for code, tt := range map[string]struct {
		copy           i18n.Catalog
		plain, waiting string
	}{
		"en": {Copy, "Your goals ask for $200 more", "Your goals ask for $200 more. $100 of this month’s saving has arrived and is not set aside for a goal yet."},
		"es": {i18n.Catalog{Messages: spanish.Messages}, "Tus metas piden $200 más", "Tus metas piden $200 más. Del ahorro de este mes han llegado $100 que aún no están reservados para una meta."},
	} {
		bundle := i18n.NewBundle(code)
		bundle.AddCatalog(code, tt.copy)
		ctx := i18n.WithLocale(i18n.WithBundle(context.Background(), bundle), code)
		design.SetLanguage(code)
		p := &plan{kernel: kerneltest.New(t).Kernel}
		for waiting, want := range map[int64]string{0: tt.plain, 10000: tt.waiting} {
			page := budgets.Page{Phase: budgets.Current, Goals: total(20000), Waiting: total(waiting), Income: total(0), CarriedIn: total(0), Planned: total(0), Saved: total(0)}
			got := ""
			for _, row := range p.planRows(ctx, page) {
				if row.ID == "plan-goals" {
					got = row.Detail
				}
			}
			if got != want {
				t.Errorf("%s: %q, want %q", code, got, want)
			}
		}
	}
}
