// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// run starts a change and says its message, with the name of what it was about.
func (p *page) run(ctx context.Context, done, name string, do func(context.Context) (kernel.Receipt, error)) {
	p.do.Queue(design.RunOpts{Do: do, Done: kit.Lit(i18n.T(ctx, done, design.Named("name", name)))})
}

// dueActions are the button of a due date and what else can be done with it. It has a button when
// somebody should act now; for the others it is in the menu.
func (p *page) dueActions(ctx context.Context, due recurring.Due) ([]widgets.Action, []kit.Text, []widgets.MenuEntry) {
	var actions []widgets.Action
	var labels []kit.Text
	var menu []widgets.MenuEntry
	entry := func(id string, do func()) {
		menu = append(menu, widgets.MenuEntry{ID: id, Label: kit.Msg("web.recurring.do." + id), OnSelect: do})
	}
	if due.Way != "" {
		main := p.payAction(ctx, due)
		if due.Ask {
			main.Variant = kit.Outline
			actions = append(actions, main)
			labels = append(labels, p.payActionLabel(due))
		} else {
			menu = append(menu, widgets.MenuEntry{ID: "pay", Label: main.Label, OnSelect: func() { p.follow(main) }})
		}
		if due.Way == recurring.PayNow {
			entry("record", func() { p.askPayment(due) })
		}
		if due.BillID != "" {
			entry("already", func() { p.markPaid(ctx, due) })
		}
	}
	menu = append(menu, p.moveEntries(ctx, due)...)
	if due.ItemID != "" {
		entry("edit", func() { p.open(panel{editVerb, due.ItemID}) })
	}
	return actions, labels, menu
}

// payActionLabel returns the record-specific accessible name matching payAction's visible label.
func (p *page) payActionLabel(due recurring.Due) kit.Text {
	key := "web.recurring.do.paid.for"
	switch {
	case due.Way == recurring.PayTransfer:
		key = "web.recurring.do.pay.for"
	case due.Way == recurring.PayAsk:
		key = "web.recurring.do.record.for"
	case isIncome(due):
		key = "web.recurring.do.arrived.for"
	}
	return kit.Msg(key, design.Named("name", due.Name))
}

// follow does what a button would do.
func (p *page) follow(action widgets.Action) {
	if action.OnClick != nil {
		action.OnClick()
		return
	}
	p.rc.Navigate(action.Href)
}

// payAction is how a due date gets paid: booked at once, as a transfer to the debt, or not before
// somebody has said from which account.
func (p *page) payAction(ctx context.Context, due recurring.Due) widgets.Action {
	out := widgets.Action{ID: "pay-" + keyOf(due)}
	switch {
	case due.Way == recurring.PayTransfer:
		out.Label, out.Href = kit.Msg("web.recurring.do.pay"), design.MoveTo(due.DebtID, due.Amount)
	case due.Way == recurring.PayAsk:
		out.Label, out.OnClick = kit.Msg("web.recurring.do.record"), func() { p.askPayment(due) }
	case isIncome(due):
		out.Label, out.OnClick = kit.Msg("web.recurring.do.arrived"), func() { p.pay(ctx, due) }
	default:
		out.Label, out.OnClick = kit.Msg("web.recurring.do.paid"), func() { p.pay(ctx, due) }
	}
	return out
}

// askPayment opens the form for a payment that was not as expected.
func (p *page) askPayment(due recurring.Due) {
	p.open(panel{payVerb, subjectOf(due)}, dueKey, due.Day.Format(time.DateOnly))
}

// book books one payment. Somebody else may have done it meanwhile: then nothing is booked, and a
// message says so.
func (p *page) book(ctx context.Context, name string, payment recurring.Payment) (kernel.Receipt, error) {
	payment.Note = i18n.T(ctx, "web.recurring.note", i18n.Str("day", design.DayStored(payment.Due)))
	paid, err := p.area.Pay(ctx, payment)
	if err == nil && paid.Already {
		design.Use(ctx).Toasts.Show(widgets.Toast{ID: "already", Tone: widgets.ToneInfo, Text: kit.Lit(i18n.T(ctx, "web.recurring.did.already", design.Named("name", name)))})
	}
	return paid.Receipt, err
}

func (p *page) pay(ctx context.Context, due recurring.Due) {
	done := "web.recurring.did.paid"
	if isIncome(due) {
		done = "web.recurring.did.arrived"
	}
	p.do.Queue(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			return p.book(ctx, due.Name, recurring.Payment{ID: due.ItemID, Due: due.Day})
		},
		Done: kit.Lit(i18n.T(ctx, done, design.Named("name", due.Name), i18n.Str("amount", size(due.Amount)), design.Named("account", due.Account))),
	})
}

