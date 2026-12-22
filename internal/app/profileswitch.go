// SPDX-License-Identifier: MIT

//go:build js && wasm

// profileswitch.go — C274 "Who's using CashFlux?" device profile-switch modal.
//
// SCOPE BOUNDARY: this is device-level profile gating + scope-switch auth only.
// It does NOT provide cryptographic per-member data isolation — all members share
// the same local dataset. Roles and PINs are a shared-device convenience layer,
// not per-member logins.
//
// Owner override: a member with RoleOwner may switch to ANY profile without
// entering the target member's PIN. Owners manage the household device and must
// not be blocked by another member's access PIN.
package app

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/scope"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// psHandle is captured by ProfileSwitchHost on each mount so openProfileSwitch
// can open the modal from outside any component (e.g. from the top bar's
// profile button click handler). Nil before the first mount — no-op in that window.
var psHandle interface {
	Get() bool
	Set(bool)
}

// openProfileSwitch opens the "Who's using CashFlux?" profile-switch modal.
// Safe to call before the host is mounted (no-op in that case).
func openProfileSwitch() {
	if psHandle != nil {
		psHandle.Set(true)
	}
}

// profileCardItemProps configures one selectable profile card in the modal.
// OnSelect is a plain func (not an On* hook) so the caller can build it in a
// loop without violating the GWC On*-hooks-in-loops rule.
type profileCardItemProps struct {
	MemberID   string // "" means Everyone (household view)
	MemberName string
	IsActive   bool
	HasPIN     bool
	OnSelect   func()
}

// profileCardItem is a stable per-card sub-component. Each instance owns its
// UseEvent hook at a fixed depth (never inside a loop), mirroring the
// scopeChip / OwnerShareRow pattern used elsewhere.
func profileCardItem(props profileCardItemProps) uic.Node {
	click := uic.UseEvent(func() { props.OnSelect() })
	cls := "ps-card"
	if props.IsActive {
		cls += " ps-card-active"
	}
	pinBadge := uic.Node(Fragment())
	if props.HasPIN {
		pinBadge = Span(css.Class("badge", "ps-pin-badge"), "🔒")
	}
	return Button(
		ClassStr(cls),
		Type("button"),
		Attr("aria-label", props.MemberName),
		Attr("aria-pressed", fmt.Sprintf("%t", props.IsActive)),
		Attr("data-testid", "ps-card-"+props.MemberID),
		OnClick(click),
		Span(css.Class("ps-card-name"), props.MemberName),
		pinBadge,
	)
}

