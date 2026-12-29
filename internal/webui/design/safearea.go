// SPDX-License-Identifier: MIT

package design

import (
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// safeAreaRules keep every shell surface clear of phone notches, rounded corners and home bars when
// the page uses viewport-fit=cover. The --cf-safe-* variables default to env(safe-area-inset-*, 0px),
// so normal browsers see zero change and tests can simulate portrait and landscape insets.
func safeAreaRules() []css.GlobalRule {
	const (
		bottomBar = `nav[data-bottom-bar="true"]:not([data-embedded="true"])`
		sheet     = openSurface + `[data-side]`
		middle    = `[data-top]:has(> ` + openSurface + `)`
		toasts    = `[data-toast-width]`
		flowToast = toasts + `[data-flow="true"]`
		dockPin   = `[data-dock][data-pinned="true"]`
		barTitle  = `:root:has([data-rail][data-column="true"]):not(:has([data-large-text="true"])) [data-page] > header > h1`
	)
	return []css.GlobalRule{
		css.Global(css.LayerBase, ":root", css.Decls(
			"--cf-safe-top: env(safe-area-inset-top, 0px); "+
				"--cf-safe-right: env(safe-area-inset-right, 0px); "+
				"--cf-safe-bottom: env(safe-area-inset-bottom, 0px); "+
				"--cf-safe-left: env(safe-area-inset-left, 0px)",
		)),
		// Top bar: extend background behind the notch while keeping content clear of top and sides.
		css.Global(css.LayerWhen, `header[data-sticky="true"]`, css.Decls(
			"box-sizing: border-box; padding-top: var(--cf-safe-top); padding-left: var(--cf-safe-left); padding-right: var(--cf-safe-right)",
		)),
		css.GlobalMedia(css.LayerWhen, "(min-width: 56.25rem)", barTitle, css.Decls(
			"padding-block-start: calc(var(--fw-size-bar-thin) + var(--cf-safe-top))",
		)),
		// Bottom bar: match widgets.BottomBar safe-area rules via --cf-safe-* so insets are testable.
		css.Global(css.LayerWhen, bottomBar, css.Decls(
			"height: calc(var(--fw-size-bottom-bar) + var(--cf-safe-bottom)); padding-block-end: var(--cf-safe-bottom); padding-left: var(--cf-safe-left); padding-right: var(--cf-safe-right)",
		)),
		// Main content and side rail stay clear of side notches in landscape while body fills the edge.
		css.Global(css.LayerWhen, "main:has(> [data-page]), [data-has-bottom-bar=\"true\"] main", css.Decls(
			"margin-left: var(--cf-safe-left); margin-right: var(--cf-safe-right)",
		)),
		css.Global(css.LayerWhen, `[data-rail][data-column="true"]`, css.Decls(
			"margin-left: var(--cf-safe-left); padding-block-end: var(--cf-safe-bottom)",
		)),
		// Pinned dock uses --cf-safe-bottom fallback when there is no bottom bar.
		css.Global(css.LayerWhen, dockPin, css.Decls(
			"inset-block-end: calc(var(--w-bottom-bar-space, var(--cf-safe-bottom)) + var(--fw-space-xs))",
		)),
		// Drawers / sheets stay clear of notch and home bar on every edge they touch.
		css.Global(css.LayerWhen, sheet+`[data-side="start"]`, css.Decls(
			"padding-top: max(var(--fw-pad-inset-lg), var(--cf-safe-top)); padding-bottom: max(var(--fw-pad-inset-lg), var(--cf-safe-bottom), var(--message-room, 0px)); padding-left: max(var(--fw-pad-inset-lg), var(--cf-safe-left))",
		)),
		css.Global(css.LayerWhen, sheet+`[data-side="end"]`, css.Decls(
			"padding-top: max(var(--fw-pad-inset-lg), var(--cf-safe-top)); padding-bottom: max(var(--fw-pad-inset-lg), var(--cf-safe-bottom), var(--message-room, 0px)); padding-right: max(var(--fw-pad-inset-lg), var(--cf-safe-right))",
		)),
		css.Global(css.LayerWhen, sheet+`[data-side="bottom"]`, css.Decls(
			"padding-left: max(var(--fw-pad-inset-lg), var(--cf-safe-left)); padding-right: max(var(--fw-pad-inset-lg), var(--cf-safe-right)); padding-bottom: max(var(--fw-pad-inset-lg), var(--cf-safe-bottom), var(--message-room, 0px))",
		)),
		css.Global(css.LayerWhen, sheet+`[data-side="top"]`, css.Decls(
			"padding-left: max(var(--fw-pad-inset-lg), var(--cf-safe-left)); padding-right: max(var(--fw-pad-inset-lg), var(--cf-safe-right)); padding-top: max(var(--fw-pad-inset-lg), var(--cf-safe-top))",
		)),
		// Dialog layer keeps modals clear of notch, rounded corners, home bar and floating messages.
		css.Global(css.LayerWhen, middle, css.Decls(
			"padding-top: max(var(--fw-space-md), var(--cf-safe-top)); padding-left: max(var(--fw-space-md), var(--cf-safe-left)); padding-right: max(var(--fw-space-md), var(--cf-safe-right)); padding-bottom: max(var(--fw-space-md), var(--cf-safe-bottom), var(--message-room, 0px))",
		)),
		// Messages (floating and flowed) keep clear of safe-area insets on every edge.
		css.Global(css.LayerWhen, toasts+`[data-pos$="end"]:not([data-flow="true"])`, css.Decls(
			"inset-inline-end: max(var(--w-toast-inset, var(--fw-space-md)), var(--cf-safe-right))",
		)),
		css.Global(css.LayerWhen, toasts+`[data-pos$="start"]:not([data-flow="true"])`, css.Decls(
			"inset-inline-start: max(var(--w-toast-inset, var(--fw-space-md)), var(--cf-safe-left))",
		)),
		css.Global(css.LayerWhen, toasts+`[data-pos^="top"]:not([data-flow="true"])`, css.Decls(
			"top: calc(max(var(--w-toast-inset, var(--fw-space-md)), var(--cf-safe-top)) + var(--fw-inset-toast))",
		)),
		css.Global(css.LayerWhen, toasts+`[data-pos^="bottom"]:not([data-flow="true"])`, css.Decls(
			"bottom: calc(max(var(--w-toast-inset, var(--fw-space-md)), var(--cf-safe-bottom)) + var(--fw-inset-toast) + var(--w-bottom-bar-space, var(--fw-inset-bar)))",
		)),
		css.Global(css.LayerWhen, flowToast, css.Decls(
			"padding-left: max(var(--fw-space-md), var(--cf-safe-left)); padding-right: max(var(--fw-space-md), var(--cf-safe-right)); padding-block-end: calc(var(--w-bottom-bar-space, var(--cf-safe-bottom)) + var(--fw-space-md))",
		)),
		// Selection bar on phones stays clear of horizontal side notches too.
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, `[data-fixed="true"]`, css.Decls(
			"padding-left: max(var(--fw-space-md), var(--cf-safe-left)); padding-right: max(var(--fw-space-md), var(--cf-safe-right))",
		)),
	}
}
