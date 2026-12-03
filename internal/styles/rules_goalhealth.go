// SPDX-License-Identifier: MIT

package styles

// registerGoalHealthTones styles the two honest pace states added so the Goals card
// badge agrees with the Smart assistant: "Watch" (the deadline needs more than a fair
// share of free cash — a stretch) reads amber like the due-soon state, and "At risk"
// (unreachable even with all free cash) reads red like an overdue goal. The card gets a
// matching red inset for At risk so its tone and its badge never disagree. Theme tokens
// only, so both light and dark track automatically.
func registerGoalHealthTones() {
	// Watch badge — amber, matching .pace-soon so the two "keep an eye on it" states read alike.
	rule(".pace-watch",
		background("color-mix(in srgb, var(--warn) 16%, transparent)"),
		border("1px solid color-mix(in srgb, var(--warn) 34%, transparent)"),
		color("var(--warn)"),
	)
	// At-risk badge — danger, matching .pace-overdue: the deadline can't be met at the
	// available pace, the strongest pace warning short of already-overdue.
	rule(".pace-atrisk",
		background("color-mix(in srgb, var(--danger) 16%, transparent)"),
		border("1px solid color-mix(in srgb, var(--danger) 36%, transparent)"),
		color("var(--danger)"),
	)
	// At-risk card tint — a red inset + faint wash, mirroring the overdue card, so the
	// whole row reads at risk at a glance, not just the badge.
	rule(".bento-goals .goal-card.is-atrisk",
		boxShadow("inset 4px 0 0 var(--danger)"),
		background("color-mix(in srgb, var(--danger) 6%, var(--bg-elev))"),
	)
	// The diagnostic reason line under the badge — quiet by default (it's supporting
	// detail), tinted to match the verdict for the two that warn.
	rule(".goal-pace-reason",
		fontSize("var(--font-size-xs)"),
		lineHeight("1.35"),
		color("var(--text-dim)"),
		margin("var(--space-1) 0 var(--space-1)"),
	)
	rule(".goal-pace-reason-watch",
		color("var(--warn)"),
	)
	rule(".goal-pace-reason-atrisk",
		color("var(--danger)"),
	)
}
