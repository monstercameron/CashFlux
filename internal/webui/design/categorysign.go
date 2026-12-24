// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"maps"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/widgets/glyph"
)

// categoryPic is one category glyph: either a reused picture from signs.go/choicesigns.go (keeping
// its existing hover movement under reduced motion) or a static 24x24 line path matching iconStyle.
type categoryPic struct {
	picture *picture
	path    Icon
}

// CategorySign draws the glyph for a category name on the 24x24 grid in the style of signs.go.
// It is hidden from screen readers because the category name stands beside it. Unknown names draw
// the "other" glyph.
func CategorySign(ctx context.Context, name string) h.Node {
	pic, ok := categorySigns[name]
	if !ok {
		name, pic = "other", categorySigns["other"]
	}
	if pic.picture != nil {
		return h.Span(choiceSignStyle.Sheet(), h.Data("category-sign", name), h.Aria("hidden", "true"),
			pic.picture.draw(glyph.AnimSpecial, glyph.OnHover))
	}
	return h.Svg(iconStyle.Sheet(), h.Data("category-sign", name), h.Data("inline", ""),
		h.Attr("viewBox", "0 0 24 24"), h.Aria("hidden", "true"), h.Attr("focusable", "false"),
		h.Path(h.Attr("d", string(pic.path))))
}

// signBefore draws the glyph of a category before a name on the same line, and nothing without one.
func signBefore(ctx context.Context, sign rx.Getter[string]) h.Node {
	return h.Key(sign, func(ctx context.Context, name string) h.Node {
		if name == "" {
			return h.Fragment()
		}
		return h.Span(signBeforeStyle.Sheet(), CategorySign(ctx, name))
	})
}

func factSign(ctx context.Context, fact rx.Getter[Fact]) h.Node {
	return signBefore(ctx, func(t *rx.Track) string { return fact(t).Sign })
}

var signBeforeStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: inline-flex; vertical-align: text-bottom; margin-inline-end: var(--fw-space-xs); color: var(--fw-muted)"))
}}

// CategoryIcon returns the 24x24 SVG path for a category glyph name, falling back to "other".
func CategoryIcon(name string) Icon {
	pic, ok := categorySigns[name]
	if !ok {
		pic = categorySigns["other"]
	}
	if pic.path != "" {
		return pic.path
	}
	if pic.picture != nil {
		var joined string
		for _, part := range pic.picture.parts {
			joined += part.path
		}
		return Icon(joined)
	}
	return ""
}

// HasCategorySign reports whether name has its own glyph drawing.
func HasCategorySign(name string) bool {
	_, ok := categorySigns[name]
	return ok
}

// CategorySignNames returns the sorted list of glyph names that have drawings.
func CategorySignNames() []string {
	return slices.Sorted(maps.Keys(categorySigns))
}
