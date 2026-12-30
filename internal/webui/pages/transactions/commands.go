// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// command changes some transactions.
type command func(context.Context) (kernel.Receipt, error)

func (p *ledger) run(ctx context.Context, done string, do command) {
	p.do.Run(design.RunOpts{Do: do, Done: kit.Lit(i18n.T(ctx, done))})
}

// queue runs a command after the ones before it, so that going quickly down the list misses none.
func (p *ledger) queue(done string, do command) {
	p.do.Queue(design.RunOpts{Do: do, Done: kit.Lit(done)})
}

const (
	refRunning uint8 = 1
	refDone    uint8 = 2
)

// press is one action (including the category id when filing) pressed on one stamped entry.
type press struct {
	action string
	ref    transactions.Ref
}

func (p *ledger) claimRefs(action string, refs []transactions.Ref) bool {
	if len(refs) == 0 {
		return true
	}
	p.inFlightMu.Lock()
	defer p.inFlightMu.Unlock()
	if p.inFlight == nil {
		p.inFlight = make(map[press]uint8, len(refs))
	}
	if !slices.ContainsFunc(refs, func(r transactions.Ref) bool { return p.inFlight[press{action, r}] == 0 }) {
		return false
	}
	for _, r := range refs {
		p.inFlight[press{action, r}] = refRunning
	}
	return true
}

func (p *ledger) finishRefs(action string, refs []transactions.Ref, err error) {
	p.inFlightMu.Lock()
	defer p.inFlightMu.Unlock()
	for _, r := range refs {
		if err != nil {
			delete(p.inFlight, press{action, r})
		} else if p.inFlight[press{action, r}] == refRunning {
			p.inFlight[press{action, r}] = refDone
		}
	}
}

func (p *ledger) clearDoneRefs() {
	p.inFlightMu.Lock()
	defer p.inFlightMu.Unlock()
	for k, state := range p.inFlight {
		if state == refDone {
			delete(p.inFlight, k)
		}
	}
}

// queueRefs runs a command after earlier ones, dropping a repeat press of the same action whose
// refs are all already on their way so a double click does not send the same stale stamps twice.
func (p *ledger) queueRefs(action, done string, refs []transactions.Ref, do command) {
	if !p.claimRefs(action, refs) {
		return
	}
	p.queue(done, func(ctx context.Context) (kernel.Receipt, error) {
		rec, err := do(ctx)
		p.finishRefs(action, refs, err)
		return rec, err
	})
}

// file uses a suggested category.
func (p *ledger) file(ctx context.Context, use transactions.Suggestion, refs ...transactions.Ref) {
	p.queueRefs("file:"+use.CategoryID, filed(ctx, use.Category, len(refs)), refs, func(ctx context.Context) (kernel.Receipt, error) {
		return p.area.Categorize(ctx, transactions.Categorized{Transactions: refs, CategoryID: use.CategoryID})
	})
}

func filed(ctx context.Context, category string, count int) string {
	return design.Plural(ctx, "web.transactions.did.category", count, design.Named("category", category))
}

func (p *ledger) accept(ctx context.Context, refs ...transactions.Ref) {
	p.queueRefs("accept", i18n.T(ctx, "web.transactions.did.right"), refs, func(ctx context.Context) (kernel.Receipt, error) { return p.area.Accept(ctx, refs) })
}

func (p *ledger) remove(ctx context.Context, refs ...transactions.Ref) {
	p.queueRefs("remove", design.Plural(ctx, "web.transactions.did.delete", len(refs)), refs, func(ctx context.Context) (kernel.Receipt, error) { return p.area.Remove(ctx, refs) })
}

func (p *ledger) removeTransfer(ctx context.Context, ref transactions.Ref) {
	p.queueRefs("remove", i18n.T(ctx, "web.transactions.did.deleteTransfer"), []transactions.Ref{ref}, func(ctx context.Context) (kernel.Receipt, error) {
		return p.area.Remove(ctx, []transactions.Ref{ref})
	})
}

// removeOpen deletes the transaction in the drawer and closes that.
func (p *ledger) removeOpen(ctx context.Context, ref transactions.Ref, pairedTransfer bool) {
	done := kit.Lit(design.Plural(ctx, "web.transactions.did.delete", 1))
	if pairedTransfer {
		done = kit.Msg("web.transactions.did.deleteTransfer")
	}
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Remove(ctx, []transactions.Ref{ref}) },
		Done: done, Then: func(kernel.Receipt) { p.close() },
	})
}

func (p *ledger) leaveOut(ctx context.Context, ref transactions.Ref, leftOut bool) {
	done := "web.transactions.did.count"
	if leftOut {
		done = "web.transactions.did.leave"
	}
	p.run(ctx, done, func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetLeftOut(ctx, ref, leftOut) })
}

func (p *ledger) setMoneyBack(ctx context.Context, ref transactions.Ref, moneyBack bool) {
	done := "web.transactions.did.notMoneyBack"
	if moneyBack {
		done = "web.transactions.did.moneyBack"
	}
	p.run(ctx, done, func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetMoneyBack(ctx, ref, moneyBack) })
}

func (p *ledger) setAdjustment(ctx context.Context, ref transactions.Ref, adjustment bool) {
	done := "web.transactions.did.notAdjustment"
	if adjustment {
		done = "web.transactions.did.adjustment"
	}
	p.run(ctx, done, func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetAdjustment(ctx, ref, adjustment) })
}

