// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// review is the view of one import that is not finished.
type review struct {
	*imports
	id   string
	data *design.Data[found[documents.Review]]
	// folded says which groups of lines a person opened or closed, shown how many lines a group shows.
	folded *rx.Signal[map[string]bool]
	shown  *rx.Signal[map[string]int]
	// reading is the panel with the questions about the file.
	reading *h.ElRef
	// asked are the questions that were open while this review is on the page, see stays.
	asked sync.Map
	// places are the lists of lines, by the words of their titles.
	places map[string]*h.ElRef
}

func (r *review) draw(ctx context.Context) h.Node {
	r.folded, r.shown, r.reading = rx.NewEqual(map[string]bool{}, nil), rx.NewEqual(map[string]int{}, nil), &h.ElRef{}
	r.places = map[string]*h.ElRef{"need": {}, "new": {}, "rest": {}}
	r.data = design.ReadBy(ctx, rx.Const(r.id), look(r.area.Review))
	r.refresh = r.data.Reload
	// The lines are complete without it, so it is no reason to say anything when that does not work.
	if helper := design.Use(ctx).Helper; helper != nil {
		app.Go(ctx, func(ctx context.Context) {
			_, _ = helper(ctx, func(ctx context.Context) (kernel.Receipt, error) {
				_, err := r.area.AskSmart(ctx, r.id)
				return kernel.Receipt{}, err
			})
		})
	}
	main := widgets.Action{ID: "main", Label: kit.Fn(func(t *rx.Track) string { return r.mainLabel(ctx, r.now(t)) }), OnClick: func() { r.main(ctx) }, Busy: r.do.IsBusy}
	return h.Fragment(
		design.Page(ctx, design.PageOpts{
			Keys: map[string]func(){design.KeyAdd: func() {
				if now := r.now(rx.Untracked()); now.CanEdit && asks(now) && r.drawerKey(rx.Untracked()) == "" {
					r.next("")
				}
			}},
			Title: kit.Fn(func(t *rx.Track) string { return fileName(ctx, r.now(t).File) }),
			Main:  &main, MainWhen: r.canWork,
			MoreFn:   func(t *rx.Track) []widgets.MenuEntry { return r.more(ctx, r.now(t)) },
			ViewOnly: func(t *rx.Track) bool { now, ok := r.data.Get(t); return ok && !now.gone && !now.value.CanEdit },
			Opening: func(t *rx.Track) *design.Opening {
				if now, ok := r.data.Get(t); ok && !now.gone {
					return r.opening(ctx, now.value)
				}
				return nil
			},
			Body: func(ctx context.Context) h.Node {
				return design.Load(ctx, design.LoadOpts[found[documents.Review]]{
					Data: r.data, Lines: 8, Empty: func(now found[documents.Review]) bool { return now.gone },
					EmptyView: &widgets.EmptyOpts{Title: kit.Msg("web.gone.title"), Text: kit.Msg("web.gone.text"), HeadingLevel: 2, Actions: []widgets.Action{{ID: "back", Label: kit.Msg("web.documents.back"), Variant: kit.Secondary, Href: "/documents"}}},
					View:      func(ctx context.Context, _ rx.Getter[found[documents.Review]]) h.Node { return r.body(ctx) },
				})
			},
		}),
		r.drawer(ctx),
	)
}

// now is the review as it was last read.
func (r *review) now(t *rx.Track) documents.Review {
	now, _ := r.data.Get(t)
	return now.value
}

func (r *review) canWork(t *rx.Track) bool {
	now := r.now(t)
	return now.CanEdit
}

// openQuestion says whether something about the whole file is not settled.
func openQuestion(now documents.Review) bool {
	for _, question := range now.Questions {
		if question.Open {
			return true
		}
	}
	return now.ColumnsOpen
}

// asks says whether anything has to be answered before the lines can be added.
func asks(now documents.Review) bool { return now.Counts.Need > 0 || openQuestion(now) }

func (r *review) mainLabel(ctx context.Context, now documents.Review) string {
	switch {
	case now.Unread:
		return i18n.T(ctx, "web.documents.do.read")
	case asks(now):
		return i18n.T(ctx, "web.documents.review.next")
	case now.Kind == documents.Receipt:
		return i18n.T(ctx, "web.documents.review.addReceipt")
	case now.Counts.New == 0:
		return i18n.T(ctx, "web.documents.review.finish")
	}
	return design.Plural(ctx, "web.documents.review.add", now.Counts.New)
}

func (r *review) main(ctx context.Context) {
	now := r.now(rx.Untracked())
	switch {
	case now.Unread:
		r.open(sendKey, sendsFile)
	case asks(now):
		r.next("")
	default:
		r.add(ctx, now)
	}
}

// next leads to the first thing that has no answer: about the file, then about a line. after is the
// line that was just answered, if there was one; the one behind it comes next.
func (r *review) next(after string) {
	now := r.now(rx.Untracked())
	if after == "" && openQuestion(now) {
		r.reading.ScrollIntoView(h.ScrollOpts{Block: "nearest"})
		first := r.reading.Find("select[data-asks], [data-asks] button")
		if !first.IsConnected() {
			first = r.reading.Find("select, input, button")
		}
		first.Focus()
		return
	}
	next := ""
	for i, line := range now.Lines.Need {
		if line.ID != after {
			continue
		}
		if i+1 < len(now.Lines.Need) {
			next = now.Lines.Need[i+1].ID
		}
	}
	if next == "" && len(now.Lines.Need) > 0 && now.Lines.Need[0].ID != after {
		next = now.Lines.Need[0].ID
	}
	if after == "" {
		r.open(lineKey, next)
	} else {
		r.replace(lineKey, next)
	}
}

