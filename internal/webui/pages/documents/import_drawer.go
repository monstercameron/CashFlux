// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// ImportDrawerOpts parameterises ImportDrawer.
type ImportDrawerOpts struct {
	// Smart starts the drawer in Smart+ reading mode.
	Smart bool
	// AccountID pre-selects the target account when known.
	AccountID string
	// OnImported runs whenever an import finishes or adds transactions, so the host page can
	// refresh its list without navigating away.
	OnImported func()
	// Close closes the host drawer.
	Close func()
}

type importStep uint8

const (
	flowPick importStep = iota
	flowSend
	flowReview
	flowDone
)

type importState struct {
	step importStep
	id   string
}

type importDrawer struct {
	opts  ImportDrawerOpts
	area  documents.API
	do    *design.Command
	smart *rx.Signal[bool]
	state *rx.Signal[importState]
	meta  *design.Data[documents.Page]
}

// ImportDrawer renders an embeddable, self-contained statement import flow (pick, optional Smart+
// send confirmation, and review/add summary) using local reactive state so host pages such as
// Transactions never navigate away.
func ImportDrawer(ctx context.Context, area documents.API, o ImportDrawerOpts) h.Node {
	if o.Close == nil {
		o.Close = func() {}
	}
	d := &importDrawer{
		opts:  o,
		area:  area,
		do:    design.NewCommand(ctx),
		smart: rx.New(o.Smart),
		state: rx.New(importState{step: flowPick}),
		meta:  design.Read(ctx, func(ctx context.Context) (documents.Page, error) { return area.Page(ctx, documents.View{}) }),
	}
	return design.Load(ctx, design.LoadOpts[documents.Page]{Data: d.meta, Lines: 6, View: func(ctx context.Context, _ rx.Getter[documents.Page]) h.Node {
		page := d.meta.Peek()
		switch {
		case !page.CanEdit:
			return design.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx)})
		case len(page.Accounts) == 0:
			return design.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: kit.Msg("web.documents.none.account"), Actions: []widgets.Action{
				{ID: "import-account", Label: kit.Msg("web.documents.none.account.do"), Href: "/accounts?open=new"},
			}})
		}
		return h.Key(d.state.Get, func(ctx context.Context, now importState) h.Node {
			switch now.step {
			case flowSend:
				return d.sendView(ctx, now.id)
			case flowReview:
				return d.reviewView(ctx, now.id)
			case flowDone:
				return d.doneView(ctx, now.id)
			default:
				return d.pickView(ctx, page)
			}
		})
	}})
}

func (d *importDrawer) imported() {
	if d.opts.OnImported != nil {
		d.opts.OnImported()
	}
}

func (d *importDrawer) baseList() *list {
	return &list{imports: &imports{area: d.area, do: d.do}, data: d.meta}
}

func (d *importDrawer) pickView(ctx context.Context, page documents.Page) h.Node {
	return h.Key(d.smart.Get, func(ctx context.Context, smart bool) h.Node {
		a := &adding{
			list:    d.baseList(),
			ctx:     ctx,
			smart:   smart,
			page:    page,
			account: rx.New(d.opts.AccountID),
			keep:    rx.New(false),
			text:    rx.New(""),
			reading: rx.New(""),
			done:    rx.New(0),
			total:   rx.New(0),
			busy:    rx.New(false),
			wrong:   rx.NewEqual([]string(nil), nil),
			onPlain: func() { d.smart.Set(false) },
			onDone:  func(outcome documents.Outcome, files int) { d.afterRead(ctx, outcome, files, smart) },
		}
		return a.draw(ctx)
	})
}

func (d *importDrawer) afterRead(ctx context.Context, outcome documents.Outcome, files int, smart bool) {
	switch {
	case files > 1:
		d.imported()
		design.Use(ctx).Toasts.Show(widgets.Toast{ID: "imported", Text: kit.Lit(i18n.Plural(ctx, "web.documents.did.many", float64(files), design.Count("count", files)))})
		d.opts.Close()
	case outcome.Finished:
		d.imported()
		d.state.Set(importState{step: flowDone, id: outcome.ImportID})
	case outcome.NeedsService, outcome.ServiceToo, smart:
		d.state.Set(importState{step: flowSend, id: outcome.ImportID})
	default:
		d.state.Set(importState{step: flowReview, id: outcome.ImportID})
	}
}

