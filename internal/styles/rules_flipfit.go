// SPDX-License-Identifier: MIT

package styles

// registerFlipFit makes flip modals size to their CONTENT (UI/UX task #31):
// the wrap is a flex column whose height comes from the IN-FLOW back face —
// the decorative front face stays absolute for the 3D flip. Pairs with
// flippanel.go, where the Height prop became a max bound (height:auto +
// max-height inline), so sparse panels (Compare goals, Cover overages) hug
// their content while dense panels clamp and scroll exactly as before.
// Registered from Register() after the generated defaults.
func registerFlipFit() {
	rule(".flip-wrap",
		prop("display", "flex"),
		prop("flex-direction", "column"),
	)
	// The max bound only binds if the chain from the wrap down to the scrolling
	// body is unbroken. .flip-inner carries height:100% from the generated
	// defaults, which against an auto-height wrap resolves to auto — so the inner
	// sized to its content, the in-flow back face grew with it, and the wrap's
	// max-height clipped nothing (it has no overflow of its own). A tall panel
	// then rendered PAST the bottom of the viewport with its footer unreachable,
	// while .set-body — which is ready to scroll — was never given a height to
	// scroll within. Making the inner a flex item that may shrink (min-height:0)
	// restores the bound, and the body scrolls as the Height prop always claimed.
	rule(".flip-inner",
		prop("display", "flex"),
		prop("flex-direction", "column"),
		prop("flex", "1 1 auto"),
		prop("height", "auto"),
		prop("min-height", "0"),
	)
	rule(".flip-back",
		prop("position", "relative"),
		prop("flex", "1 1 auto"),
		prop("min-height", "0"),
	)
	// Native compositor entrance animations for FlipPanel (#108): the panel mounts
	// immediately with .flip-backdrop.show (opacity:1; pointer-events:auto) and
	// .flip-inner.flipped so it can never get stranded invisible or click-through.
	keyframes("cf-flip-backdrop-in",
		Frame{Offset: "from", Decls: []decl{opacity("0"), backdropFilter("blur(0px)")}},
		Frame{Offset: "to", Decls: []decl{opacity("1"), backdropFilter("blur(calc(3px * var(--wonder-on)))")}},
	)
	keyframes("cf-flip-card-in",
		Frame{Offset: "from", Decls: []decl{transform("rotateY(0) scale(.86)")}},
		Frame{Offset: "to", Decls: []decl{transform("rotateY(180deg) scale(1)")}},
	)
	rule(".flip-backdrop.show:not(.flip-no-entrance)",
		animation("cf-flip-backdrop-in var(--motion-slow) var(--ease-standard) both"),
	)
	rule(".flip-inner.flipped:not(.flip-no-entrance)",
		animation("cf-flip-card-in var(--motion-narrative) var(--ease-standard) both"),
	)
	// Respect prefers-reduced-motion: skip the 180-degree flip and backdrop
	// fade so dialogs appear immediately without unnecessary motion (#265).
	ruleMedia("(prefers-reduced-motion: reduce)", ".flip-backdrop.show:not(.flip-no-entrance), .flip-inner.flipped:not(.flip-no-entrance)",
		animation("none"),
	)
}