func (r *review) add(ctx context.Context, now documents.Review) {
	done := kit.Lit(design.Plural(ctx, "web.documents.did.add", now.Counts.New))
	if now.Kind == documents.Receipt {
		done = kit.Msg("web.documents.did.receipt")
	}
	r.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) { return r.area.Add(ctx, r.id, now.Stamp) }, Done: done,
		Then: func(kernel.Receipt) { r.goTo(design.OpenKey, r.id) },
		Conflict: func() {
			r.refresh()
			r.say(ctx, kit.Msg("web.documents.changed"))
		},
		Invalid: func(problems []kernel.Problem) {
			r.refresh()
			r.say(ctx, kit.Lit(why(ctx, problems[0])))
		},
	})
}

func (r *review) more(ctx context.Context, now documents.Review) []widgets.MenuEntry {
	if !now.CanEdit {
		return nil
	}
	var out []widgets.MenuEntry
	if now.Kind == documents.Statement && !now.Unread {
		out = append(out, widgets.MenuEntry{ID: "line", Label: kit.Msg("web.documents.review.line"), OnSelect: func() { r.open(lineKey, design.OpenNew) }})
		if now.ReadsAgain {
			out = append(out, r.readAgain(now))
		}
		if now.NoCategory > 0 {
			out = append(out, widgets.MenuEntry{ID: "ask", Label: kit.Msg("web.documents.review.ask"), OnSelect: func() { r.open(sendKey, sendsNames) }})
		}
	}
	return append(out, widgets.MenuEntry{ID: "discard", Label: kit.Msg("web.documents.do.discard"), OnSelect: func() {
		r.do.Run(design.RunOpts{
			Do: func(ctx context.Context) (kernel.Receipt, error) { return r.area.Discard(ctx, r.id) }, Done: kit.Msg("web.documents.did.discard"),
			Then: func(kernel.Receipt) { r.rc.Navigate("/documents") },
		})
	}})
}

// readAgain offers to have the file read by a service, also when one did before.
func (r *review) readAgain(now documents.Review) widgets.MenuEntry {
	label := "web.documents.review.smart"
	if now.ReadBy != "" {
		label = "web.documents.review.smartAgain"
	}
	return widgets.MenuEntry{ID: "smart", Label: kit.Msg(label), OnSelect: func() { r.open(sendKey, sendsFile) }}
}

// opening says what the file brings and what is missing.
func (r *review) opening(ctx context.Context, now documents.Review) *design.Opening {
	out := &design.Opening{Links: []widgets.Action{{ID: "imports", Label: kit.Msg("web.documents.back"), Href: "/documents"}}}
	file := design.Word("file", fileName(ctx, now.File))
	total := design.Word("total", number(now.Counts.Lines))
	switch {
	case now.Unread:
		out.Answer = []design.Sentence{design.Say("web.documents.send.why", file)}
		return out
	case now.Receipt != nil:
		out.Answer = []design.Sentence{design.Say("web.documents.review.receipt", design.Figure("shop", now.Receipt.Shop, design.Plain),
			design.Figure("amount", design.AmountText(now.Receipt.Total), design.Plain), design.Word("day", design.Day(ctx, now.Receipt.Day, now.Today)))}
	case now.Kind == documents.Orders:
		out.Answer = []design.Sentence{design.SayCount("web.documents.review.orders", now.Counts.New, total)}
	case now.Counts.New == 0 && now.Counts.Need == 0:
		out.Answer = []design.Sentence{design.Say("web.documents.review.none", file)}
	case now.Account == "":
		out.Answer = []design.Sentence{design.SayCount("web.documents.review.noAccount", now.Counts.New, file)}
	default:
		out.Answer = []design.Sentence{design.SayCount("web.documents.review.new", now.Counts.New, file, design.Word("account", now.Account))}
	}
	if now.Kind == documents.Statement && now.Counts.New > 0 {
		// A file that was read the wrong way round shows here, before anything is added.
		out.Answer = append(out.Answer, design.Say("web.documents.review.flows",
			design.Figure("in", flow(ctx, now.Sums, moneyIn), design.Plain), design.Figure("out", flow(ctx, now.Sums, moneyOut), design.Plain)))
	}
	if now.Counts.Here > 0 && now.Counts.New > 0 {
		out.Answer = append(out.Answer, design.SayCount("web.documents.review.here", now.Counts.Here))
	}
	if now.Settled > 0 {
		out.Answer = append(out.Answer, design.SayCount("web.documents.review.settled", now.Settled))
	}
	if now.NoCategory > 0 {
		out.Answer = append(out.Answer, design.SayCount("web.documents.review.noCategory", now.NoCategory))
	}
	switch {
	case now.Counts.Need > 0:
		out.Answer = append(out.Answer, design.SayCount("web.documents.review.need", now.Counts.Need))
	case now.Check != nil && now.Check.Off != nil && now.Check.Off.IsZero():
		out.Answer = append(out.Answer, design.Say("web.documents.review.adds"))
	}
	out.Attention = append(r.tookBackAttention(now), unsettledAttention(ctx, now)...)
	out.Attention = out.Attention[:min(len(out.Attention), 3)]
	return out
}

func (r *review) body(ctx context.Context) h.Node {
	return h.If(func(t *rx.Track) bool { return !r.now(t).Unread }, func(ctx context.Context) h.Node {
		return stack(ctx, "", r.questions, r.shares, r.sums, r.read, r.receipt, r.need, r.fresh, r.rest)
	})
}
