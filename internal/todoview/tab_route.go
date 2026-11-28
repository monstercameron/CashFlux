// SPDX-License-Identifier: MIT

package todoview

import "strings"

// Canonical To-do tab identifiers used in bookmarkable URLs (/todo/<tab>) and
// shared display-view state.
const (
	TabList     = "list"
	TabBoard    = "board"
	TabCalendar = "calendar"
)

// TabOrder defines the left-to-right order of To-do tabs for directional
// TabPanel slide transitions.
var TabOrder = []string{TabList, TabBoard, TabCalendar}

// NormalizeTodoTab maps any URL segment or view string to a canonical To-do
// tab identifier, defaulting to TabList.
func NormalizeTodoTab(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case TabBoard:
		return TabBoard
	case TabCalendar:
		return TabCalendar
	default:
		return TabList
	}
}

// TodoTabPath returns the canonical bookmarkable route path for a To-do tab.
func TodoTabPath(tab string) string {
	return "/todo/" + NormalizeTodoTab(tab)
}

// ParseTodoTabPath extracts the active To-do tab from a logical application
// path. hasExplicitTab is true only when the URL carries a canonical
// "/todo/<tab>" segment ("list", "board", or "calendar").
func ParseTodoTabPath(logicalPath string) (tab string, hasExplicitTab bool) {
	p := strings.TrimSpace(logicalPath)
	if idx := strings.IndexAny(p, "?#"); idx >= 0 {
		p = p[:idx]
	}
	lower := strings.ToLower(strings.TrimRight(p, "/"))
	if lower == "" || lower == "/todo" {
		return TabList, false
	}
	const prefix = "/todo/"
	if !strings.HasPrefix(lower, prefix) {
		return TabList, false
	}
	seg := strings.TrimSpace(lower[len(prefix):])
	if slash := strings.IndexByte(seg, '/'); slash >= 0 {
		seg = seg[:slash]
	}
	switch seg {
	case TabList, TabBoard, TabCalendar:
		return seg, true
	default:
		return TabList, false
	}
}

// IsTodoPath reports whether logicalPath points at the To-do hub or one of its
// tab sub-routes.
func IsTodoPath(logicalPath string) bool {
	p := strings.TrimSpace(logicalPath)
	if idx := strings.IndexAny(p, "?#"); idx >= 0 {
		p = p[:idx]
	}
	lower := strings.ToLower(strings.TrimRight(p, "/"))
	return lower == "/todo" || strings.HasPrefix(lower, "/todo/")
}

// DefaultTodoTabRedirect builds a mount effect that canonicalizes bare "/todo"
// or unknown "/todo/<unknown>" sub-routes to "/todo/list" without overriding a
// newer navigation.
func DefaultTodoTabRedirect(currentPath func() string, navigate func(string)) func() func() {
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
		case "/todo":
			navigate(TodoTabPath(TabList))
		default:
			if strings.HasPrefix(trimmed, "/todo/") {
				tab, explicit := ParseTodoTabPath(trimmed)
				if !explicit {
					navigate(TodoTabPath(tab))
				}
			}
		}
		return nil
	}
}
