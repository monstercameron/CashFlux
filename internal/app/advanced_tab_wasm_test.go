// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestAdvancedTabUsesSharedComponentsAndEmitsLanguageActions(t *testing.T) {
	exportCalls, importCalls := 0, 0
	props := settingsRightProps{
		LangCount:     1,
		OnExportLangs: func() { exportCalls++ },
		OnImportLangs: func() { importCalls++ },
	}
	host := func(p settingsRightProps) uic.Node {
		return settingsAdvancedPane(p, Div(Attr("data-testid", "stub-debug")), Div(Attr("data-testid", "stub-about")))
	}
	f := cloudTestFixture(t, uic.CreateElement(host, props))

	if cloudTestID(f, "section", "advanced-security-card") == nil {
		t.Fatal("Advanced tab missing StatusHero root (advanced-security-card)")
	}
	if cloudTestID(f, "div", "advanced-summary-pipeline") == nil {
		t.Fatal("Advanced tab missing summary Pipeline (advanced-summary-pipeline)")
	}
	if cloudTestID(f, "section", "advanced-languages-card") == nil {
		t.Fatal("Advanced tab missing languages Card")
	}
	if cloudTestID(f, "div", "stub-debug") == nil || cloudTestID(f, "div", "stub-about") == nil {
		t.Fatal("Advanced tab dropped diagnostics or about slot")
	}

	clickByLabel := func(label string) {
		t.Helper()
		for _, btn := range f.AllByTag("button") {
			if btn.Text() == label {
				btn.Click()
				f.Stabilize()
				return
			}
		}
		t.Fatalf("button %q not found in redesigned Advanced tab", label)
	}
	clickByLabel(uistate.T("settings.exportLangs"))
	clickByLabel(uistate.T("settings.importLangs"))
	if exportCalls != 1 || importCalls != 1 {
		t.Fatalf("language callbacks = (export:%d, import:%d), want (1, 1)", exportCalls, importCalls)
	}
}
