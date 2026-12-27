// SPDX-License-Identifier: MIT

package notifications

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// reminders are the times an alert can be hidden for, by the last word of their copy keys.
var reminders = []struct {
	word string
	days int
}{{"day", 1}, {"week", 7}, {"month", 30}}

// menu holds what can be done to alerts besides settling them.
func (p *page) menu(ctx context.Context, e entry) []widgets.MenuEntry {
	ids := e.ids()
	out := append([]widgets.MenuEntry{{ID: "remind", Heading: true, Label: kit.Msg("web.notifications.remind")}}, p.remind(ids, nothing)...)
	return append(out, widgets.MenuEntry{ID: "rule", Separator: true}, widgets.MenuEntry{
		ID: "dismiss", Label: dismissText(ctx, len(ids)), OnSelect: func() { p.dismiss(ids, nothing) },
	})
}

// remind offers to hide alerts for a while. then runs once they are.
func (p *page) remind(ids []string, then func()) []widgets.MenuEntry {
	out := make([]widgets.MenuEntry, len(reminders))
	for i, r := range reminders {
		out[i] = widgets.MenuEntry{ID: r.word, Label: kit.Msg("web.notifications.remind." + r.word), OnSelect: func() {
			p.do.Run(design.RunOpts{
				Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Snooze(ctx, r.days, ids...) },
				Done: kit.Msg("web.notifications.hidden." + r.word), Then: func(kernel.Receipt) { then() },
			})
		}}
	}
	return out
}

func dismissText(ctx context.Context, count int) kit.Text {
	return kit.Lit(i18n.Plural(ctx, "web.notifications.do.dismiss", float64(count), design.Count("count", count)))
}

// dismiss removes alerts for as long as what they say stays so.
func (p *page) dismiss(ids []string, then func()) {
	done := kit.Msg("web.notifications.dismissed")
	if len(ids) > 1 {
		done = kit.Msg("web.notifications.dismissed.several")
	}
	p.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			dismissed, err := p.area.Dismiss(ctx, ids...)
			return dismissed.Receipt, err
		},
		Done: done, Then: func(kernel.Receipt) { then() },
	})
}

func (p *page) completeTask(id string, then func()) {
	p.do.Queue(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			out, err := p.tasks.Complete(ctx, id)
			return out.Receipt, err
		},
		Done: kit.Msg("web.notifications.done.task"),
		Then: func(kernel.Receipt) { then() },
	})
}

func (p *page) clearHistory() {
	p.do.Run(design.RunOpts{Do: p.area.ClearHistory, Done: kit.Msg("web.notifications.cleared")})
}

func nothing() {}
