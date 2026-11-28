// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"strconv"
	"strings"

	uiw "github.com/monstercameron/CashFlux/internal/ui"

	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// agentMemoryForm is the transparent agent-memory editor (AG19) in Settings → AI:
// it lists the durable facts the assistant remembers and lets the user edit or
// forget any of them, plus add one manually. The store lives in the dataset's
// settings KV (uistate.LoadAgentMemory/PersistAgentMemory) so it travels with the
// dataset and survives a wipe. Capture stays explicit — the assistant only writes
// here via its approved remember_fact tool, and everything it writes is visible and
// editable in this list.
func agentMemoryForm() uic.Node {
	rev := uic.UseState(0)
	addDraft := uic.UseState("")
	refresh := func() { rev.Update(func(n int) int { return n + 1 }) }
	_ = rev.Get() // re-render on mutation

	mem := uistate.LoadAgentMemory()

	save := func(i int, val string) {
		next := uistate.LoadAgentMemory().Edit(i, val)
		uistate.PersistAgentMemory(next)
		uistate.RequestPersist()
		refresh()
	}
	del := func(i int) {
		next := uistate.LoadAgentMemory().Delete(i)
		uistate.PersistAgentMemory(next)
		uistate.RequestPersist()
		refresh()
	}
	onAdd := uic.UseEvent(func(v string) { addDraft.Set(v) })

	var body uic.Node
	if mem.Len() == 0 {
		body = P(css.Class(tw.Text12, tw.TextDim), uistate.T("settings.memoryEmpty"))
	} else {
		rows := make([]uic.Node, 0, mem.Len())
		for i, f := range mem.Facts {
			rows = append(rows, uic.CreateElement(agentMemoryRow, agentMemoryRowProps{
				Index: i, Fact: f, OnSave: save, OnDelete: del,
			}))
		}
		body = Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap2), Attr("data-testid", "settings-agent-memory-list"), rows)
	}

	var countPill uic.Node
	if mem.Len() > 0 {
		countPill = uiw.Pill(uiw.PillProps{Label: uistate.T("ai1.memoryCountPill", mem.Len()), Tone: uiw.PillNeutral})
	}

	return uiw.Card(uiw.CardProps{
		TestID: "settings-agent-memory",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.Text15, tw.FontSemibold), uistate.T("settings.memoryTitle")),
			countPill,
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			P(css.Class(tw.Text14, tw.TextDim), uistate.T("settings.memoryHint")),
			body,
			Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
				Input(css.Class("set-input"), Type("text"), Attr("spellcheck", "false"),
					Attr("aria-label", uistate.T("settings.memoryAddPlaceholder")), Attr("data-testid", "settings-agent-memory-add"),
					Placeholder(uistate.T("settings.memoryAddPlaceholder")), OnInput(onAdd), uiw.FieldValue(addDraft.Get())),
				uiw.ActionButton(uiw.ActionButtonProps{
					Label:  uistate.T("settings.memoryAdd"),
					Kind:   uiw.ActionPrimary,
					Class:  "btn-sm",
					TestID: "settings-agent-memory-add-btn",
					OnClick: func() {
						if uistate.RememberFact(addDraft.Get()) {
							addDraft.Set("")
						}
						refresh()
					},
				}),
			),
		),
	})
}

type agentMemoryRowProps struct {
	Index    int
	Fact     string
	OnSave   func(i int, val string)
	OnDelete func(i int)
}

// agentMemoryRow is one editable remembered-fact row. Its own component so the
// input's change hook and the delete-click hook sit at stable positions across the
// variable-length list (the On*-hooks-in-loops rule).
func agentMemoryRow(props agentMemoryRowProps) uic.Node {
	draft := uic.UseState(props.Fact)
	onEdit := uic.UseEvent(func(v string) {
		draft.Set(v)
		if props.OnSave != nil && strings.TrimSpace(v) != "" {
			props.OnSave(props.Index, v)
		}
	})
	return Div(css.Class("toggle-row", tw.Gap2), Attr("data-testid", "settings-agent-memory-row-"+strconv.Itoa(props.Index)),
		Input(css.Class("set-input", tw.WFull), Type("text"), Attr("spellcheck", "false"),
			Attr("aria-label", uistate.T("settings.memoryEditAria")),
			Value(draft.Get()), OnChange(onEdit)),
		uiw.ActionButton(uiw.ActionButtonProps{
			Label:     uistate.T("settings.memoryDelete"),
			AriaLabel: uistate.T("settings.memoryDeleteAria"),
			Title:     uistate.T("settings.memoryDeleteAria"),
			Kind:      uiw.ActionQuiet,
			Class:     "btn-sm",
			OnClick: func() {
				if props.OnDelete != nil {
					props.OnDelete(props.Index)
				}
			},
		}),
	)
}
