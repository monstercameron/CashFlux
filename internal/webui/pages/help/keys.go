// SPDX-License-Identifier: MIT

package help

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// shortcut is what a key does. Its id names the message.
type shortcut struct {
	does string
	keys []key
}

// key is a key as it is drawn, and its name for a screen reader when the sign says nothing.
type key struct{ sign, name string }

var up, down = key{"\u2191", "up"}, key{"\u2193", "down"}

// shortcuts are the keys that work, by where they do.
var shortcuts = []struct {
	where string
	keys  []shortcut
}{
	{"page", []shortcut{{"search", []key{{"/", "slash"}}}, {"new", []key{{"n", ""}}}, {"keys", []key{{"?", "question"}}}, {"close", []key{{"Esc", "escape"}}}}},
	{"list", []shortcut{
		{"move", []key{up, down}}, {"open", []key{{"Enter", ""}}}, {"select", []key{{"Space", ""}}},
		{"several", []key{{"Shift+\u2191", "shiftUp"}, {"Shift+\u2193", "shiftDown"}}},
	}},
	{"month", []shortcut{{"before", []key{{"[", "before"}}}, {"after", []key{{"]", "after"}}}}},
}

// keys lists the shortcuts.
func keys(ctx context.Context) h.Node {
	groups := make([]func(context.Context) h.Node, len(shortcuts))
	for i, group := range shortcuts {
		title := kit.Msg("web.help.keys." + group.where)
		groups[i] = func(ctx context.Context) h.Node {
			items := make([]widgets.Description, len(group.keys))
			for j, shortcut := range group.keys {
				items[j] = widgets.Description{Term: kit.Msg("web.help.key." + shortcut.does), Content: shortcut.draw}
			}
			return widgets.SpecSection(ctx, widgets.SpecSectionOpts{
				Title: title, HeadingLevel: 3, HeadingWidth: widgets.HeadingWidthCompact, RuleStyle: widgets.RuleSubtle, Plain: i == 0,
				Body: func(ctx context.Context) h.Node {
					return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: items})
				},
			})
		}
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: groups})
}

func (s shortcut) draw(ctx context.Context) h.Node {
	drawn := make([]func(context.Context) h.Node, len(s.keys))
	for i, key := range s.keys {
		o := kit.KbdOpts{Keys: key.sign}
		if key.name != "" {
			o.Label = kit.Msg("web.help.name." + key.name)
		}
		drawn[i] = func(ctx context.Context) h.Node { return kit.Kbd(ctx, o) }
	}
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Gap: widgets.GapXS, Items: drawn})
}
