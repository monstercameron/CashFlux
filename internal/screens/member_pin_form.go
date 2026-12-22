// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel/household"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// pinState says whether somebody has a PIN on this device, whether the person using the app may
// change it, and whether that needs the PIN set now.
type pinState struct{ Has, CanSet, Asks bool }

func memberPINState(memberID string) pinState {
	host, err := uistate.Kernel()
	if err != nil {
		return pinState{}
	}
	details, err := host.Household.Open(context.Background(), memberID)
	if err != nil || details.Person == nil {
		return pinState{}
	}
	return pinState{Has: details.Person.HasPIN, CanSet: details.Person.CanSetPIN, Asks: details.Person.AsksPIN}
}

type memberPINFormProps struct {
	MemberID string
	OnDone   func()
}

// memberPINForm sets, changes or removes a PIN.
func memberPINForm(props memberPINFormProps) ui.Node {
	present, pin, problem := ui.UseState(""), ui.UseState(""), ui.UseState("")
	onPresent := ui.UseEvent(func(v string) { present.Set(v) })
	onPIN := ui.UseEvent(func(v string) { pin.Set(v) })
	run := func(change func(household.API) error) {
		host, err := uistate.Kernel()
		if err == nil {
			err = change(host.Household)
		}
		if err != nil {
			problem.Set(uistate.KernelProblem(err))
			return
		}
		props.OnDone()
	}
	save := ui.UseEvent(Prevent(func() {
		run(func(api household.API) error {
			return api.SetPIN(context.Background(), props.MemberID, present.Get(), pin.Get())
		})
	}))
	remove := ui.UseEvent(Prevent(func() {
		run(func(api household.API) error {
			return api.ClearPIN(context.Background(), props.MemberID, present.Get())
		})
	}))
	cancel := ui.UseEvent(Prevent(func() { props.OnDone() }))
	state := memberPINState(props.MemberID)
	label := uistate.T("profileSwitch.setPIN")
	if state.Has {
		label = uistate.T("profileSwitch.changePIN")
	}
	field := func(id, name string, value string, on ui.Handler) ui.Node {
		return uiw.FormField(name, Input(css.Class("field"), Attr("id", id), Type("password"), Attr("autocomplete", "off"),
			Attr("data-testid", id), OnInput(on), uiw.FieldValue(value)))
	}
	return Form(css.Class("form-grid"), Attr("data-testid", "member-pin-form-"+props.MemberID), OnSubmit(save),
		If(state.Asks, field("member-pin-present-"+props.MemberID, uistate.T("profileSwitch.pinPresent"), present.Get(), onPresent)),
		field("member-pin-"+props.MemberID, uistate.T("profileSwitch.pinNew"), pin.Get(), onPIN),
		If(problem.Get() != "", P(css.Class("notice-danger"), problem.Get())),
		Div(css.Class("modal-sticky-foot"),
			Button(css.Class("btn btn-primary"), Type("submit"), label),
			If(state.Has, Button(css.Class("btn"), Type("button"), Attr("data-testid", "member-remove-pin-"+props.MemberID), OnClick(remove), uistate.T("profileSwitch.removePIN"))),
			Button(css.Class("btn"), Type("button"), OnClick(cancel), uistate.T("profileSwitch.pinFormCancel")),
		),
	)
}
