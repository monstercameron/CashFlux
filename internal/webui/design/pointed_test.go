// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestARowAndItsMarkPointAtEachOther(t *testing.T) {
	pointed := rx.New("")
	rows := tasks("Rent", "Power", "Water", "Letter")
	rows[0].Part, rows[1].Part, rows[2].Part = "the 1st", "the 5th", "the 5th"
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Bills"), Rows: rx.Const(rows), Pointed: pointed})
	})
	row := func(id string) *testkit.TestEl { return s.QueryAll(`[data-row="` + id + `"]`)[0] }
	lit := func() string {
		var out []string
		for _, r := range rows {
			if now, _ := row(r.ID).Attr("data-pointed"); now == "true" {
				out = append(out, r.Title)
			}
		}
		return strings.Join(out, ", ")
	}
	for _, step := range []struct {
		name       string
		do         func()
		part, rows string
	}{
		{"the pointer comes", func() { row(rows[0].ID).DispatchEventData("pointerover", testkit.EventData{}) }, "the 1st", "Rent"},
		{"it goes to one of two rows of a part", func() { row(rows[1].ID).DispatchEventData("pointerover", testkit.EventData{}) }, "the 5th", "Power, Water"},
		{"it goes to a row without a part", func() { row(rows[3].ID).DispatchEventData("pointerover", testkit.EventData{}) }, "", ""},
		{"the focus comes", func() { row(rows[0].ID).DispatchEventData("focusin", testkit.EventData{}) }, "the 1st", "Rent"},
		{"the focus goes", func() { row(rows[0].ID).DispatchEventData("focusout", testkit.EventData{}) }, "", ""},
		{"the picture points", func() { pointed.Set("the 5th") }, "the 5th", "Power, Water"},
	} {
		step.do()
		s.Flush()
		if pointed.Peek() != step.part || lit() != step.rows {
			t.Errorf("%s: pointed at %q with %q standing out, want %q and %q", step.name, pointed.Peek(), lit(), step.part, step.rows)
		}
	}
}
