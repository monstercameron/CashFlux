// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"maps"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// adjustDraft is the form that changes every amount by the same percentage.
type adjustDraft struct {
	Percent *int // hundredths of a percent; nil while the field is empty
	For     string
}

// adjuster is the open form with what the person has read about it. Exactly that is saved.
type adjuster struct {
	plan  *plan
	asked asked

	mu     sync.Mutex
	stamps map[string]kernel.Stamp
	of     adjustDraft
	// live holds the preview sentence for the opening line while typing.
	live *rx.Signal[*budgets.AdjustPreview]
}

func (p *plan) adjusting(ctx context.Context, open asked) h.Node {
	a := &adjuster{plan: p, asked: open, live: rx.New[*budgets.AdjustPreview](nil)}
	start := adjustDraft{For: once}
	if by, err := strconv.Atoi(p.rc.Query(rx.Untracked(), byKey)); err == nil {
		start.Percent = &by
	}
	return design.Editor(ctx, design.EditorOpts[adjustDraft]{
		Answer:    func(t *rx.Track) []design.Sentence { return a.opening(t) },
		Initial:   start,
		Close:     p.close,
		SaveLabel: kit.Msg("web.budgets.all.save"),
		Saved:     kit.Msg("web.budgets.all.done"),
		Fields:    a.fields, Says: a.says, SaysFirst: true, Save: a.save,
		Reload: func(context.Context) (adjustDraft, func(context.Context, adjustDraft) (kernel.Receipt, error), error) {
			a.mu.Lock()
			defer a.mu.Unlock()
			a.of = adjustDraft{}
			return start, a.save, nil
		},
	})
}

func (a *adjuster) opening(t *rx.Track) []design.Sentence {
	if preview := a.live.Get(t); preview != nil {
		if preview.Before != nil {
			return []design.Sentence{design.SayCount("web.budgets.all.result", len(preview.Changes),
				design.Word("before", design.AmountText(*preview.Before)),
				design.Figure("after", design.AmountText(*preview.After), design.Plain))}
		}
		return []design.Sentence{design.SayCount("web.budgets.all.mixed", len(preview.Changes))}
	}
	page, _ := a.plan.data.Get(t)
	if len(page.Budgets) == 0 {
		return nil
	}
	first := page.Budgets[0]
	sum := first.Base
	same := true
	for _, line := range page.Budgets[1:] {
		if line.Period != first.Period || line.Base.Currency != first.Base.Currency {
			same = false
			break
		}
		next, err := sum.Add(line.Base)
		if err != nil {
			same = false
			break
		}
		sum = next
	}
	if same {
		return []design.Sentence{design.SayCount("web.budgets.all.now", len(page.Budgets),
			design.Figure("amount", design.AmountText(sum), design.Plain))}
	}
	if page.Planned.Amount.IsPositive() && page.Planned.Complete() {
		return []design.Sentence{design.SayCount("web.budgets.all.nowMonthly", len(page.Budgets),
			design.Figure("amount", design.AmountText(page.Planned.Amount), design.Plain))}
	}
	return []design.Sentence{design.SayCount("web.budgets.all.nowMixed", len(page.Budgets))}
}

func (a *adjuster) fields(m *validate.TypedForm[adjustDraft]) []widgets.FormField[adjustDraft] {
	how := options("all.", once, always)
	for i := range how {
		how[i].Label = kit.Msg("web.budgets.all."+how[i].Value, i18n.Str("month", design.Month(a.asked.day)))
	}
	return []widgets.FormField[adjustDraft]{
		design.PercentInput(m, widgets.Field{Name: "percent", Label: kit.Msg("web.budgets.all.percent"), Help: kit.Msg("web.budgets.all.help"), Required: true},
			func(d adjustDraft) *int { return d.Percent }, func(d *adjustDraft, v *int) { d.Percent = v }),
		design.ChoiceInput(m, widgets.Field{Name: "for", Label: kit.Msg("web.budgets.move.for")},
			func(d adjustDraft) string { return d.For }, func(d *adjustDraft, v string) { d.For = v }, how),
	}
}

func (a *adjuster) adjustment(d adjustDraft) budgets.Adjustment {
	out := budgets.Adjustment{Day: a.asked.day, MemberID: a.asked.member, ForGood: d.For == always}
	if d.Percent != nil {
		out.Hundredths = *d.Percent
	}
	return out
}

// says what each budget would go to. The total stands in the opening sentence.
func (a *adjuster) says(ctx context.Context, d adjustDraft) ([]design.Sentence, error) {
	if d.Percent == nil || *d.Percent == 0 {
		a.live.Set(nil)
		return nil, nil
	}
	preview, err := a.plan.area.AdjustPreview(ctx, a.adjustment(d))
	if err != nil {
		a.live.Set(nil)
		return nil, err
	}
	a.mu.Lock()
	a.stamps, a.of = preview.Stamps, d
	a.mu.Unlock()
	a.live.Set(&preview)
	var out []design.Sentence
	for _, change := range preview.Changes {
		out = append(out, design.Say("web.budgets.all.row", design.Word("budget", change.Name),
			design.Word("before", design.AmountText(change.Before)), design.Word("after", design.AmountText(change.After))))
	}
	if len(preview.LeftOut) > 0 {
		out = append(out, design.Say("web.budgets.all.left", design.Word("budgets", strings.Join(preview.LeftOut, ", "))))
	}
	return out, nil
}

func (a *adjuster) save(ctx context.Context, d adjustDraft) (kernel.Receipt, error) {
	change := a.adjustment(d)
	a.mu.Lock()
	if reflect.DeepEqual(a.of, d) {
		change.Stamps = maps.Clone(a.stamps)
	}
	a.mu.Unlock()
	done, err := a.plan.area.AdjustAll(ctx, change)
	return done.Receipt, err
}