// ProfileSwitchHost is the singleton "Who's using CashFlux?" profile-switcher
// modal host. Mount it once in Shell alongside SettingsHost / DialogHost so
// its hook depth is always constant regardless of which screen is active.
//
// Two-step flow:
//  1. Member-picker: lists Everyone + each household member (with 🔒 badge if
//     a PIN is needed). A card without one switches immediately, the others go to step 2.
//  2. PIN challenge: prompts for the target member's PIN. Correct → switch;
//     incorrect → error message, clear input, stay on challenge step.
//
// All hooks are declared unconditionally before any early return so the hook
// call order never changes between open and closed renders.
func ProfileSwitchHost() uic.Node {
	// ── hooks — always called, always in this order ───────────────────────

	// hook 1: is the modal currently open?
	open := state.UseAtom("cf:ps-open", false)
	psHandle = open // capture for openProfileSwitch()

	// hook 2: target member awaiting PIN ("" = pick phase, not PIN phase)
	pendingID := state.UseAtom("cf:ps-pending", "")

	// hook 3: PIN input value
	pinInput := state.UseAtom("cf:ps-pin", "")

	// hook 4: PIN error message
	pinErr := state.UseAtom("cf:ps-err", "")

	// hook 5: current active scope (for the picker's highlight state)
	scopeAtom := uistate.UseActiveScope()

	// hook 6: PIN text-input handler
	onPinInput := uic.UseEvent(func(v string) { pinInput.Set(v) })

	// pick is the card the reader has selected in the picker ("" = none yet).
	pick := state.UseAtom("cf:ps-pick", "")
	// closeAll resets all ephemeral state; plain func so it can be handed to the
	// FlipPanel's OnClose (header ✕ / Escape / backdrop) as well as wrapped in the
	// hook below for the body's own Cancel button.
	closeAll := func() {
		open.Set(false)
		pendingID.Set("")
		pinInput.Set("")
		pinErr.Set("")
		pick.Set("")
	}
	// hook 7: close / cancel — resets all ephemeral state
	doClose := uic.UseEvent(closeAll)
	// hook 10: Switch — switch to the picked member, or ask for its PIN first
	onSwitch := uic.UseEvent(func() {
		target := profileSwitchTarget(pick.Get(), scopeAtom.Get())
		pinInput.Set("")
		pinErr.Set("")
		if user, ok := profileUser(target); ok && user.AsksPIN {
			pendingID.Set(target)
			return
		}
		if err := switchToMember(target, ""); err != nil {
			pinErr.Set(uistate.KernelProblem(err))
			return
		}
		closeAll()
	})

	// hook 8: PIN submit — verify then switch or show error
	onPinSubmit := uic.UseEvent(func() {
		target := pendingID.Get()
		if err := switchToMember(target, pinInput.Get()); err != nil {
			pinErr.Set(uistate.KernelProblem(err))
			pinInput.Set("")
			return
		}
		closeAll()
	})

	// ── stable anchor when closed ─────────────────────────────────────────
	if !open.Get() {
		return Div(css.Class("cf-ps-root"))
	}

	// ── caller-is-owner check (owner override) ────────────────────────────
	using := profileUsing()
	actor := uistate.Actor()
	callerIsOwner := actor.MemberID != "" && actor.Role == domain.RoleOwner

	// ── PIN challenge step ────────────────────────────────────────────────
	if pid := pendingID.Get(); pid != "" {
		targetName := pid
		if user, ok := profileUser(pid); ok {
			targetName = user.Name
		}
		prompt := fmt.Sprintf(uistate.T("profileSwitch.pinPrompt"), targetName)
		return Div(css.Class("cf-ps-root"),
			uiw.FlipPanel(uiw.FlipPanelProps{
				Title:     uistate.T("profileSwitch.title"),
				Width:     uiw.FlipMediumW,
				Height:    uiw.FlipMediumH,
				NoFooter:  true,
				FlushBody: true,
				OnClose:   closeAll,
				Back: Fragment(
					Div(css.Class("modal-scroll"),
						P(css.Class("cf-dialog-msg"), prompt),
						Input(css.Class("set-input", "cf-dialog-input"),
							Type("password"),
							Attr("id", "cf-ps-pin"),
							Attr("autocomplete", "off"),
							Attr("autofocus", ""),
							Attr("aria-label", uistate.T("profileSwitch.pinLabel")),
							Placeholder(uistate.T("profileSwitch.pinLabel")),
							OnInput(onPinInput), uiw.FieldValue(pinInput.Get())),
						If(pinErr.Get() != "", P(css.Class("notice-danger"), pinErr.Get())),
					),
					Div(css.Class("modal-foot"),
						Button(css.Class("btn"), Type("button"), OnClick(doClose),
							uistate.T("profileSwitch.cancel")),
						Button(css.Class("btn btn-primary"), Type("button"), OnClick(onPinSubmit),
							uistate.T("profileSwitch.pinBtn")),
					),
				),
			}),
		)
	}

	// ── member-picker step ────────────────────────────────────────────────
	// A card selects; the Switch button in the actions bar commits. The selection starts on
	// the current member, so Switch does nothing new until the reader picks a different card.
	selected := profileSwitchSelection(pick.Get(), scopeAtom.Get())
	selectCard := func(id string) func() {
		return func() { pick.Set(id) }
	}

	// Seed cards without a class so the list can be spread into one container below.
	cards := []any{}
	// "Everyone (household)" card — always first in the list.
	cards = append(cards, uic.CreateElement(profileCardItem, profileCardItemProps{
		MemberID:   "everyone",
		MemberName: uistate.T("profileSwitch.everyone"),
		IsActive:   selected == "everyone",
		HasPIN:     false,
		OnSelect:   selectCard("everyone"),
	}))
	for _, user := range using.People {
		cards = append(cards, uic.CreateElement(profileCardItem, profileCardItemProps{
			MemberID:   user.ID,
			MemberName: user.Name,
			IsActive:   selected == user.ID,
			HasPIN:     user.AsksPIN,
			OnSelect:   selectCard(user.ID),
		}))
	}
	// Owner override disclosure — shown only to the current owner.
	if callerIsOwner {
		cards = append(cards, P(css.Class("muted", "ps-owner-note"), uistate.T("profileSwitch.ownerNote")))
	}

	return Div(css.Class("cf-ps-root"),
		uiw.FlipPanel(uiw.FlipPanelProps{
			Title:     uistate.T("profileSwitch.title"),
			Width:     uiw.FlipMediumW,
			Height:    uiw.FlipMediumH,
			NoFooter:  true,
			FlushBody: true,
			OnClose:   closeAll,
			Back: Fragment(
				Div(css.Class("modal-scroll"),
					If(using.Locked, P(css.Class("cf-dialog-msg"), uistate.T("profileSwitch.locked"))),
					Div(append([]any{css.Class("cf-ps-cards")}, cards...)...),
					If(pinErr.Get() != "", P(css.Class("notice-danger"), pinErr.Get()))),
				Div(css.Class("modal-foot"),
					Button(css.Class("btn"), Type("button"), OnClick(doClose),
						uistate.T("profileSwitch.cancel")),
					Button(css.Class("btn btn-primary"), Type("button"), OnClick(onSwitch),
						uistate.T("profileSwitch.switchAction")),
				),
			),
		}),
	)
}

