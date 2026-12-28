// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// mostNeeds is how many things that do not work stand above the views. The list of tiles leads to
// them, and says itself what is wrong with the others.
const mostNeeds = 3

// needsOf is what no longer works and concerns the view: everything for the tiles, which come first,
// and only figures for the figures. A damaged tile can only be deleted, so whoever may only look is not
// asked to do anything about it.
func needsOf(made studio.Page, view string) []studio.Trouble {
	switch view {
	case tilesView:
		if !made.CanEdit {
			return slices.DeleteFunc(slices.Clone(made.Troubles), func(trouble studio.Trouble) bool { return isDamaged(&trouble) })
		}
		return made.Troubles
	case figuresView:
		return slices.DeleteFunc(slices.Clone(made.Troubles), func(trouble studio.Trouble) bool { return !trouble.Figure })
	}
	return nil
}

// needID is where on the page it says what is wrong.
func needID(id string) string { return "need-" + id }

// opening says what can be made in the view, and how much there is already. When something no longer
// works, that comes first. What can be made is said before the tiles are read, so that nothing moves then.
func (p *page) opening(ctx context.Context, t *rx.Track) *design.Opening {
	made, read := p.tiles.Get(t)
	view := p.at(t).view
	wrong := needsOf(made, view)
	out := &design.Opening{Answer: []design.Sentence{design.Say("web.studio.answer.can." + view)}}
	if len(wrong) > 0 {
		out.Answer = []design.Sentence{design.SayCount("web.studio.answer.wrong", len(wrong))}
	}
	if view == workflowsView {
		return p.flowOpening(ctx, t)
	}
	for _, trouble := range wrong[:min(len(wrong), mostNeeds)] {
		out.Attention = append(out.Attention, p.need(ctx, trouble, made.CanEdit))
	}
	switch view {
	case tilesView:
		out.Pending, out.Notes = !read && p.tiles.Err(t) == nil, 1
		out.Answer = append(out.Answer, tilesAnswer(made)...)
	case figuresView:
		out.Answer = append(out.Answer, design.Say("web.studio.answer.counts"))
		if made.OwnFigures > 0 {
			out.Answer = append(out.Answer, design.SayCount("web.studio.answer.figures", made.OwnFigures))
		}
	case pagesView:
		if p.own != nil {
			res, ok := p.own.Get(t)
			if !ok || !res.loaded {
				if p.own.Err(t) == nil {
					out.Pending = true
				}
			} else if len(res.list.Pages) > 0 {
				out.Answer = append(out.Answer, design.SayCount("web.studio.answer.pages", len(res.list.Pages)))
			}
		}
	}
	return out
}

func tilesAnswer(made studio.Page) []design.Sentence {
	count := len(made.Tiles)
	switch made.Used {
	case 0:
		if count == 0 {
			return nil
		}
		return []design.Sentence{design.SayCount("web.studio.answer.tiles", count), design.SayCount("web.studio.answer.unused", count)}
	case count:
		return []design.Sentence{design.SayCount("web.studio.answer.allUsed", count)}
	}
	return []design.Sentence{design.SayCount("web.studio.answer.tiles", count), design.SayCount("web.studio.answer.used", made.Used)}
}

// need is a tile or figure that does not work, with the way to mend it.
func (p *page) need(ctx context.Context, trouble studio.Trouble, canEdit bool) design.Attention {
	out := design.Attention{ID: needID(trouble.ID), Tone: design.Watch, Text: troubleText(ctx, trouble)}
	switch {
	case isDamaged(&trouble):
		if canEdit {
			out.Action = widgets.Action{ID: "delete-" + trouble.ID, Label: kit.Msg("web.studio.delete"), OnClick: func() { p.removeTile(trouble.ID) }}
			out.ActionLabel = kit.Msg("web.studio.for", i18n.Str("act", i18n.T(ctx, "web.studio.delete")), i18n.Str("name", trouble.Title))
		}
	case trouble.Kind == studio.NoRate && canEdit:
		out.Action = widgets.Action{ID: "rate-" + trouble.ID, Label: kit.Msg("web.studio.act.rate"), Href: "/settings?view=currencies"}
		out.ActionLabel = kit.Msg("web.studio.for", i18n.Str("act", i18n.T(ctx, "web.studio.act.rate")), i18n.Str("name", trouble.Title))
	case !canEdit:
		href := mend(trouble)
		if trouble.Figure {
			href = showFigure(trouble.ID).href() // its form is refused to somebody who may only look
		}
		out.Action = widgets.Action{ID: "look-" + trouble.ID, Label: kit.Msg("web.studio.act.look"), Href: href}
		out.ActionLabel = kit.Msg("web.studio.for", i18n.Str("act", i18n.T(ctx, "web.studio.act.look")), i18n.Str("name", trouble.Title))
	default:
		out.Action = widgets.Action{ID: "fix-edit-" + trouble.ID, Label: kit.Msg("web.studio.act.edit"), Href: mend(trouble)}
		out.ActionLabel = kit.Msg("web.studio.for", i18n.Str("act", i18n.T(ctx, "web.studio.act.edit")), i18n.Str("name", trouble.Title))
	}
	return out
}

// isDamaged reports a tile whose record cannot be read. It has no kind and no form, and all that can be
// done is to delete it.
func isDamaged(trouble *studio.Trouble) bool { return trouble != nil && trouble.Kind == studio.Damaged }

func mend(trouble studio.Trouble) string {
	if trouble.Figure {
		return address{view: figuresView, edit: trouble.ID}.href()
	}
	return changeTile(trouble.ID).href()
}

// troubleText names what does not work and why.
func troubleText(ctx context.Context, trouble studio.Trouble) design.Sentence {
	name := design.Word("name", trouble.Title)
	switch trouble.Kind {
	case studio.GoneFigure:
		return design.Say("web.studio.need.gone", name)
	case studio.GoneRecord:
		return design.Say("web.studio.need.record", name)
	case studio.Damaged:
		return design.Say("web.studio.need.damaged", name, design.Word("why", problemText(ctx, trouble.Problem)))
	case studio.NoRate:
		return design.Say("web.studio.need.rate", name, design.Word("currencies", strings.Join(trouble.Currencies, i18n.T(ctx, "web.studio.sep"))))
	}
	return design.Say("web.studio.need.formula", name, design.Word("why", problemText(ctx, trouble.Problem)))
}