// refs are the transactions with these ids: as they are on screen, so that a change somebody else
// made meanwhile is noticed, and as they are now when the list has not shown them yet.
func (p *ledger) refs(ctx context.Context, ids []string) ([]transactions.Ref, error) {
	shown := map[string]transactions.Ref{}
	for _, group := range p.data.Peek().Groups {
		for _, row := range group.Rows {
			shown[row.ID] = row.Ref
		}
	}
	var out []transactions.Ref
	var unseen []string
	for _, id := range ids {
		if ref, ok := shown[id]; ok {
			out = append(out, ref)
		} else {
			unseen = append(unseen, id)
		}
	}
	if len(unseen) == 0 {
		return out, nil
	}
	others, err := p.area.Refs(ctx, unseen)
	return append(out, others...), err
}

// on does something to the transactions with these ids.
func (p *ledger) on(ids []string, do func(context.Context, []transactions.Ref) (kernel.Receipt, error)) command {
	return func(ctx context.Context) (kernel.Receipt, error) {
		refs, err := p.refs(ctx, ids)
		if err != nil {
			return kernel.Receipt{}, err
		}
		return do(ctx, refs)
	}
}

// keys are the letters that work on the title of a row. A viewer has none.
func (p *ledger) keys() map[string]func(id string) {
	if !p.data.Peek().CanEdit {
		return nil
	}
	return map[string]func(string){
		"c": func(id string) {
			row, ok := p.rowByID(id)
			if !ok {
				return
			}
			switch {
			case row.Parts > 0:
				p.open(panel{splitVerb, id})
			case row.CanCategorize:
				p.open(panel{fileVerb, id})
			case row.Flow == transactions.Moved && row.Other == "":
				p.open(panel{transferVerb, id})
			}
		},
		"e": func(id string) { p.open(panel{editVerb, id}) },
		"r": func(id string) {
			p.do.Queue(design.RunOpts{Do: p.on([]string{id}, p.area.Accept), Done: kit.Msg("web.transactions.did.right")})
		},
	}
}

func (p *ledger) rowByID(id string) (transactions.Row, bool) {
	for _, group := range p.data.Peek().Groups {
		for _, row := range group.Rows {
			if row.ID == id {
				return row, true
			}
		}
	}
	return transactions.Row{}, false
}

// export hands transactions to the browser as a file: these, or all that match.
func (p *ledger) export(ctx context.Context, ids []string) error {
	file, err := p.area.Export(ctx, p.view(), ids)
	if err == nil {
		err = design.DownloadFile(ctx, design.PickedFile(file))
	}
	if err != nil {
		return errorText(design.Use(ctx).Problem(err))
	}
	return nil
}

// download exports all that match, for the menu. In Review it exports only the waiting Review
// transactions instead of falling back to the entire ledger, and does nothing while the address and
// loaded sheet disagree or no waiting rows are loaded. What goes wrong is said in a message.
func (p *ledger) download(ctx context.Context) func() {
	return func() {
		app.Go(ctx, func(ctx context.Context) {
			now := p.look(rx.Untracked())
			s := p.data.Peek()
			var ids []string
			if now.layout == reviewing || s.look.layout == reviewing {
				if now.layout != reviewing || s.look.layout != reviewing || s.look.words != now.words {
					return
				}
				ids = allReviewTxnIDs(s.review)
				if len(ids) == 0 {
					return
				}
			}
			if err := p.export(ctx, ids); err != nil {
				design.Use(ctx).Toasts.Show(widgets.Toast{ID: "failed", Tone: widgets.ToneDanger, Text: kit.Lit(err.Error()), Duration: -1})
			}
		})
	}
}

// errorText is an error that is worded for people already.
type errorText string

func (e errorText) Error() string { return string(e) }

// listed are all that match, also those further down than the list has shown, so that "Select all"
// means all. A person who may only look has nothing to select.
func listed(s sheet) []string {
	if !s.CanEdit {
		return nil
	}
	return s.IDs
}

// bulk are the things to do with several transactions. The first two are buttons, the others a menu.
func (p *ledger) bulk(ctx context.Context) []design.BulkAction {
	run := func(done string, do func(context.Context, []transactions.Ref) (kernel.Receipt, error)) func([]string) error {
		return func(ids []string) error {
			return p.do.Submit(ctx, design.RunOpts{Do: p.on(ids, do), Done: kit.Lit(design.Plural(ctx, done, len(ids)))})
		}
	}
	return []design.BulkAction{
		{ID: "change", Label: kit.Msg("web.transactions.bulk.change"), Open: func([]string) { p.open(panel{openVerb, changeID}) }},
		{ID: "transfer", Label: kit.Msg("web.transactions.bulk.transfer"), Open: func([]string) { p.open(panel{openVerb, bulkTransferID}) }},
		{ID: "right", Label: kit.Msg("web.transactions.bulk.right"), Run: run("web.transactions.did.rights", p.area.Accept)},
		{ID: "group", Label: kit.Msg("web.transactions.bulk.group"), Run: run("web.transactions.did.group", func(ctx context.Context, refs []transactions.Ref) (kernel.Receipt, error) {
			return p.area.Group(ctx, kernel.NewID(), refs)
		})},
		{ID: "download", Label: kit.Msg("web.transactions.download"), Run: func(ids []string) error { return p.export(ctx, ids) }},
		{ID: "delete", Label: kit.Msg("web.transactions.do.delete"), Run: run("web.transactions.did.delete", p.area.Remove)},
	}
}
