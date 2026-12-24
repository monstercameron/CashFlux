// SPDX-License-Identifier: MIT

package design

import (
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// onScreen marks what is of no use on paper, such as a button.
func onScreen() h.Item { return h.Data("screen", "") }

// paperCSS are the styles for printing: the page without the ways to other pages and without its
// buttons, in the light colours whatever the screen shows, because a browser leaves out dark
// backgrounds. A panel stays in one piece where it fits on a sheet.
func paperCSS(theme ds.Config) []css.GlobalRule {
	var light strings.Builder
	tokens := append([]ds.Token{{Name: "--fw-blue", Light: theme.Accent.Light}, {Name: "--fw-signal", Light: theme.Signal.Light}}, theme.Tokens...)
	for _, token := range tokens {
		light.WriteString(token.Name + ": " + token.Light + " !important; ")
	}
	return []css.GlobalRule{
		css.GlobalMedia(css.LayerBase, "print", "nav, header[data-sticky], [data-screen]", css.Decls("display: none !important")),
		css.GlobalMedia(css.LayerBase, "print", "section, li, tr, figure", css.Decls("break-inside: avoid")),
		css.GlobalMedia(css.LayerBase, "print", ":root, [data-theme]", css.Decls(strings.TrimSpace(light.String())+" --fw-bg: transparent !important")),
	}
}
