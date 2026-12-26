// SPDX-License-Identifier: MIT

package custom

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// opening is the sentence the household wrote for the top of its page. Without one those who may
// write it are led to the form.
func (p *custom) opening(ctx context.Context, page pages.Page) *design.Opening {
	switch page.Opening.State {
	case pages.Ready:
		answer := []design.Sentence{written(page.Opening.Words)}
		if missing := page.Opening.Missing; len(missing) > 0 {
			answer = append(answer, design.Say("web.custom.answer.missing", design.Word("currencies", strings.Join(missing, i18n.T(ctx, "web.custom.sep")))))
		}
		return &design.Opening{Answer: answer}
	case pages.Gone:
		return p.broken(page, "web.custom.answer.gone")
	case pages.Failed:
		return p.broken(page, "web.custom.answer.failed")
	}
	if !page.CanEdit {
		return nil
	}
	return &design.Opening{Links: []widgets.Action{{ID: "write", Label: kit.Msg("web.custom.answer.write"), OnClick: p.change}}}
}

// broken says why the sentence is not there, and leads those who may to where it is changed.
func (p *custom) broken(page pages.Page, why string) *design.Opening {
	if !page.CanEdit {
		return &design.Opening{Answer: []design.Sentence{design.Say(why)}}
	}
	return &design.Opening{Attention: []design.Attention{{
		ID: "page-opening", Tone: design.Watch, Text: design.Say(why),
		Action: widgets.Action{ID: "change", Label: kit.Msg("web.custom.answer.change"), OnClick: p.change},
	}}}
}

// change opens the form with the sentence.
func (p *custom) change() { p.open(openSettings) }

// written puts the pieces of the sentence together, with its figures set in bold.
func written(words []pages.Words) design.Sentence {
	parts := make([]design.Part, len(words))
	for i, piece := range words {
		switch {
		case piece.Value == nil:
			parts[i] = design.Word("", piece.Text)
		case piece.Value.Kind == pages.Month:
			parts[i] = design.Word("", design.DateText(piece.Value.Day, design.MonthName))
		default:
			parts[i] = design.Figure("", valueText(*piece.Value), design.Plain)
		}
	}
	return design.Written(parts...)
}

func valueText(value pages.Value) string {
	switch value.Kind {
	case pages.Amount:
		return design.AmountText(value.Money)
	case pages.Percent:
		return design.Percent(int(value.Hundredths))
	}
	return design.Decimal(value.Hundredths, 2)
}
