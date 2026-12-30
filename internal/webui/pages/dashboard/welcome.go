// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Start is what Home needs from elsewhere for somebody who has nothing in it yet.
type Start interface {
	// Example is Home as the example household has it. The open household is not touched.
	Example(ctx context.Context) (dashboard.Page, error)
	// OpenExample puts the example into an empty household. It is refused in any other, so the example
	// never mixes with what somebody has entered.
	OpenExample(ctx context.Context) (kernel.Receipt, error)
	// IsExample reports whether the open household is the example.
	IsExample(ctx context.Context) (bool, error)
	// Kept reports whether what people enter is still there after the page was closed.
	Kept() bool
}

// invitation is the first sentence of an empty Home.
func invitation() *design.Opening {
	return &design.Opening{Answer: []design.Sentence{design.Say("web.dashboard.empty.answer")}}
}

// welcome is the first view of a new person: the two ways in, what they lead to, and the first steps.
// Somebody who may only look reads what will be here.
func (p *home) welcome(context.Context) h.Node {
	return h.Key(design.Field(p.data, func(s sheet) bool { return s.CanEdit }), func(ctx context.Context, canEdit bool) h.Node {
		if !canEdit {
			return widgets.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.dashboard.empty.title"), Text: kit.Msg("web.dashboard.empty.text"), HeadingLevel: 2})
		}
		if p.others.Start == nil {
			return h.Fragment(p.waysIn(ctx), h.If(p.starting, p.setup))
		}
		return h.Fragment(p.waysIn(ctx), h.IfElse(p.starting, func(ctx context.Context) h.Node {
			return design.Beside(ctx, p.example, p.setup)
		}, p.example))
	})
}

func (p *home) starting(t *rx.Track) bool { s, _ := p.data.Get(t); return s.starting() }

// waysIn are the two buttons, and what somebody wants to know before pressing one.
func (p *home) waysIn(ctx context.Context) h.Node {
	buttons := []func(context.Context) h.Node{func(ctx context.Context) h.Node {
		return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "first"}, Label: kit.Msg("web.dashboard.empty.start"), Href: setupPage})
	}}
	known := "web.dashboard.empty.data"
	if start := p.others.Start; start != nil {
		buttons = append(buttons, func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: "example"}, Label: kit.Msg("web.dashboard.empty.example"), Variant: kit.Outline, Busy: p.do.IsBusy,
				OnClick: func() { p.do.Run(design.RunOpts{Done: kit.Msg("web.dashboard.done.example"), Do: start.OpenExample}) },
			})
		})
		if start.Kept() {
			known = "web.dashboard.empty.data.kept"
		}
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Row: true, FillNarrow: true, Gap: widgets.GapSM, Items: buttons})
		},
		func(ctx context.Context) h.Node { return h.P(ds.Muted, kit.Msg(known).Node(ctx)) },
	}})
}

// exampleLines is how many lines of waiting are as high as the example, on a phone and on a wide window.
const exampleLines = 27

// example is what Home says and draws for the example household, by the same parts as for one's own.
func (p *home) example(ctx context.Context) h.Node {
	data := design.Read(ctx, func(ctx context.Context) (sheet, error) {
		page, err := p.others.Start.Example(ctx)
		return sheet{Page: page}, err
	})
	return widgets.Panel(ctx, widgets.PanelOpts{
		Title: kit.Msg("web.dashboard.example"), Subtitle: kit.Msg("web.dashboard.example.mark"), HeadingLevel: 2,
		Body: func(ctx context.Context) h.Node {
			return design.Load(ctx, design.LoadOpts[sheet]{Data: data, Lines: exampleLines, View: func(ctx context.Context, page rx.Getter[sheet]) h.Node {
				return design.Showpiece(ctx, design.ShowpieceOpts{
					ID: "example", Quiet: true, Title: kit.Lit(answer(ctx, page(rx.Untracked()))[0].String(ctx)),
					Note:    rx.Const([]design.Sentence{design.Say("web.dashboard.example.note")}),
					Picture: design.LinePicture(cashLine(ctx, page)),
				})
			}})
		},
	})
}

// exampleOpen says that the figures are nobody's, for as long as the example is the open household,
// and leads to where it is removed.
func (p *home) exampleOpen(ctx context.Context, page rx.Getter[sheet]) h.Node {
	if p.others.Start == nil {
		return h.Fragment()
	}
	return h.If(func(t *rx.Track) bool { return page(t).example }, func(ctx context.Context) h.Node {
		o := widgets.AlertOpts{Tone: widgets.ToneInfo, Text: kit.Msg("web.dashboard.example.open")}
		if page(rx.Untracked()).CanEdit {
			o.Actions = []widgets.Action{{ID: "own", Label: kit.Msg("web.dashboard.example.own"), Variant: kit.Secondary, Href: setupPage}}
		}
		return design.Notice(ctx, o)
	})
}
