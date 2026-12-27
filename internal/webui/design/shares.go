// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// Share is one part of a row's bar, such as a subcategory. Percent is of the whole list and not of
// the row, so that the bars of two rows can be compared. Color is the one a person gave the record,
// as it is stored; without one the part is in ink.
type Share struct {
	Name    string
	Percent int
	Color   string
}

var (
	// What is longer than the whole ends at the end of the bar.
	sharesStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; gap: var(--fw-border-width); overflow: hidden"))
	}}
	shareStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: none; width: var(--c-share); background: var(--c-share-color)"))
	}}
)

// storedColor is a color as the color field stores it. Records from a file may hold anything.
var storedColor = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

func (s Share) ink() string {
	if storedColor.MatchString(s.Color) {
		return s.Color
	}
	return "var(--fw-border-strong)"
}

// shareBar draws the shares of a row. It is drawn again when one of them or the language changes.
func shareBar(ctx context.Context, item rx.Read[Row]) h.Node {
	language := i18n.Locale(ctx)
	return h.Key(func(t *rx.Track) string { return language(t) + fmt.Sprint(item.Get(t).Shares) }, func(ctx context.Context, _ string) h.Node {
		var names []string
		bar := []h.Item{meterStyle.Sheet(), sharesStyle.Sheet(), h.Role("img")}
		for _, share := range item.Peek().Shares {
			name := i18n.T(ctx, "web.row.share", i18n.Str("name", share.Name), i18n.Int("percent", share.Percent))
			names = append(names, name)
			bar = append(bar, h.Span(shareStyle.Sheet(), h.Attr("title", name),
				css.BindPercent("--c-share", rx.Const(float64(barPercent(share.Percent)))), css.BindProp("--c-share-color", rx.Const(share.ink()))))
		}
		return h.Div(append(bar, h.Aria("label", strings.Join(names, ", ")))...)
	})
}
