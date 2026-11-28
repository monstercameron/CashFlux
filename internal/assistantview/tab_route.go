// SPDX-License-Identifier: MIT

package assistantview

import "strings"

// Canonical Assistant tab identifiers used in URLs (/assistant/<tab>) and state.
const (
	TabAsk         = "ask"
	TabInsights    = "insights"
	TabAutomations = "automations"
)

// NormalizeAssistantTab maps any tab slug (including legacy "smart") to a
// canonical Assistant tab identifier, defaulting to TabAsk.
func NormalizeAssistantTab(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case TabInsights:
		return TabInsights
	case TabAutomations, "smart":
		return TabAutomations
	default:
		return TabAsk
	}
}

// AssistantTabPath returns the canonical route path for an Assistant tab.
func AssistantTabPath(tab string) string {
	return "/assistant/" + NormalizeAssistantTab(tab)
}

// ParseAssistantTabPath extracts the active Assistant tab from a logical
// application path. hasExplicitTab is true only when the URL already carries a
// canonical "/assistant/<tab>" segment.
func ParseAssistantTabPath(logicalPath string) (tab string, hasExplicitTab bool) {
	p := strings.TrimSpace(logicalPath)
	if idx := strings.IndexAny(p, "?#"); idx >= 0 {
		p = p[:idx]
	}
	p = strings.TrimRight(p, "/")
	switch strings.ToLower(p) {
	case "/insights":
		return TabInsights, false
	case "/smart":
		return TabAutomations, false
	case "/assistant", "":
		return TabAsk, false
	}
	const prefix = "/assistant/"
	lower := strings.ToLower(p)
	if !strings.HasPrefix(lower, prefix) {
		return TabAsk, false
	}
	seg := strings.TrimSpace(lower[len(prefix):])
	if slash := strings.IndexByte(seg, '/'); slash >= 0 {
		seg = seg[:slash]
	}
	switch seg {
	case TabAsk, TabInsights, TabAutomations:
		return seg, true
	case "smart":
		return TabAutomations, false
	default:
		return TabAsk, false
	}
}

// DefaultAssistantTabRedirect builds a deferred mount effect that canonicalizes
// bare "/assistant", legacy "/insights", "/smart", or "/assistant/smart" URLs
// to their bookmarkable "/assistant/<tab>" URL without overriding a newer
// navigation that happened before the effect ran.
func DefaultAssistantTabRedirect(currentPath func() string, navigate func(string)) func() func() {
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
		case "/assistant":
			navigate(AssistantTabPath(TabAsk))
		case "/insights":
			navigate(AssistantTabPath(TabInsights))
		case "/smart", "/assistant/smart":
			navigate(AssistantTabPath(TabAutomations))
		default:
			if strings.HasPrefix(trimmed, "/assistant/") {
				tab, explicit := ParseAssistantTabPath(trimmed)
				if !explicit {
					navigate(AssistantTabPath(tab))
				}
			}
		}
		return nil
	}
}
