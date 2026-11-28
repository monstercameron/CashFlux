// SPDX-License-Identifier: MIT

package notificationview

import "strings"

// Canonical Notifications tab identifiers stored in view state.
//
// ViewNeeds keeps the legacy "live" state token so existing callers, atoms,
// and tests continue to work without migration, while URLs use the plain-
// English "/notifications/needs" slug.
const (
	ViewNeeds    = "live"
	ViewWatching = "watching"
	ViewHistory  = "history"
)

// TabOrder defines the left-to-right visual order of the Notifications tabs
// for directional TabPanel slide transitions.
var TabOrder = []string{ViewNeeds, ViewWatching, ViewHistory}

// NormalizeNotifyTab maps any URL slug or view token ("needs", "live",
// "watching", "history") to its canonical internal view identifier, defaulting
// to ViewNeeds ("live").
func NormalizeNotifyTab(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ViewWatching:
		return ViewWatching
	case ViewHistory:
		return ViewHistory
	default:
		return ViewNeeds
	}
}

// NotifyTabSlug returns the human-friendly URL segment for a Notifications tab.
func NotifyTabSlug(tab string) string {
	switch NormalizeNotifyTab(tab) {
	case ViewWatching:
		return "watching"
	case ViewHistory:
		return "history"
	default:
		return "needs"
	}
}

// NotifyTabPath returns the canonical bookmarkable route path for a tab.
func NotifyTabPath(tab string) string {
	return "/notifications/" + NotifyTabSlug(tab)
}

// ParseNotifyTabPath extracts the active Notifications tab from a logical
// application path. hasExplicitTab is true only when the URL carries a
// canonical "/notifications/<slug>" segment ("needs", "watching", or "history").
func ParseNotifyTabPath(logicalPath string) (tab string, hasExplicitTab bool) {
	p := strings.TrimSpace(logicalPath)
	if idx := strings.IndexAny(p, "?#"); idx >= 0 {
		p = p[:idx]
	}
	p = strings.TrimRight(p, "/")
	lower := strings.ToLower(p)
	if lower == "" || lower == "/notifications" {
		return ViewNeeds, false
	}
	const prefix = "/notifications/"
	if !strings.HasPrefix(lower, prefix) {
		return ViewNeeds, false
	}
	seg := strings.TrimSpace(lower[len(prefix):])
	if slash := strings.IndexByte(seg, '/'); slash >= 0 {
		seg = seg[:slash]
	}
	switch seg {
	case "needs":
		return ViewNeeds, true
	case ViewWatching:
		return ViewWatching, true
	case ViewHistory:
		return ViewHistory, true
	case "live":
		return ViewNeeds, false
	default:
		return ViewNeeds, false
	}
}

// IsNotificationsPath reports whether logicalPath points at the Notifications
// hub or one of its tab sub-routes.
func IsNotificationsPath(logicalPath string) bool {
	p := strings.TrimSpace(logicalPath)
	if idx := strings.IndexAny(p, "?#"); idx >= 0 {
		p = p[:idx]
	}
	lower := strings.ToLower(strings.TrimRight(p, "/"))
	return lower == "/notifications" || strings.HasPrefix(lower, "/notifications/")
}

// DefaultNotifyTabRedirect builds a mount effect that canonicalizes bare
// "/notifications", legacy "/notifications/live", or unknown sub-routes to
// their bookmarkable "/notifications/<slug>" URL without overriding a newer
// navigation.
func DefaultNotifyTabRedirect(currentPath func() string, navigate func(string)) func() func() {
	return func() func() {
		if currentPath == nil || navigate == nil {
			return nil
		}
		path := strings.TrimSpace(currentPath())
		if idx := strings.IndexAny(path, "?#"); idx >= 0 {
			path = path[:idx]
		}
		trimmed := strings.ToLower(strings.TrimRight(path, "/"))
		switch trimmed {
		case "/notifications", "/notifications/live":
			navigate(NotifyTabPath(ViewNeeds))
		default:
			if strings.HasPrefix(trimmed, "/notifications/") {
				tab, explicit := ParseNotifyTabPath(trimmed)
				if !explicit {
					navigate(NotifyTabPath(tab))
				}
			}
		}
		return nil
	}
}
