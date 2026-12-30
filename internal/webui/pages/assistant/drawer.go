// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"errors"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// titles name what is open beside the page.
var titles = map[string]string{
	sendKey: "web.assistant.send.title", reviewKey: "web.assistant.plan.title", whyKey: "web.assistant.why", editKey: "web.assistant.rename",
}

// drawer is what is open beside the page.
func (p *page) drawer(ctx context.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key:   func(t *rx.Track) string { return p.panel(t).key() },
		Ready: func(t *rx.Track) bool { return p.start.Ready(t) && p.talk.Ready(t) },
		Close: p.closePanel,
		Title: func(key string) kit.Text {
			if title := titles[panelOf(key).word]; title != "" {
				return kit.Msg(title)
			}
			return kit.Msg("web.assistant.title")
		},
		Body: func(ctx context.Context, key string, close func()) h.Node {
			switch at := panelOf(key); at.word {
			case sendKey:
				return p.preview(ctx, at.id)
			case reviewKey:
				return p.review(ctx, at.id)
			case whyKey:
				return p.why(ctx, at.id)
			case editKey:
				return p.rename(ctx)
			}
			return design.Gone(ctx, close)
		},
	})
}

// found is something a drawer reads, or the word that it is gone.
type found[T any] struct {
	gone  bool
	value T
}

func orGone[T any](value T, err error) (found[T], error) {
	if errors.Is(err, kernel.ErrNotFound) {
		return found[T]{gone: true}, nil
	}
	return found[T]{value: value}, err
}

// loadFound shows what a drawer reads once it is there.
func loadFound[T any](ctx context.Context, data *design.Data[found[T]], close func(), view func(context.Context, rx.Getter[T]) h.Node) h.Node {
	return design.Load(ctx, design.LoadOpts[found[T]]{Data: data, Lines: 6, View: func(ctx context.Context, now rx.Getter[found[T]]) h.Node {
		return h.IfElse(func(t *rx.Track) bool { return now(t).gone }, func(ctx context.Context) h.Node { return design.Gone(ctx, close) },
			func(ctx context.Context) h.Node { return view(ctx, func(t *rx.Track) T { return now(t).value }) })
	}})
}

// rename is the form for the title of the open conversation.
func (p *page) rename(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[talk]{Data: p.talk, Lines: 3, View: func(ctx context.Context, get rx.Getter[talk]) h.Node {
		same := func(a, b talk) bool {
			return a.ID == b.ID && a.gone == b.gone && a.Kept == b.Kept && a.CanEdit == b.CanEdit && a.Title == b.Title && a.Stamp == b.Stamp
		}
		return design.Anew(ctx, get, same, func(ctx context.Context, now talk) h.Node {
			if now.gone || now.ID == "" || now.Kept || now.id != p.rc.PeekQuery(design.OpenKey) {
				return design.Gone(ctx, p.closePanel)
			}
			if !now.CanEdit {
				return design.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx)})
			}
			return design.Editor(ctx, design.EditorOpts[assistant.Title]{
				Initial: assistant.Title{ConversationID: now.ID, Title: now.Title, Stamp: now.Stamp}, Stored: true, Fields: titleField, Close: p.closePanel,
				Save: func(ctx context.Context, title assistant.Title) (kernel.Receipt, error) {
					receipt, err := p.area.Rename(ctx, title)
					if err == nil {
						p.reload()
					}
					return receipt, err
				},
				SaveLabel: kit.Msg("web.assistant.rename"), Saved: kit.Msg("web.assistant.renamed"),
			})
		})
	}})
}

func titleField(model *validate.TypedForm[assistant.Title]) []widgets.FormField[assistant.Title] {
	return []widgets.FormField[assistant.Title]{
		design.TextInput(model, widgets.Field{Name: "title", Label: kit.Msg("web.assistant.name"), Required: true},
			func(v assistant.Title) string { return v.Title }, func(v *assistant.Title, text string) { v.Title = text }),
	}
}
