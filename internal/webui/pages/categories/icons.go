// SPDX-License-Identifier: MIT

package categories

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// aiSettings is where the AI service key and limit live.
const aiSettings = "/settings?view=ai"

// iconsDrawer lets the person review what is sent to Smart+, then accept all or some proposed glyphs
// in one commit with one undo.
func (p *page) iconsDrawer(ctx context.Context) h.Node {
	offer := design.ReadBy(ctx, rx.Const(true), func(ctx context.Context, _ bool) (categories.Offer, error) {
		return p.area.OfferIcons(ctx, nil)
	})
	proposals := rx.NewEqual[[]categories.IconProposal](nil, slices.Equal)
	asked := rx.New(false)
	busy := rx.New(false)
	wrong := rx.New("")
	ticked := rx.NewEqual[[]string](nil, slices.Equal)

	return design.Load(ctx, design.LoadOpts[categories.Offer]{
		Data: offer, Lines: 6,
		View: func(ctx context.Context, now rx.Getter[categories.Offer]) h.Node {
			return h.IfElse(asked.Get,
				func(ctx context.Context) h.Node {
					return p.iconsReview(ctx, proposals, ticked)
				},
				func(ctx context.Context) h.Node {
					return design.Anew(ctx, now, nil, func(ctx context.Context, o categories.Offer) h.Node {
						return p.iconsOffer(ctx, o, offer.Reload, busy, wrong, asked, proposals, ticked)
					})
				})
		},
	})
}

func (p *page) iconsOffer(ctx context.Context, o categories.Offer, reload func(), busy *rx.Signal[bool], wrong *rx.Signal[string], asked *rx.Signal[bool], proposals *rx.Signal[[]categories.IconProposal], ticked *rx.Signal[[]string]) h.Node {
	if o.Lines == 0 {
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return h.P(ds.Prose, kit.Msg("web.categories.icons.empty").Node(ctx))
			},
			func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.categories.icons.cancel"), Variant: kit.Ghost, OnClick: p.close})
			},
		}})
	}
	send := func() {
		if busy.Peek() {
			return
		}
		busy.Set(true)
		wrong.Set("")
		app.Go(ctx, func(ctx context.Context) {
			got, err := p.area.ProposeIcons(ctx, nil, o.Agreed)
			busy.Set(false)
			if err != nil {
				wrong.Set(design.Use(ctx).Problem(err))
				reload()
				return
			}
			ids := make([]string, len(got))
			for i, prop := range got {
				ids[i] = prop.ID
			}
			proposals.Set(got)
			ticked.Set(ids)
			asked.Set(true)
		})
	}
	items := []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return h.P(ds.Prose, design.SayCount("web.categories.icons.why", o.Lines).Nodes(ctx))
		},
	}
	if o.Blocked == "" {
		items = append(items, iconsSent(o)...)
	}
	items = append(items, func(context.Context) h.Node { return iconsWrong(wrong) }, func(ctx context.Context) h.Node {
		return p.iconsOfferButtons(ctx, o, busy, send)
	})
	return widgets.Stack(ctx, widgets.StackOpts{Items: items})
}

// iconsSent says who gets what, and what it costs. Nothing is sent before a person has seen it.
func iconsSent(o categories.Offer) []func(context.Context) h.Node {
	return []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			cost := i18n.T(ctx, "web.categories.icons.costUnknown")
			if o.Cost != nil {
				cost = i18n.T(ctx, "web.categories.icons.about", i18n.Str("amount", design.AmountText(*o.Cost)))
			}
			what := i18n.Plural(ctx, "web.categories.icons.lines", float64(o.Lines), design.Count("count", o.Lines))
			if len(o.Names) == 1 {
				what = i18n.T(ctx, "web.categories.icons.name", i18n.Str("name", o.Names[0]))
			}
			return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: []widgets.Description{
				{Term: kit.Msg("web.categories.icons.to"), Value: kit.Msg("web.categories.icons.through."+string(o.Through), i18n.Str("service", o.Service))},
				{Term: kit.Msg("web.categories.icons.what"), Value: kit.Lit(what)},
				{Term: kit.Msg("web.categories.icons.cost"), Value: kit.Lit(cost)},
			}})
		},
		func(ctx context.Context) h.Node {
			return h.P(ds.Prose, kit.Msg("web.categories.icons.care").Node(ctx))
		},
	}
}

// iconsWrong says why the last try failed.
func iconsWrong(wrong *rx.Signal[string]) h.Node {
	return h.If(func(t *rx.Track) bool { return wrong.Get(t) != "" }, func(ctx context.Context) h.Node {
		return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneDanger, Text: kit.Fn(wrong.Get)})
	})
}

