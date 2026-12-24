// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"testing"

	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestSweepBC5B1IneligibleRowIsDisabled(t *testing.T) {
	f := render.New(t)
	defer f.Cleanup()
	f.Render(ui.CreateElement(sweepBudgetCheckRow, sweepBudgetRowProps{ID: "weekly-b1", Name: "Weekly", Disabled: true, Reason: "not available"}))
	row := byTestID(f, "label", "sweep-config-budget-weekly-b1")
	if row == nil || len(row.Children()) == 0 || row.Children()[0].Attr("disabled") == "" {
		if row != nil && len(row.Children()) > 0 {
			t.Fatalf("ineligible sweep row must render a disabled checkbox: child tag=%s disabled=%q testid=%q", row.Children()[0].Tag(), row.Children()[0].Attr("disabled"), row.Children()[0].Attr("data-testid"))
		}
		t.Fatal("ineligible sweep row must render a disabled checkbox")
	}
}
