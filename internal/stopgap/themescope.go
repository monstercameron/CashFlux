// SPDX-License-Identifier: MIT

package stopgap

import (
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

var themeScope = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("background: var(--fw-bg); color: var(--fw-fg); font-family: var(--fw-font-body); min-height: var(--fw-size-viewport)"))
}}

// ThemeScope applies a design-system configuration that the user can change while
// the app is running, such as an accent colour from the theme editor. ds.Config
// itself is fixed when the app starts. mode is light, dark or contrast.
//
// Everything inside follows cfg, so put the element that overlays render into
// (widgets.DefaultPortal) inside it as well. cfg must hold checked colours: run
// theme.Theme.Validate on anything a user typed or imported, because a value that
// is not safe CSS panics.
//
// Stands in for monstercameron/GoWebFrameWidgets#190.
func ThemeScope(cfg rx.Getter[ds.Config], mode rx.Getter[string], items ...h.Item) h.Node {
	names := ds.Configurable()
	// A var() resolves where it is declared, so the tokens built from other
	// tokens must be declared again here to follow the change.
	for _, t := range ds.Derived() {
		names = append(names, t.Name)
	}
	out := []h.Item{themeScope.Sheet()}
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, css.BindProp(name, func(t *rx.Track) string { return cfg(t).ValueIn(name, mode(t)) }))
	}
	return h.Div(append(out, items...)...)
}