func (d *importDrawer) sendView(ctx context.Context, id string) h.Node {
	s := &sending{
		imports: d.baseList().imports,
		id:      id,
		close:   d.opts.Close,
		onType:  d.opts.Close,
		onHere:  func() { d.state.Set(importState{step: flowReview, id: id}) },
		onRead: func(outcome documents.Outcome) {
			d.state.Set(importState{step: flowReview, id: outcome.ImportID})
		},
	}
	return s.draw(ctx)
}

func (d *importDrawer) reviewView(ctx context.Context, id string) h.Node {
	data := design.ReadBy(ctx, rx.Const(id), look(d.area.Review))
	return design.Load(ctx, design.LoadOpts[found[documents.Review]]{Data: data, Lines: 6, View: func(ctx context.Context, now rx.Getter[found[documents.Review]]) h.Node {
		got := now(rx.Untracked())
		if got.gone {
			return design.Gone(ctx, d.opts.Close)
		}
		r := &review{imports: d.baseList().imports, id: id, data: data}
		return d.reviewSummary(ctx, r, got.value, data.Reload)
	}})
}

func (d *importDrawer) reviewSummary(ctx context.Context, r *review, now documents.Review, reload func()) h.Node {
	reviewHref := "/documents?" + reviewKey + "=" + url.QueryEscape(now.ID)
	opening := r.opening(ctx, now)
	o := design.RecordOpts{Answer: rx.Const(opening.Answer)}
	if now.CanEdit && !asks(now) {
		o.Main = &widgets.Action{
			ID: "import-add", Label: kit.Lit(r.mainLabel(ctx, now)), Busy: d.do.IsBusy,
			OnClick: func() { d.commitImport(ctx, now, reload) },
		}
		o.Actions = []widgets.Action{{
			ID: "import-review", Label: kit.Msg("web.documents.import.reviewLines"), Variant: kit.Outline, Href: reviewHref,
		}}
	} else {
		o.Main = &widgets.Action{ID: "import-review", Label: kit.Msg("web.documents.import.reviewLines"), Href: reviewHref}
		if now.CanEdit {
			o.Actions = []widgets.Action{{
				ID: "import-discard", Label: kit.Msg("web.documents.do.discard"), Variant: kit.Outline,
				OnClick: func() {
					d.do.Run(design.RunOpts{
						Do:   func(ctx context.Context) (kernel.Receipt, error) { return d.area.Discard(ctx, now.ID) },
						Done: kit.Msg("web.documents.did.discard"),
						Then: func(kernel.Receipt) { d.opts.Close() },
					})
				},
			}}
		}
	}
	return design.Record(ctx, o)
}

func (d *importDrawer) commitImport(ctx context.Context, now documents.Review, reload func()) {
	done := kit.Lit(i18n.Plural(ctx, "web.documents.did.add", float64(now.Counts.New), design.Count("count", now.Counts.New)))
	if now.Kind == documents.Receipt {
		done = kit.Msg("web.documents.did.receipt")
	}
	d.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return d.area.Add(ctx, now.ID, now.Stamp) },
		Done: done,
		Then: func(kernel.Receipt) {
			d.imported()
			d.opts.Close()
		},
		Conflict: func() {
			if reload != nil {
				reload()
			}
			d.baseList().say(ctx, kit.Msg("web.documents.changed"))
		},
		Invalid: func(problems []kernel.Problem) {
			d.baseList().say(ctx, kit.Lit(why(ctx, problems[0])))
		},
	})
}

func (d *importDrawer) doneView(ctx context.Context, id string) h.Node {
	l := d.baseList()
	return l.finished(ctx, id, d.opts.Close, func(ctx context.Context, details documents.Details) h.Node {
		return design.Record(ctx, design.RecordOpts{
			Answer: rx.Const(l.became(ctx, details)),
			Main:   &widgets.Action{ID: "import-done", Label: kit.Msg("web.documents.import.done"), OnClick: d.opts.Close},
			Actions: []widgets.Action{{
				ID: "import-see", Label: kit.Msg("web.documents.import.see"), Variant: kit.Outline,
				Href: "/documents?" + design.OpenKey + "=" + url.QueryEscape(details.ID),
			}},
		})
	})
}
