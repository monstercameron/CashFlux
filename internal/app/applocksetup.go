// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/applock"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

const appLockSetupFormID = "cf-applock-setup-form"

var (
	appLockSetupHandle  state.Atom[bool]
	appLockSetupMounted bool
)

// showAppLockSetup opens the FlipPanel passcode-setup modal. When the user
// enables the lock, onDone is called so callers can refresh their view. A passcode that is there
// already is asked for first.
func showAppLockSetup(onDone func()) {
	confirmPasscode(uistate.T("applock.confirmChange"), func() {
		appLockOnDone = onDone
		if appLockSetupMounted {
			appLockSetupHandle.Set(true)
		}
	})
}

// AppLockSetupHost is the singleton shell-root FlipPanel for setting or
// changing the device app-lock passcode. Mounted once in Shell alongside
// ProfileSwitchHost so it inherits the standard 3D flip animation, focus trap,
// and WCAG AA styling.
func AppLockSetupHost() uic.Node {
	open := state.UseAtom("cf:applock-setup-open", false)
	appLockSetupHandle = open
	appLockSetupMounted = true

	if !open.Get() {
		return Fragment()
	}

	return uic.CreateElement(appLockSetupPanel, appLockSetupPanelProps{
		Initial: loadAppLock(),
		OnClose: func() { open.Set(false) },
	})
}

type appLockSetupPanelProps struct {
	Initial applock.Config
	OnClose func()
}

// appLockSetupPanel mounts fresh whenever the setup dialog opens, so its
// auto-lock minutes and hint always start from the saved lock settings.
func appLockSetupPanel(props appLockSetupPanelProps) uic.Node {
	initialMins := props.Initial.AutoLockMinutes
	if initialMins < 0 {
		initialMins = 0
	}
	pass := uic.UseState("")
	confirm := uic.UseState("")
	mins := uic.UseState(strconv.Itoa(initialMins))
	hint := uic.UseState(props.Initial.Hint)
	errMsg := uic.UseState("")

	resetAndClose := func() {
		pass.Set("")
		confirm.Set("")
		mins.Set("0")
		hint.Set("")
		errMsg.Set("")
		if props.OnClose != nil {
			props.OnClose()
		}
	}

	onSubmit := uic.UseEvent(Prevent(func() {
		p := strings.TrimSpace(pass.Get())
		c := strings.TrimSpace(confirm.Get())
		switch {
		case p == "":
			errMsg.Set(uistate.T("applock.needPasscode"))
			return
		case applock.PasscodeStrength(p) == applock.StrengthTooShort:
			errMsg.Set(uistate.T("applock.tooShort"))
			return
		case applock.PasscodeStrength(p) == applock.StrengthWeak:
			errMsg.Set(uistate.T("applock.tooWeak"))
			return
		case p != c:
			errMsg.Set(uistate.T("applock.mismatch"))
			return
		}
		h := strings.TrimSpace(hint.Get())
		if !applock.ValidHint(h, p) {
			errMsg.Set(uistate.T("applock.hintLeaks"))
			return
		}
		m := 0
		if v, err := strconv.Atoi(strings.TrimSpace(mins.Get())); err == nil && v > 0 {
			m = v
		}
		if enableAppLock(p, m, h) {
			resetAndClose()
			if appLockOnDone != nil {
				appLockOnDone()
			}
		}
	}))

	return uiw.FlipPanel(uiw.FlipPanelProps{
		Title:        uistate.T("applock.setTitle"),
		Width:        uiw.FlipSmallW,
		Height:       "510px",
		FormID:       appLockSetupFormID,
		SaveLabel:    uistate.T("applock.enable"),
		SaveID:       "cf-al-ok",
		SaveTestID:   "cf-al-ok",
		CancelTestID: "cf-al-cancel",
		OnClose:      resetAndClose,
		Back: Div(ID("cf-applock-setup"), Form(ID(appLockSetupFormID), css.Class(tw.Flex, tw.FlexCol, tw.Gap3), OnSubmit(onSubmit),
			uiw.FormFieldTight(uistate.T("applock.passcode"), uiw.TextInput(uiw.TextFieldProps{
				ID:          "cf-al-pass",
				InputType:   "password",
				AriaLabel:   uistate.T("applock.passcode"),
				Placeholder: uistate.T("applock.passcode"),
				Value:       pass.Get(),
				OnInput:     func(v string) { pass.Set(v); errMsg.Set("") },
				Extra:       []any{Attr("inputmode", "numeric"), Attr("autocomplete", "new-password")},
			})),
			uiw.FormFieldTight(uistate.T("applock.confirm"), uiw.TextInput(uiw.TextFieldProps{
				ID:          "cf-al-confirm",
				InputType:   "password",
				AriaLabel:   uistate.T("applock.confirm"),
				Placeholder: uistate.T("applock.confirm"),
				Value:       confirm.Get(),
				OnInput:     func(v string) { confirm.Set(v); errMsg.Set("") },
				Extra:       []any{Attr("inputmode", "numeric"), Attr("autocomplete", "new-password")},
			})),
			uiw.FormFieldTight(uistate.T("applock.autoLabel"), uiw.NumberInput(uiw.TextFieldProps{
				ID:        "cf-al-mins",
				Min:       "0",
				AriaLabel: uistate.T("applock.autoLabel"),
				Value:     mins.Get(),
				OnInput:   func(v string) { mins.Set(v) },
			})),
			uiw.FormFieldTight(uistate.T("applock.hintLabel"), uiw.TextInput(uiw.TextFieldProps{
				ID:          "cf-al-hint",
				AriaLabel:   uistate.T("applock.hintLabel"),
				Placeholder: uistate.T("applock.hintPlaceholder"),
				Value:       hint.Get(),
				OnInput:     func(v string) { hint.Set(v); errMsg.Set("") },
			})),
			If(errMsg.Get() != "", P(ID("cf-al-err"), css.Class("err"), Attr("role", "alert"), errMsg.Get())),
		)),
	})
}
