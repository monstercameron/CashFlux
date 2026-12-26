// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// drawn is how many categories the picture shows. The list below it has all of them.
const drawn = 6

// usualPicture draws what each category took this month against its usual amount up to the same day,
// the largest difference first. Choosing one leads to its payments. A category without a usual amount
// has nothing to be drawn against.
func (p *page) usualPicture(ctx context.Context, now rx.Getter[assistant.Insights], pointed *rx.Signal[string]) h.Node {
	compared := func(t *rx.Track) []assistant.Shift {
		var out []assistant.Shift
		for _, s := range now(t).Shifts {
			if s.Usual.IsPositive() && len(out) < drawn {
				out = append(out, s)
			}
		}
		return out
	}
	return h.If(func(t *rx.Track) bool { return len(compared(t)) > 0 }, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID: "usual", Pointed: pointed, ChooseLabel: kit.Msg("web.assistant.usual.open"),
			Title: kit.Fn(func(t *rx.Track) string {
				shown := compared(t)
				if len(shown) == 0 {
					return ""
				}
				return i18n.T(ctx, "web.assistant.usual."+string(shown[0].Compared), i18n.Str("category", shown[0].Name), i18n.Str("amount", design.AmountText(shown[0].Difference)))
			}),
			Picture: design.PacePicture(func(t *rx.Track) []design.PaceBar {
				var out []design.PaceBar
				for _, s := range compared(t) {
					bar := design.PaceBar{ID: s.ID, Name: s.Name, Spent: s.Spent.Amount, Limit: s.Usual, Compare: true,
						Says: i18n.T(ctx, "web.assistant.usual.says."+string(s.Compared), i18n.Str("amount", design.AmountText(s.Difference)))}
					if len(s.Spent.Missing) > 0 {
						bar.Note = i18n.T(ctx, "web.assistant.usual.missing", i18n.Str("currencies", strings.Join(s.Spent.Missing, i18n.T(ctx, "web.assistant.sep"))))
					}
					out = append(out, bar)
				}
				return out
			}),
			Choose: func(id string) {
				for _, s := range now(rx.Untracked()).Shifts {
					if s.ID == id {
						p.rc.Navigate(shiftHref(s))
					}
				}
			},
		})
	})
}