func (p *page) iconsOfferButtons(ctx context.Context, o categories.Offer, busy *rx.Signal[bool], send func()) h.Node {
	var buttons []func(context.Context) h.Node
	switch o.Blocked {
	case "":
		buttons = append(buttons, func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "send-icons"}, Label: kit.Msg("web.categories.icons.send"), Busy: busy.Get, OnClick: send})
		})
	case categories.BlockedKey:
		buttons = append(buttons, iconsBlocked(o), func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "key"}, Label: kit.Msg("web.categories.icons.addKey"), Href: aiSettings})
		})
	case categories.BlockedOffline:
		buttons = append(buttons, iconsBlocked(o))
	default:
		buttons = append(buttons, iconsBlocked(o), func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "setup"}, Label: kit.Msg("web.categories.icons.settings"), Href: aiSettings})
		})
	}
	buttons = append(buttons, func(ctx context.Context) h.Node {
		return design.Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.categories.icons.cancel"), Variant: kit.Ghost, OnClick: p.close})
	})
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: buttons})
}

func iconsBlocked(o categories.Offer) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Text: kit.Msg("web.categories.icons.blocked." + string(o.Blocked))})
	}
}

func (p *page) iconsReview(ctx context.Context, proposals *rx.Signal[[]categories.IconProposal], ticked *rx.Signal[[]string]) h.Node {
	list := proposals.Peek()
	if len(list) == 0 {
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return h.P(ds.Prose, kit.Msg("web.categories.icons.proposals.none").Node(ctx))
			},
			func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.categories.icons.cancel"), Variant: kit.Ghost, OnClick: p.close})
			},
		}})
	}
	toggle := func(id string, on bool) {
		cur := slices.DeleteFunc(slices.Clone(ticked.Peek()), func(x string) bool { return x == id })
		if on {
			cur = append(cur, id)
		}
		ticked.Set(cur)
	}
	apply := func() {
		chosen := ticked.Peek()
		var batch []categories.IconChoice
		for _, prop := range list {
			if slices.Contains(chosen, prop.ID) {
				batch = append(batch, categories.IconChoice{ID: prop.ID, Stamp: prop.Stamp, Icon: prop.NewIcon})
			}
		}
		if len(batch) == 0 {
			return
		}
		p.do.Run(design.RunOpts{
			Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetIcons(ctx, batch) },
			Done: kit.Msg("web.categories.did.icons"),
			Then: func(kernel.Receipt) { p.close() },
		})
	}
	rows := make([]func(context.Context) h.Node, 0, len(list))
	for _, prop := range list {
		rows = append(rows, p.iconProposalRow(ctx, prop, ticked, toggle))
	}
	useLabel := kit.Fn(func(t *rx.Track) string {
		n := len(ticked.Get(t))
		return i18n.Plural(ctx, "web.categories.icons.use", float64(n), design.Count("count", n))
	})
	return widgets.Stack(ctx, widgets.StackOpts{Items: append(append([]func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return h.P(ds.Prose, kit.Msg("web.categories.icons.proposals.intro").Node(ctx))
		},
	}, rows...), func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{
						ID:       "use-icons",
						Disabled: func(t *rx.Track) bool { return len(ticked.Get(t)) == 0 },
					},
					Label:   useLabel,
					OnClick: apply,
				})
			},
			func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.categories.icons.cancel"), Variant: kit.Ghost, OnClick: p.close})
			},
		}})
	})})
}

func (p *page) iconProposalRow(ctx context.Context, item categories.IconProposal, ticked *rx.Signal[[]string], toggle func(string, bool)) func(context.Context) h.Node {
	label := i18n.T(ctx, "web.categories.icons.proposals.change",
		i18n.Str("name", item.Name),
		i18n.Str("old", glyphLabel(ctx, item.OldIcon)),
		i18n.Str("new", glyphLabel(ctx, item.NewIcon)))
	return func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Row: true, AlignItems: widgets.AlignItemsCenter, Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				checked := rx.New(slices.Contains(ticked.Peek(), item.ID))
				rx.WatchSync(ctx, func(t *rx.Track) { checked.Set(slices.Contains(ticked.Get(t), item.ID)) })
				return kit.Checkbox(ctx, kit.CheckboxOpts{
					Common:   kit.Common{AriaLabel: kit.Lit(label)},
					Checked:  checked,
					Label:    kit.Lit(item.Name),
					OnChange: func(on bool) { toggle(item.ID, on) },
				})
			},
			func(ctx context.Context) h.Node {
				return design.GlyphProposalBadge(ctx, item.OldIcon, item.NewIcon)
			},
		}})
	}
}

func glyphLabel(ctx context.Context, name string) string {
	return i18n.T(ctx, "web.categories.glyph."+name)
}
