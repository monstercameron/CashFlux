// SPDX-License-Identifier: MIT

package fixplan

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// afterFocus lets a screen reader begin with the step that takes the focus before it reads out the
// answer.
const afterFocus = 150 * time.Millisecond

// said is the last answer given on this page, and what takes it back.
type said struct {
	step    fixplan.StepKind
	answer  fixplan.Answer
	receipt kernel.Receipt
}

func (s *said) text(ctx context.Context) string {
	if s.answer == fixplan.Open {
		return i18n.T(ctx, "web.fixplan.takenBack")
	}
	return i18n.T(ctx, "web.fixplan.answered", i18n.Str("answer", i18n.T(ctx, answerKey(s.step, s.answer))))
}

func place(p fixplan.Page, kind fixplan.StepKind) int {
	return slices.IndexFunc(p.Steps, func(s fixplan.Step) bool { return s.Kind == kind })
}

// lately says quietly what was answered last, with Undo, for as long as that is still the answer. A
// floating message would cover the answers of the next question.
func (p *plan) lately(ctx context.Context, page rx.Getter[fixplan.Page]) h.Node {
	return h.Key(func(t *rx.Track) *said {
		last, now := p.last.Get(t), page(t)
		if last == nil {
			return nil
		}
		if i := place(now, last.step); i < 0 || now.Steps[i].Answer != last.answer {
			return nil
		}
		return last
	}, func(ctx context.Context, last *said) h.Node {
		if last == nil {
			return h.Fragment()
		}
		text := last.text(ctx)
		return h.Div(ds.RowWrap, h.OnMount(func(ctx context.Context, _ *h.ElRef) {
			rx.After(ctx, afterFocus, func() { a11y.Announce(ctx, text, a11y.Polite) })
		}), h.P(ds.Muted, h.T(text)), design.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: "undo"}, Label: kit.Msg("web.undo"), Variant: kit.Ghost, Busy: p.do.IsBusy,
			OnClick: func() { p.undo(ctx, last, page(rx.Untracked())) },
		}))
	})
}

// undo takes the last answer back. The step it was about comes again and takes the focus, or the one
// to do now keeps its place and takes it.
func (p *plan) undo(ctx context.Context, last *said, now fixplan.Page) {
	back := place(now, last.step) <= now.Now
	p.answered.Store(back)
	undo := design.Use(ctx).Kernel.Undo
	p.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			receipt, err := undo(ctx, last.receipt)
			if err != nil {
				p.answered.Store(false)
			}
			return receipt, err
		},
		Then: func(kernel.Receipt) {
			p.last.Set(nil)
			if !back {
				p.card.Load().Focus()
			}
		},
	})
}
