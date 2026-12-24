// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// wfPresetGalleryProps carries the refresh callback the workflows deck uses to
// re-read the registry after a preset is added.
type wfPresetGalleryProps struct {
	Presets []workflows.Preset
	Refresh func()
}

// wfPresetGallery renders the ready-made automation catalog (C405).
//
// The composer could already express all of these; what it could not do is tell
// someone which ones are worth having. Two templates were not enough runway over
// a blank trigger/condition/actions form, so the gallery ships six complete
// automations with the reasoning done, each stating in plain English when it
// fires and what it does before it is added.
func wfPresetGallery(props wfPresetGalleryProps) ui.Node {
	presets := props.Presets
	cards := make([]any, 0, len(presets))
	for _, p := range presets {
		cards = append(cards, ui.CreateElement(wfPresetCard, wfPresetCardProps{
			Preset: p, Refresh: props.Refresh,
		}))
	}
	return Div(css.Class("wf-quick"), Attr("data-testid", "wf-preset-gallery"),
		H3(css.Class("wf-sec-title"), uistate.T("wfpreset.title")),
		P(css.Class("wf-sec-lede"), uistate.T("wfpreset.lede")),
		Div(css.Class("wf-preset-grid"), cards),
	)
}

type wfPresetCardProps struct {
	Preset  workflows.Preset
	Refresh func()
}

// wfPresetCard is one gallery entry. Each card is its own component because it
// owns a click hook — the framework's rule about interactive elements inside a
// variable-length list.
func wfPresetCard(props wfPresetCardProps) ui.Node {
	p := props.Preset
	added := ui.UseState(false)
	draftID := ui.UseState(kernel.NewID())

	add := ui.UseEvent(Prevent(func() {
		name := uistate.T(p.NameKey)
		if problem := doWorkflow(func(ctx context.Context, api workflows.OldAPI) error {
			_, err := api.AddPreset(ctx, workflows.NewPreset{ID: draftID.Get(), PresetID: p.ID, Name: name})
			return err
		}); problem != "" {
			uistate.PostNotice(problem, true)
			return
		}
		draftID.Set(kernel.NewID())
		added.Set(true)
		uistate.PostNotice(uistate.T("wfpreset.added", name), false)
		if props.Refresh != nil {
			props.Refresh()
		}
	}))

	// Adding the same preset twice is legal — two "big charge" rules at different
	// thresholds is a reasonable thing to want — so the button stays live and only
	// its label acknowledges the first add.
	label := uistate.T("wfpreset.add")
	if added.Get() {
		label = uistate.T("wfpreset.addAgain")
	}

	return Div(css.Class("wf-preset-card"), Attr("data-testid", "wf-preset-"+p.ID),
		H4(css.Class("wf-preset-name"), uistate.T(p.NameKey)),
		P(css.Class("wf-preset-desc"), uistate.T(p.TextKey)),
		Div(css.Class("wf-preset-meta"),
			Span(css.Class("wf-chip"), triggerLabel(p.Trigger)),
			Span(css.Class("wf-chip"), actionsLabel(len(p.Actions))),
		),
		Button(css.Class("btn btn-sm"), Type("button"),
			Attr("data-testid", "wf-preset-add-"+p.ID), OnClick(add), label),
	)
}
