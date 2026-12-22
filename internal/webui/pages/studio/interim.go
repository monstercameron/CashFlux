// SPDX-License-Identifier: MIT

package studio

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// This file stands in for parts of the design package that are on their way: design.Record,
// design.Section, design.Wording and design.SearchKey. They have the same names and fields, so that
// they can take its place without a change elsewhere.

const searchKey = "q"

type section struct {
	Title kit.Text
	Body  func(context.Context) h.Node
}

type recordOpts struct {
	Answer   rx.Getter[[]design.Sentence]
	Main     *widgets.Action
	Actions  []widgets.Action
	Sections []section
	Close    func()
}

func record(ctx context.Context, o recordOpts) h.Node {
	var parts []func(context.Context) h.Node
	if o.Answer != nil {
		parts = append(parts, func(ctx context.Context) h.Node {
			return h.P(ds.Prose, h.Aria("live", "polite"), h.Text(func(t *rx.Track) string {
				text := ""
				for _, sentence := range o.Answer(t) {
					text += sentence.String(ctx) + " "
				}
				return text
			}))
		})
	}
	actions := o.Actions
	if o.Main != nil {
		actions = append([]widgets.Action{*o.Main}, actions...)
	}
	if len(actions) > 0 {
		parts = append(parts, func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Row: true, Gap: widgets.GapSM, Wrap: true, Items: buttons(actions, o.Main != nil)})
		})
	}
	for _, one := range o.Sections {
		parts = append(parts, func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node { return h.H3(one.Title.Node(ctx)) }, one.Body,
			}})
		})
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: parts})
}

func buttons(actions []widgets.Action, first bool) []func(context.Context) h.Node {
	out := make([]func(context.Context) h.Node, len(actions))
	for i, action := range actions {
		variant := kit.Outline
		if first && i == 0 {
			variant = kit.Primary
		}
		out[i] = func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: action.ID}, Label: action.Label, Href: action.Href, OnClick: action.OnClick, Variant: variant})
		}
	}
	return out
}

func wording(ctx context.Context, code string, args ...any) string {
	return design.Use(ctx).Notices([]kernel.Notice{{Code: code, Args: args}})
}
