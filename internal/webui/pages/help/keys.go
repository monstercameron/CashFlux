// SPDX-License-Identifier: MIT

package help

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// shortcuts are the keys that work in some places. The ones that mean the same everywhere are
// design.Shortcuts. does names the message.
var shortcuts = []struct {
	where string
	keys  []shortcut
}{
	{"list", []shortcut{{"move", []string{"\u2191", "\u2193"}}, {"open", []string{"Enter"}}, {"fold", []string{"\u2190", "\u2192"}}}},
	{"menu", []shortcut{{"movePin", []string{"Alt+\u2191", "Alt+\u2193"}}}},
	{"choose", []shortcut{{"select", []string{"Space"}}, {"several", []string{"Shift+\u2191", "Shift+\u2193"}}}},
	{"month", []shortcut{{"before", []string{"["}}, {"after", []string{"]"}}}},
	{"transactions", []shortcut{{"category", []string{"c"}}, {"edit", []string{"e"}}, {"right", []string{"r"}}}},
	{"duplicates", []shortcut{{"merge", []string{"M"}}, {"keep", []string{"K"}}, {"later", []string{"S"}}}},
}

type shortcut struct {
	does string
	keys []string
}

// spoken are the names of the signs that say nothing to a screen reader.
var spoken = map[string]string{
	"/": "slash", "?": "question", "Esc": "escape", "[": "before", "]": "after", "\u2191": "up", "\u2193": "down", "\u2190": "left",
	"\u2192": "right", "Shift+\u2191": "shiftUp", "Shift+\u2193": "shiftDown", "Alt+\u2191": "altUp", "Alt+\u2193": "altDown",
}

// caps are the keys with a word on them that is another one on the keyboards of other countries: "Espacio".
var caps = map[string]string{"Space": "space", "Shift": "shift"}

// asPrinted returns the sign with the words that are on the keys where the language of the page is spoken.
func asPrinted(ctx context.Context, sign string) string {
	parts := strings.Split(sign, "+")
	for i, part := range parts {
		if name := caps[part]; name != "" {
			parts[i] = i18n.T(ctx, "web.help.cap."+name)
		}
	}
	return strings.Join(parts, "+")
}

// keys lists the shortcuts, a panel for each place where they work, with headings of the given level.
func keys(level int) []func(context.Context) h.Node {
	var everywhere []widgets.Description
	for _, shortcut := range design.Shortcuts() {
		keys := []string{shortcut.Keys}
		if shortcut.Keys == design.KeyToast {
			keys = []string{design.KeyToast, design.KeyToastAlt}
		}
		everywhere = append(everywhere, widgets.Description{Term: shortcut.Does, Content: drawn(keys...)})
	}
	groups := []func(context.Context) h.Node{keyGroup("page", level, everywhere)}
	for _, group := range shortcuts {
		items := make([]widgets.Description, len(group.keys))
		for i, shortcut := range group.keys {
			items[i] = widgets.Description{Term: kit.Msg("web.help.key." + shortcut.does), Content: drawn(shortcut.keys...)}
		}
		groups = append(groups, keyGroup(group.where, level, items))
	}
	return groups
}

func keyGroup(where string, level int, items []widgets.Description) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		return design.Panel(ctx, widgets.PanelOpts{Title: kit.Msg("web.help.keys." + where), HeadingLevel: level, Body: func(ctx context.Context) h.Node {
			return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: items})
		}})
	}
}

func drawn(signs ...string) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		signsDrawn := make([]func(context.Context) h.Node, len(signs))
		for i, sign := range signs {
			o := kit.KbdOpts{Keys: asPrinted(ctx, sign)}
			if name := spoken[sign]; name != "" {
				o.Label = kit.Msg("web.help.name." + name)
			}
			signsDrawn[i] = func(ctx context.Context) h.Node { return kit.Kbd(ctx, o) }
		}
		return widgets.Stack(ctx, widgets.StackOpts{Row: true, Gap: widgets.GapXS, Items: signsDrawn})
	}
}