// profileSwitchSelection is the card the reader has on: the picked one, or the current member
// until a pick is made. The household view's card id is "everyone".
func profileSwitchSelection(picked string, cur scope.ReportScope) string {
	if picked != "" {
		return picked
	}
	if len(cur.Owners) == 1 {
		return cur.Owners[0]
	}
	return "everyone"
}

// profileSwitchTarget is the member to switch to for a picked card: "" is the household view.
func profileSwitchTarget(picked string, cur scope.ReportScope) string {
	if id := profileSwitchSelection(picked, cur); id != "everyone" {
		return id
	}
	return ""
}

// profileUsing returns who can use the app here, or nobody when it cannot be read.
func profileUsing() household.Using {
	host, err := uistate.Kernel()
	if err != nil {
		return household.Using{}
	}
	using, err := host.Household.Using(context.Background())
	if err != nil {
		slog.Error("who can use the app cannot be read", "err", err)
	}
	return using
}

func profileUser(memberID string) (household.User, bool) {
	for _, user := range profileUsing().People {
		if user.ID == memberID {
			return user, true
		}
	}
	return household.User{}, false
}

// askWhoIsUsing opens the switcher when nothing can be changed until somebody is chosen.
func askWhoIsUsing() {
	if profileUsing().Locked {
		openProfileSwitch()
	}
}

// switchToMember makes a person the one who uses the app and shows what is theirs. An empty id shows
// the whole household and leaves who is using the app alone. The other parts of the view are reset.
func switchToMember(memberID, pin string) error {
	var owners []string
	if memberID != "" {
		host, err := uistate.Kernel()
		if err != nil {
			return err
		}
		if err := host.Household.Use(context.Background(), memberID, pin); err != nil {
			return err
		}
		owners = []string{memberID}
	}
	uistate.SetActiveScope(scope.ReportScope{Owners: owners})
	return nil
}

// ProfileSwitchButton opens the "Who's using CashFlux?" modal. It sits in the top bar's actions,
// beside the add (+) button, as a shared ToolButton.
func ProfileSwitchButton() uic.Node {
	openSwitch := uic.UseEvent(func() { openProfileSwitch() })
	return uiw.ToolButton(uiw.ToolButtonProps{Icon: icon.Users, Title: uistate.T("profileSwitch.switchBtn"), TestID: "profile-switch-btn"}, OnClick(openSwitch))
}
