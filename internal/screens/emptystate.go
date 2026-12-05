// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/icon"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// emptyCTAProps configures an EmptyStateCTA block.
type emptyCTAProps struct {
	// Message is the friendly line explaining the list is empty.
	Message string
	// CTALabel is the button text (e.g. "Add your first goal").
	CTALabel string
	// FocusID is the id of the add form's first field; clicking the button moves
	// the cursor there (see focusByID). Empty FocusID renders just the message.
	FocusID string
	// AddTarget, when set and FocusID is empty, makes the CTA open the matching
	// entity's add modal via uistate.SetAddTarget (e.g. "goal", "account",
	// "budget"). Takes precedence over Href when both are set.
	AddTarget string
	// Href, when set, makes the CTA navigate to this logical route instead of
	// focusing a field or opening a modal — for derived screens (Bills,
	// Subscriptions, Reports) whose data is created elsewhere. Takes effect only
	// when FocusID and AddTarget are both empty.
	Href string
	// Icon is the muted glyph shown above a first-run empty state (CTA variant).
	// Unset falls back to a neutral box glyph (C46). Ignored for the bare-message
	// variant, where a glyph would clutter transient "no match" / "all done" lines.
	Icon icon.Name
	// ImportLink, when true, adds a secondary "Import from a file" link below the
	// primary CTA that navigates to /documents (C14) — so a user staring at an
	// empty accounts/transactions list discovers the bulk-import path instead of
	// only the one-at-a-time add flow.
	ImportLink bool
}

// EmptyStateCTA renders a friendly empty-state block: a short message plus a
// button that opens the entity's add modal (AddTarget), jumps the cursor to an
// inline add form (FocusID), or navigates to a route (Href). It is its own
// component so its click handler hooks stay stable as the list toggles between
// empty and non-empty (mounting/unmounting a whole component is safe; reordering
// hooks inside a stable one is not).
func EmptyStateCTA(props emptyCTAProps) ui.Node {
	nav := router.UseNavigate()
	onClick := func() { focusByID(props.FocusID) }
	onNav := func() { nav.Navigate(uistate.RoutePath(props.Href)) }
	onAddTarget := func() {
		if props.AddTarget == "transaction" {
			if app := appstate.Default; app != nil && len(app.Accounts()) == 0 {
				uistate.SetAddTarget("account")
				uistate.PostNotice("Add an account first, then record your first transaction.", false)
				return
			}
			uistate.SetQuickAdd(true)
			return
		}
		uistate.SetAddTarget(props.AddTarget)
	}
	onImport := func() { nav.Navigate(uistate.RoutePath("/documents")) }

	// No action: plain transient line ("no match" / "all done").
	if props.FocusID == "" && props.AddTarget == "" && props.Href == "" {
		return P(css.Class("empty"), props.Message)
	}

	glyph := props.Icon
	if !glyph.Valid() {
		glyph = icon.Box
	}
	var primaryFn func()
	showImport := props.ImportLink
	switch {
	case props.FocusID != "":
		primaryFn = onClick
	case props.AddTarget != "":
		primaryFn = onAddTarget
	default:
		primaryFn = onNav
		showImport = false
	}

	var actions []any
	actions = append(actions, uiw.ActionButton(uiw.ActionButtonProps{
		Label:   props.CTALabel,
		Kind:    uiw.ActionPrimary,
		OnClick: primaryFn,
	}))
	if showImport {
		actions = append(actions, uiw.ActionButton(uiw.ActionButtonProps{
			Label:   uistate.T("common.importFromFile"),
			Kind:    uiw.ActionGhost,
			Class:   "btn-link " + tw.Fold(tw.FontXS, tw.Mt1),
			TestID:  "empty-import-link",
			OnClick: onImport,
		}))
	}
	return uiw.EmptyState(uiw.EmptyStateProps{
		Icon:   glyph,
		Body:   props.Message,
		Action: Fragment(actions...),
		Class:  "empty-cta",
	})
}