// payAll says about several late bills that they are paid. It books nothing.
func (p *page) payAll(ctx context.Context, s sheet, dues []recurring.Due) *widgets.Action {
	var bills []recurring.Bill
	for _, due := range dues {
		if due.BillID != "" {
			bills = append(bills, recurring.Bill{ID: due.BillID, Due: due.Day})
		}
	}
	if !s.CanEdit || len(bills) < 2 {
		return nil
	}
	return &widgets.Action{ID: "all-paid", Label: kit.Lit(design.Plural(ctx, "web.recurring.do.all", len(bills))), Variant: kit.Ghost, OnClick: func() {
		p.do.Queue(design.RunOpts{
			Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.MarkAllPaid(ctx, bills...) },
			Done: kit.Lit(design.Plural(ctx, "web.recurring.did.all", len(bills))),
		})
	}}
}

// download hands what the view shows to the browser as a file.
func (p *page) download(ctx context.Context) func() {
	return func() {
		app.Go(ctx, func(ctx context.Context) {
			data, err := p.area.Export(ctx, p.look(rx.Untracked()).view())
			if err == nil {
				err = design.DownloadFile(ctx, design.PickedFile{Name: "bills.csv", MIME: "text/csv", Data: data})
			}
			if err != nil {
				runtime := design.Use(ctx)
				runtime.Toasts.Show(widgets.Toast{ID: "failed", Tone: widgets.ToneDanger, Text: kit.Lit(runtime.Problem(err)), Duration: -1})
			}
		})
	}
}

// markPaid says that a bill is paid without booking anything.
func (p *page) markPaid(ctx context.Context, due recurring.Due) {
	p.run(ctx, "web.recurring.did.marked", due.Name, func(ctx context.Context) (kernel.Receipt, error) {
		return p.area.MarkPaid(ctx, due.BillID, due.Day)
	})
}

// post books what books itself and is due.
func (p *page) post(ctx context.Context) {
	count := rx.New(0)
	p.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			posted, err := p.area.PostDue(ctx)
			count.Set(posted.Count)
			return posted.Receipt, err
		},
		Done: kit.Fn(func(t *rx.Track) string { return design.Plural(ctx, "web.recurring.did.posted", count.Get(t)) }),
	})
}

func (p *page) pause(ctx context.Context, id, name string, paused bool) {
	done := "web.recurring.did.resumed"
	if paused {
		done = "web.recurring.did.paused"
	}
	p.run(ctx, done, name, func(ctx context.Context) (kernel.Receipt, error) { return p.area.Pause(ctx, id, paused) })
}

func (p *page) cancel(ctx context.Context, name string) {
	p.run(ctx, "web.recurring.did.cancelled", name, func(ctx context.Context) (kernel.Receipt, error) { return p.area.Cancel(ctx, name) })
}

func (p *page) uncancel(ctx context.Context, name string) {
	p.run(ctx, "web.recurring.did.uncancelled", name, func(ctx context.Context) (kernel.Receipt, error) { return p.area.Uncancel(ctx, name) })
}

func (p *page) track(ctx context.Context, found recurring.Found, then func(kernel.Receipt)) {
	id := kernel.NewID()
	p.do.Queue(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Track(ctx, found.Charge(id)) },
		Done: kit.Lit(i18n.T(ctx, "web.recurring.check.added", design.Named("name", found.Name))), Then: then,
	})
}

func (p *page) dismiss(ctx context.Context, signature, name string, then func(kernel.Receipt)) {
	p.do.Queue(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Dismiss(ctx, signature, name) },
		Done: kit.Lit(i18n.T(ctx, "web.recurring.check.dismissed", design.Named("name", name))), Then: then,
	})
}

func (p *page) useCard(ctx context.Context, offer recurring.CardOffer) {
	p.do.Queue(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			return p.area.UseCard(ctx, offer.ItemID, offer.CardID)
		},
		Done: kit.Lit(i18n.T(ctx, "web.recurring.check.cardUsed", design.Named("name", offer.Name), design.Named("card", offer.Card))),
	})
}

func (p *page) dismissCard(ctx context.Context, offer recurring.CardOffer) {
	p.run(ctx, "web.recurring.check.cardKept", offer.Name, func(ctx context.Context) (kernel.Receipt, error) {
		return p.area.DismissCardOffer(ctx, offer.ItemID)
	})
}
