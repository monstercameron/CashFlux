// SPDX-License-Identifier: MIT

package ui

import "strings"

// TabDirection describes the navigation direction between two tabs in a strip.
type TabDirection string

const (
	// TabFade is used on initial mount, same-tab renders, or unrecognized tabs.
	TabFade TabDirection = "fade"
	// TabNext indicates left-to-right navigation to a higher-index tab.
	TabNext TabDirection = "next"
	// TabPrev indicates right-to-left navigation to a lower-index tab.
	TabPrev TabDirection = "prev"
)

// TabTransitionDirection determines the directional glide from prev to next
// given the left-to-right tab slug order.
func TabTransitionDirection(order []string, prev, next string) TabDirection {
	prevNorm := strings.ToLower(strings.TrimSpace(prev))
	nextNorm := strings.ToLower(strings.TrimSpace(next))
	if prevNorm == "" || nextNorm == "" || prevNorm == nextNorm {
		return TabFade
	}
	prevIdx, nextIdx := -1, -1
	for i, slug := range order {
		s := strings.ToLower(strings.TrimSpace(slug))
		if s == prevNorm {
			prevIdx = i
		}
		if s == nextNorm {
			nextIdx = i
		}
	}
	if prevIdx < 0 || nextIdx < 0 || prevIdx == nextIdx {
		return TabFade
	}
	if nextIdx > prevIdx {
		return TabNext
	}
	return TabPrev
}

// TabPanelClass returns the shared .cf-tab-panel CSS class list for a tab
// panel entering from prev to next in the given tab order.
func TabPanelClass(order []string, prev, next string) string {
	switch TabTransitionDirection(order, prev, next) {
	case TabNext:
		return "cf-tab-panel is-enter-next"
	case TabPrev:
		return "cf-tab-panel is-enter-prev"
	default:
		return "cf-tab-panel is-enter-fade"
	}
}
