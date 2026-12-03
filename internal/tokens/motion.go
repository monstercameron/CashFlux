// SPDX-License-Identifier: MIT

package tokens

// Canonical motion duration and easing curve tokens.
const (
	MotionFast = "var(--motion-fast)" // 120ms — hover, press, focus, border shifts
	MotionBase = "var(--motion-base)" // 180ms — panels, drawers, tab switches
	MotionSlow = "var(--motion-slow)" // 260ms — data bars, layout transitions

	EaseStandard = "var(--ease-standard)"
	EaseEmph     = "var(--ease-emph)"
)

// MotionRootEntries returns the canonical motion duration and easing :root tokens.
func MotionRootEntries() []Entry {
	return []Entry{
		{Name: "--motion-fast", Value: "120ms"},
		{Name: "--motion-base", Value: "180ms"},
		{Name: "--motion-slow", Value: "260ms"},
		{Name: "--ease-standard", Value: "cubic-bezier(0.2, 0, 0, 1)"},
		{Name: "--ease-emph", Value: "cubic-bezier(0.2, 0.8, 0.2, 1)"},
	}
}
