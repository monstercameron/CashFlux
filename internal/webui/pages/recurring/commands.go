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
	"github.com/monstercameron/CashFlux/internal/stopgap"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// queue runs a command unless the same action on the same subject is already in flight. On success,
// key stays held until the post-command refresh settles and paints so rapid double-clicks on a
// stale button cannot run the same action twice.
func (p *page) queue(key string, o design.RunOpts) {
	if !p.claim(key) {
		return
	}
	do := o.Do
	o.Do = func(ctx context.Context) (kernel.Receipt, error) {
		receipt, err := do(ctx)
		if err != nil {
			p.release(key)
			return receipt, err
		}
		p.releaseAfterRefresh(ctx, key)
		return receipt, nil
	}
	p.do.Queue(o)
}

func (p *page) releaseAfterRefresh(ctx context.Context, key string) {
	rt := design.Use(ctx)
	app.Go(ctx, func(ctx context.Context) {
		defer p.release(key)
		deadline := time.NewTimer(2 * time.Second)
		defer deadline.Stop()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-deadline.C:
				return
			case <-ctx.Done():
				return
			case <-tick.C:
				if !rt.ReadsPending() {
					_ = stopgap.Painted(ctx)
					return
				}
			}
		}
	})
}

func (p *page) claim(key string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, busy := p.inFlight[key]; busy {
		return false
	}
	p.inFlight[key] = struct{}{}
	return true
}

func (p *page) release(key string) {
	p.mu.Lock()
	delete(p.inFlight, key)
	p.mu.Unlock()
}

// run starts a change and says its message, with the name of what it was about.
func (p *page) run(ctx context.Context, key, done, name string, do func(context.Context) (kernel.Receipt, error)) {
	p.queue(key, design.RunOpts{Do: do, Done: kit.Lit(i18n.T(ctx, done, design.Named("name", name)))})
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
	switch {
	case due.Way == recurring.PayTransfer:
		return kit.Msg("web.recurring.do.pay.for", design.Named("name", due.Name))
	case due.Way == recurring.PayAsk:
		return kit.Msg("web.recurring.do.record.for", design.Named("name", due.Name))
	case isIncome(due):
		return kit.Msg("web.recurring.do.arrived.for", design.Named("name", due.Name))
	}
	return kit.Msg("web.recurring.do.paid.for", i18n.Str("amount", size(due.Amount)), design.Named("name", due.Name))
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
		out.Label, out.OnClick = kit.Msg("web.recurring.do.paid", i18n.Str("amount", size(due.Amount))), func() { p.pay(ctx, due) }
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
	p.queue("pay:"+keyOf(due), design.RunOpts{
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
		p.queue("payAll", design.RunOpts{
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
	p.run(ctx, "markPaid:"+keyOf(due), "web.recurring.did.marked", due.Name, func(ctx context.Context) (kernel.Receipt, error) {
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
	p.run(ctx, "pause:"+id, done, name, func(ctx context.Context) (kernel.Receipt, error) { return p.area.Pause(ctx, id, paused) })
}

func (p *page) cancel(ctx context.Context, name string) {
	p.run(ctx, "cancel:"+name, "web.recurring.did.cancelled", name, func(ctx context.Context) (kernel.Receipt, error) { return p.area.Cancel(ctx, name) })
}

func (p *page) cancelItem(ctx context.Context, id, name string) {
	p.run(ctx, "cancel:"+id, "web.recurring.did.cancelled", name, func(ctx context.Context) (kernel.Receipt, error) { return p.area.CancelItem(ctx, id) })
}

func (p *page) uncancel(ctx context.Context, idOrName, name string) {
	p.run(ctx, "uncancel:"+idOrName, "web.recurring.did.uncancelled", name, func(ctx context.Context) (kernel.Receipt, error) { return p.area.Uncancel(ctx, idOrName) })
}

func (p *page) track(ctx context.Context, key string, found recurring.Found, then func(kernel.Receipt)) {
	id := kernel.NewID()
	p.queue("track:"+key, design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Track(ctx, found.Charge(id)) },
		Done: kit.Lit(i18n.T(ctx, "web.recurring.check.added", design.Named("name", found.Name))), Then: then,
	})
}

func (p *page) dismiss(ctx context.Context, signature, name string, then func(kernel.Receipt)) {
	p.queue("dismiss:"+signature, design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Dismiss(ctx, signature, name) },
		Done: kit.Lit(i18n.T(ctx, "web.recurring.check.dismissed", design.Named("name", name))), Then: then,
	})
}

func (p *page) useCard(ctx context.Context, offer recurring.CardOffer) {
	p.queue("useCard:"+offer.ItemID, design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			return p.area.UseCard(ctx, offer.ItemID, offer.CardID)
		},
		Done: kit.Lit(i18n.T(ctx, "web.recurring.check.cardUsed", design.Named("name", offer.Name), design.Named("card", offer.Card))),
	})
}

func (p *page) dismissCard(ctx context.Context, offer recurring.CardOffer) {
	p.run(ctx, "dismissCard:"+offer.ItemID, "web.recurring.check.cardKept", offer.Name, func(ctx context.Context) (kernel.Receipt, error) {
		return p.area.DismissCardOffer(ctx, offer.ItemID)
	})
}
