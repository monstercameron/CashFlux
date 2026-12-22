// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// mostNeeds is how many things that do not work stand above the views. The lists mark all of them.
const mostNeeds = 3

// opening says how much has been made of what the view lists, and what no longer works. An empty
// view says it in its middle.
func (p *page) opening(ctx context.Context, t *rx.Track) *design.Opening {
	made, ok := p.tiles.Get(t)
	if !ok {
		return nil
	}
	out := &design.Opening{Answer: tilesAnswer(made)}
	if p.at(t).view == figuresView {
		out.Answer = nil
		if made.OwnFigures > 0 {
			out.Answer = []design.Sentence{design.SayCount("web.studio.answer.figures", made.OwnFigures)}
		}
	}
	for _, trouble := range made.Troubles[:min(len(made.Troubles), mostNeeds)] {
		out.Attention = append(out.Attention, p.need(ctx, trouble, made.CanEdit))
	}
	if len(out.Answer)+len(out.Attention) == 0 {
		return nil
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
	out := design.Attention{ID: "need-" + trouble.ID, Tone: design.Watch, Text: troubleText(ctx, trouble)}
	switch {
	case trouble.Kind == studio.NoRate:
		out.Action = widgets.Action{ID: "rate", Label: kit.Msg("web.studio.act.rate"), Href: "/settings?view=currency"}
	case !canEdit:
		out.Action = widgets.Action{ID: "look", Label: kit.Msg("web.studio.act.look"), Href: mend(trouble)}
	default:
		out.Action = widgets.Action{ID: "edit", Label: kit.Msg("web.studio.act.edit"), Href: mend(trouble)}
	}
	return out
}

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
	case studio.NoRate:
		return design.Say("web.studio.need.rate", name, design.Word("currencies", strings.Join(trouble.Currencies, ", ")))
	}
	return design.Say("web.studio.need.formula", name, design.Word("why", problemText(ctx, trouble.Problem)))
}
