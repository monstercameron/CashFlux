// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// AllocProfileFormProps configures the strategy flip-modal body.
type AllocProfileFormProps struct {
	OnDone func() // called to close the modal (Done / Cancel)
}

// AllocProfileForm is the "Adjust strategy" flip-modal body: the split mode + ranking profile,
// the emergency buffer + per-destination cap, the five criterion weights, and save/delete a
// custom profile. It reads and writes the shared alloc:* atoms, so the ranked plan on the main
// surface re-ranks live as the user tunes — and closes via OnDone. Its own component so its many
// input hooks sit at stable positions.
func AllocProfileForm(props AllocProfileFormProps) ui.Node {
	app := appstate.Default
	base := "USD"
	if app != nil {
		if b := app.Settings().BaseCurrency; b != "" {
			base = b
		}
	}
	mixes := allocMixes()

	profile := uistate.UseAllocProfileSel()
	mode := uistate.UseAllocModeSel()
	reserveAtom := uistate.UseAllocReserveStr()
	maxPerAtom := uistate.UseAllocMaxPerStr()
	wReturns := uistate.UseAllocWReturns()
	wStability := uistate.UseAllocWStability()
	wLiquidity := uistate.UseAllocWLiquidity()
	wDebt := uistate.UseAllocWDebt()
	wGoal := uistate.UseAllocWGoal()
	profName := ui.UseState("")
	profMsg := ui.UseState("")

	setWeights := func(w allocation.Weights) {
		wReturns.Set(trimWeight(w.Interest))
		wStability.Set(trimWeight(w.Safe))
		wLiquidity.Set(trimWeight(w.Access))
		wDebt.Set(trimWeight(w.Debt))
		wGoal.Set(trimWeight(w.Goal))
	}

	onMode := ui.UseEvent(func(e ui.Event) { mode.Set(e.GetValue()) })
	onProfile := ui.UseEvent(func(e ui.Event) {
		sel := e.GetValue()
		profile.Set(sel)
		setWeights(allocMix(mixes, sel).Weights)
		profMsg.Set("")
	})
	onReserve := ui.UseEvent(func(v string) { reserveAtom.Set(v) })
	onMaxPer := ui.UseEvent(func(v string) { maxPerAtom.Set(v) })
	onWReturns := ui.UseEvent(func(v string) { wReturns.Set(v) })
	onWStability := ui.UseEvent(func(v string) { wStability.Set(v) })
	onWLiquidity := ui.UseEvent(func(v string) { wLiquidity.Set(v) })
	onWDebt := ui.UseEvent(func(v string) { wDebt.Set(v) })
	onWGoal := ui.UseEvent(func(v string) { wGoal.Set(v) })
	onProfName := ui.UseEvent(func(v string) { profName.Set(v) })

	saveProfile := ui.UseEvent(Prevent(func() {
		host, err := uistate.Kernel()
		if err != nil {
			profMsg.Set(uistate.KernelProblem(err))
			return
		}
		name := strings.TrimSpace(profName.Get())
		if name == "" {
			profMsg.Set(uistate.T("allocate.profileNameRequired"))
			return
		}
		mix := allocation.Mix{ID: kernel.NewID(), Name: name, Weights: allocation.Weights{
			Interest: weightTenths(wReturns.Get()), Safe: weightTenths(wStability.Get()), Access: weightTenths(wLiquidity.Get()),
			Debt: weightTenths(wDebt.Get()), Goal: weightTenths(wGoal.Get()),
		}}
		if _, err := host.Allocation.AddMix(context.Background(), mix); err != nil {
			profMsg.Set(uistate.KernelProblem(err))
			return
		}
		profName.Set("")
		profile.Set("saved:" + mix.ID)
		profMsg.Set(uistate.T("allocate.profileSaved"))
	}))
	deleteProfile := ui.UseEvent(Prevent(func() {
		// Built-in mixes have no name of their own and stay.
		mix := allocMix(mixes, profile.Get())
		if mix.Name == "" {
			return
		}
		uistate.ConfirmModal(uistate.T("allocate.deleteProfileConfirm", mix.Name), true, func(yes bool) {
			if !yes {
				return
			}
			host, err := uistate.Kernel()
			if err == nil {
				_, err = host.Allocation.RemoveMix(context.Background(), mix.ID, mix.Stamp)
			}
			if err != nil {
				profMsg.Set(uistate.KernelProblem(err))
				return
			}
			profile.Set(allocation.MixBalanced)
			setWeights(allocMix(mixes, allocation.MixBalanced).Weights)
			profMsg.Set("")
		})
	}))
	done := ui.UseEvent(Prevent(func() {
		if props.OnDone != nil {
			props.OnDone()
		}
	}))

	profOpts := []any{
		Option(Value("balanced"), SelectedIf(profile.Get() == "balanced"), uistate.T("allocate.balanced")),
		Option(Value("returns"), SelectedIf(profile.Get() == "returns"), uistate.T("allocate.maxReturns")),
		Option(Value("safety"), SelectedIf(profile.Get() == "safety"), uistate.T("allocate.safety")),
		Option(Value("debt"), SelectedIf(profile.Get() == "debt"), uistate.T("allocate.debt")),
		Option(Value("goals"), SelectedIf(profile.Get() == "goals"), uistate.T("allocate.goals")),
	}
	own := false
	for _, mix := range mixes {
		if mix.Name != "" {
			own = true
			key := "saved:" + mix.ID
			profOpts = append(profOpts, Option(Value(key), SelectedIf(profile.Get() == key), mix.Name))
		}
	}

	return Div(css.Class("alloc-profile-modal"),
		Form(css.Class("alloc-profile-form"), OnSubmit(done),
			Div(css.Class("form-grid"),
				labeledField(uistate.T("allocate.modeLabel"),
					Select(css.Class("field"), Attr("aria-label", uistate.T("allocate.modeLabel")), Attr("data-testid", "allocate-mode"), OnChange(onMode),
						Option(Value("weighted"), SelectedIf(mode.Get() == "weighted"), uistate.T("allocate.modeWeighted")),
						Option(Value("fill"), SelectedIf(mode.Get() == "fill"), uistate.T("allocate.modeFillToTarget")),
					)),
				labeledField(uistate.T("allocate.profileLabel"),
					Select(css.Class("field"), Attr("aria-label", uistate.T("allocate.profileLabel")), OnChange(onProfile), profOpts)),
				labeledField(uistate.T("allocate.reserveFieldLabel"),
					Input(css.Class("field"), Type("number"), Attr("min", "0"), Step("0.01"), Attr("aria-label", uistate.T("allocate.reserveFieldLabel")),
						Placeholder(uistate.T("allocate.reservePlaceholder", base)), OnInput(onReserve), uiw.FieldValue(reserveAtom.Get()))),
				labeledField(uistate.T("allocate.maxPerFieldLabel"),
					Input(css.Class("field"), Type("number"), Attr("min", "0"), Step("0.01"), Attr("aria-label", uistate.T("allocate.maxPerFieldLabel")),
						Title(uistate.T("allocate.maxPerTitle")), Placeholder(uistate.T("allocate.maxPerPlaceholder", base)), OnInput(onMaxPer), uiw.FieldValue(maxPerAtom.Get()))),
			),
			Div(css.Class("alloc-weights"),
				Div(css.Class("alloc-weights-label", tw.TextDim), uistate.T("allocate.weightsLabel")),
				Div(css.Class("form-grid alloc-weights-grid"),
					allocWeightField(uistate.T("allocate.critReturns"), wReturns.Get(), onWReturns),
					allocWeightField(uistate.T("allocate.critStability"), wStability.Get(), onWStability),
					allocWeightField(uistate.T("allocate.critLiquidity"), wLiquidity.Get(), onWLiquidity),
					allocWeightField(uistate.T("allocate.critDebt"), wDebt.Get(), onWDebt),
					allocWeightField(uistate.T("allocate.critGoal"), wGoal.Get(), onWGoal),
				),
				Div(css.Class("alloc-save-profile"),
					Input(css.Class("field"), Type("text"), Attr("aria-label", uistate.T("allocate.profileNameLabel")),
						Placeholder(uistate.T("allocate.profileNamePlaceholder")), OnInput(onProfName), uiw.FieldValue(profName.Get())),
					Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "allocate-save-profile"), OnClick(saveProfile), uistate.T("allocate.saveProfile")),
					If(own, Button(css.Class("btn btn-sm"), Type("button"), OnClick(deleteProfile), uistate.T("allocate.deleteProfile"))),
				),
				If(profMsg.Get() != "", P(css.Class("muted"), profMsg.Get())),
			),
			Div(css.Class("modal-sticky-foot"),
				Button(css.Class("btn btn-primary"), Type("submit"), Attr("data-testid", "allocate-strategy-done"), uistate.T("allocate.strategyDone")),
			),
		),
	)
}
