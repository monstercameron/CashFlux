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

// file uses a suggested category.
func (p *ledger) file(ctx context.Context, use transactions.Suggestion, refs ...transactions.Ref) {
	p.queue(filed(ctx, use.Category, len(refs)), func(ctx context.Context) (kernel.Receipt, error) {
		return p.area.Categorize(ctx, transactions.Categorized{Transactions: refs, CategoryID: use.CategoryID})
	})
}

func filed(ctx context.Context, category string, count int) string {
	return plural(ctx, "web.transactions.did.category", count, i18n.Str("category", category))
}

func (p *ledger) accept(ctx context.Context, refs ...transactions.Ref) {
	p.queue(i18n.T(ctx, "web.transactions.did.right"), func(ctx context.Context) (kernel.Receipt, error) { return p.area.Accept(ctx, refs) })
}

func (p *ledger) remove(ctx context.Context, refs ...transactions.Ref) {
	p.queue(plural(ctx, "web.transactions.did.delete", len(refs)), func(ctx context.Context) (kernel.Receipt, error) { return p.area.Remove(ctx, refs) })
}

// removeOpen deletes the transaction in the drawer and closes that.
func (p *ledger) removeOpen(ctx context.Context, ref transactions.Ref) {
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Remove(ctx, []transactions.Ref{ref}) },
		Done: kit.Lit(plural(ctx, "web.transactions.did.delete", 1)), Then: func(kernel.Receipt) { p.close() },
	})
}

func (p *ledger) leaveOut(ctx context.Context, ref transactions.Ref, leftOut bool) {
	done := "web.transactions.did.count"
	if leftOut {
		done = "web.transactions.did.leave"
	}
	p.run(ctx, done, func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetLeftOut(ctx, ref, leftOut) })
}

// refs are the transactions with these ids, as they are on screen.
func (p *ledger) refs(ids []string) []transactions.Ref {
	var out []transactions.Ref
	for _, group := range p.data.Peek().Groups {
		for _, row := range group.Rows {
			if slices.Contains(ids, row.ID) && !slices.Contains(out, row.Ref) {
				out = append(out, row.Ref)
			}
		}
	}
	return out
}

// keys are the letters that work on the title of a row. A viewer has none.
func (p *ledger) keys() map[string]func(id string) {
	if !p.data.Peek().CanEdit {
		return nil
	}
	return map[string]func(string){
		"c": func(id string) { p.open(panel{fileVerb, id}) },
		"e": func(id string) { p.open(panel{editVerb, id}) },
		"r": func(id string) {
			p.do.Queue(design.RunOpts{
				Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Accept(ctx, p.refs([]string{id})) },
				Done: kit.Msg("web.transactions.did.right"),
			})
		},
	}
}

// export hands transactions to the browser as a file: these, or all that match.
func (p *ledger) export(ctx context.Context, ids []string) error {
	file, err := p.area.Export(ctx, p.look(rx.Untracked()).view(), ids)
	if err == nil {
		err = design.DownloadFile(ctx, design.PickedFile(file))
	}
	if err != nil {
		return errorText(design.Use(ctx).Problem(err))
	}
	return nil
}

// download exports all that match, for the menu. What goes wrong is said in a message.
func (p *ledger) download(ctx context.Context) func() {
	return func() {
		app.Go(ctx, func(ctx context.Context) {
			if err := p.export(ctx, nil); err != nil {
				design.Use(ctx).Toasts.Show(widgets.Toast{ID: "failed", Tone: widgets.ToneDanger, Text: kit.Lit(err.Error()), Duration: -1})
			}
		})
	}
}

// errorText is an error that is worded for people already.
type errorText string

func (e errorText) Error() string { return string(e) }

// listed are the ids of the rows on screen. A person who may only look has nothing to select.
func listed(s sheet) []string {
	if !s.CanEdit {
		return nil
	}
	var out []string
	for _, group := range s.Groups {
		for _, row := range group.Rows {
			out = append(out, row.ID)
		}
	}
	return out
}

// bulk are the things to do with several transactions. The first two are buttons, the others a menu.
func (p *ledger) bulk(ctx context.Context) []design.BulkAction {
	run := func(done string, do func(context.Context, []transactions.Ref) (kernel.Receipt, error)) func([]string) error {
		return func(ids []string) error {
			return p.do.Submit(ctx, design.RunOpts{
				Do:   func(ctx context.Context) (kernel.Receipt, error) { return do(ctx, p.refs(ids)) },
				Done: kit.Lit(plural(ctx, done, len(ids))),
			})
		}
	}
	return []design.BulkAction{
		{ID: "change", Label: kit.Msg("web.transactions.bulk.change"), Open: func([]string) { p.open(panel{openVerb, changeID}) }},
		{ID: "right", Label: kit.Msg("web.transactions.bulk.right"), Run: run("web.transactions.did.rights", p.area.Accept)},
		{ID: "group", Label: kit.Msg("web.transactions.bulk.group"), Run: run("web.transactions.did.group", func(ctx context.Context, refs []transactions.Ref) (kernel.Receipt, error) {
			return p.area.Group(ctx, kernel.NewID(), refs)
		})},
		{ID: "download", Label: kit.Msg("web.transactions.download"), Run: func(ids []string) error { return p.export(ctx, ids) }},
		{ID: "delete", Label: kit.Msg("web.transactions.do.delete"), Run: run("web.transactions.did.delete", p.area.Remove)},
	}
}
