// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"strings"
	"testing"

	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
)

func TestSettingListAndRowRenderContentAndAction(t *testing.T) {
	f := render.New(t)
	defer f.Cleanup()
	f.Render(SettingList(
		SettingRow(SettingRowProps{
			Title:       "Passkeys",
			Description: "Unlock faster with biometrics.",
			Action:      Button(Attr("data-testid", "row-btn"), "Manage"),
			TestID:      "row-1",
		}),
		SettingRow(SettingRowProps{
			Title:  "Delete copy",
			Danger: true,
			TestID: "row-2",
		}),
	))
	r1 := uiNodeByTestID(f, "row-1")
	if r1 == nil || !strings.Contains(r1.Text(), "Passkeys") || !strings.Contains(r1.Text(), "Unlock faster") {
		t.Fatal("SettingRow 1 missing title or description")
	}
	if buttonByTestID(f, "row-btn") == nil {
		t.Fatal("SettingRow 1 action missing")
	}
	r2 := uiNodeByTestID(f, "row-2")
	if r2 == nil || !strings.Contains(r2.Text(), "Delete copy") {
		t.Fatal("SettingRow 2 missing title")
	}
	dangerFound := false
	for _, d := range f.AllByTag("div") {
		if containsClass(d.Attr("class"), "setting-row-title") && containsClass(d.Attr("class"), "is-danger") {
			dangerFound = true
		}
	}
	if !dangerFound {
		t.Fatal("Danger SettingRow missing is-danger title class")
	}
}
