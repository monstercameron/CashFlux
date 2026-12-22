// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestSettingList(t *testing.T) {
	household, pressed := rx.New(false), 0
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.SettingList(ctx, kit.Lit("Money"),
			design.Setting{ID: "base", Label: kit.Lit("Main currency"), Reading: rx.Const("US dollar"), Action: &widgets.Action{ID: "base", Label: kit.Lit("Change"), OnClick: func() { pressed++ }}},
			design.Setting{ID: "cents", Label: kit.Lit("Show cents"), Help: kit.Lit("On every page."), Control: func(ctx context.Context) h.Node {
				return kit.Switch(ctx, kit.SwitchOpts{Common: kit.Common{AriaLabel: kit.Lit("Show cents")}})
			}},
			design.Setting{ID: "shared", Label: kit.Lit("Shared"), When: household.Get, Reading: rx.Const("Ana")})
	})
	expect(t, len(s.QueryAll("[data-setting]")), 2)
	expect(t, len(s.QueryAll("ul[data-untitled]")), 0)
	s.Press("button", "Change")
	expect(t, pressed, 1)
	// "Change" alone does not say what.
	id, _ := s.Find("button", "Change").Attr("aria-describedby")
	if about := s.QueryAll("#" + id); len(about) != 1 || about[0].Text() != "Main currency" {
		t.Errorf("the button is described by %q", id)
	}
	s.Find("switch", "Show cents")
	household.Set(true)
	s.WaitFor("the setting for several people", func() bool { return len(s.QueryAll("[data-setting]")) == 3 })
}

// The setting that comes first loses its line, also when the one before it is not shown.
func TestTheFirstSettingWithoutATitle(t *testing.T) {
	household := rx.New(false)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.SettingList(ctx, kit.Text{},
			design.Setting{ID: "shared", Label: kit.Lit("Shared"), When: household.Get, Reading: rx.Const("Ana")},
			design.Setting{ID: "base", Label: kit.Lit("Main currency"), Reading: rx.Const("US dollar")})
	})
	first := func() string {
		id, _ := s.QueryAll("[data-setting]")[0].Attr("data-setting")
		return id
	}
	expect(t, len(s.QueryAll("ul[data-untitled]")), 1)
	expect(t, first(), "base")
	household.Set(true)
	s.WaitFor("the setting for several people to come first", func() bool { return first() == "shared" })
}

func TestConfirmName(t *testing.T) {
	open, name, done := rx.New(false), rx.New("Home"), 0
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.ConfirmName(ctx, design.ConfirmNameOpts{Open: open, Title: kit.Lit("Erase this device"), Text: kit.Lit("The copy on the server stays."),
			Button: kit.Lit("Erase"), Name: name.Get, Other: &widgets.Action{ID: "backup", Label: kit.Lit("Save a backup first"), Variant: kit.Secondary}, Do: func() { done++ }})
	})
	open.Set(true)
	s.Find("button", "Save a backup first")
	erase := func() bool { _, off := s.Find("button", "Erase").Attr("disabled"); return !off }
	if erase() {
		t.Error("the button works before the name is typed")
	}
	s.Fill("Type Home to go on", "Hom")
	if erase() {
		t.Error("the button works with half the name")
	}
	s.Fill("Type Home to go on", " home ")
	s.WaitFor("the button to work", erase)
	s.Press("button", "Erase")
	s.WaitFor("the dialog to close", func() bool { return !open.Peek() })
	expect(t, done, 1)

	name.Set("") // a household without a name cannot be erased by pressing once
	open.Set(true)
	s.Field("Type delete to go on")
	if erase() {
		t.Error("the button works without a name")
	}
}

func TestShortcutsHaveWords(t *testing.T) {
	draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		for _, key := range design.Shortcuts() {
			if says := key.Does.Resolve(ctx); key.Keys == "" || says == "" || strings.HasPrefix(says, "web.") {
				t.Errorf("%q does %q", key.Keys, says)
			}
		}
		return h.P()
	})
}
