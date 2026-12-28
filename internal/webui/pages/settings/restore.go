// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The steps of bringing in a file.
const (
	chooseStep     = "choose"
	passphraseStep = "passphrase"
	decideStep     = "decide"
)

// restoring is a file on its way in. Nothing of it is used before a person has seen what it does.
type restoring struct {
	step *rx.Signal[string]
	name string
	data []byte
	in   settings.Incoming
}

func (p *page) restore(ctx context.Context, close func()) h.Node {
	r := &restoring{step: rx.New(chooseStep)}
	return h.Key(r.step.Get, func(ctx context.Context, step string) h.Node {
		switch step {
		case passphraseStep:
			return p.passphrase(ctx, r, close)
		case decideStep:
			return p.decide(ctx, r, close)
		}
		return p.choose(ctx, r, close)
	})
}

func (p *page) choose(ctx context.Context, r *restoring, close func()) h.Node {
	return design.Record(ctx, design.RecordOpts{
		Answer: always([]design.Sentence{design.Say("web.settings.restore.what")}),
		Sections: []design.Section{{Title: kit.Msg("web.settings.restore.file"), Body: func(ctx context.Context) h.Node {
			return widgets.FileDrop(ctx, widgets.FileDropOpts{
				Common: kit.Common{ID: "file", Disabled: p.run.IsBusy}, Title: kit.Msg("web.settings.restore.drop"), Prompt: kit.Msg("web.settings.restore.drop.text"),
				OnFiles: func(chosen []device.File) {
					if len(chosen) > 0 {
						p.readFile(r, chosen[0])
					}
				},
			})
		}}},
	})
}

// readFile reads the file that was chosen. An encrypted one leads to its passphrase.
func (p *page) readFile(r *restoring, file device.File) {
	next := decideStep
	p.act(kit.Text{}, func(ctx context.Context) error {
		data, err := file.Bytes(ctx)
		if err != nil {
			return err
		}
		r.name, r.data = file.Name, data
		r.in, err = p.area.Read(ctx, r.name, r.data, "")
		if refusedWith(err, settings.ProblemNeedsPassphrase) {
			next = passphraseStep
			return nil
		}
		return err
	}, func() { r.step.Set(next) })
}

type passphraseDraft struct{ Passphrase string }

func (p *page) passphrase(ctx context.Context, r *restoring, close func()) h.Node {
	return ask(ctx, p, question[passphraseDraft]{
		text: []kit.Text{kit.Msg("web.settings.restore.encrypted", i18n.Str("name", r.name))},
		save: kit.Msg("web.settings.restore.open"), slow: kit.Msg("web.editor.slow.read"), close: close, stays: true,
		do: func(ctx context.Context, draft passphraseDraft) (err error) {
			if r.in, err = p.area.Read(ctx, r.name, r.data, draft.Passphrase); err == nil {
				r.step.Set(decideStep)
			}
			return err
		},
		fields: func(model *validate.TypedForm[passphraseDraft]) []widgets.FormField[passphraseDraft] {
			return []widgets.FormField[passphraseDraft]{secretInput(model, "passphrase", "web.settings.backup.passphrase", "", "off",
				func(d passphraseDraft) string { return d.Passphrase }, func(d *passphraseDraft, v string) { d.Passphrase = v })}
		},
	})
}

// decide shows what the file is and what it would do, with everything that would be lost.
func (p *page) decide(ctx context.Context, r *restoring, close func()) h.Node {
	o := design.RecordOpts{}
	again := widgets.Action{ID: "another", Label: kit.Msg("web.settings.restore.another"), Variant: kit.Ghost, OnClick: func() { r.step.Set(chooseStep) }}
	o.Actions = []widgets.Action{again}
	if r.in.Kind == settings.IncomingTransactions {
		o.Answer = always([]design.Sentence{design.Say("web.settings.restore.kind.transactions")})
		o.Main = &widgets.Action{ID: "imports", Label: kit.Msg("web.settings.restore.imports"), Href: "/documents"}
		return design.Record(ctx, o)
	}
	says := incomingSays(ctx, r.in)
	if r.in.NeedsOwner {
		says = append(says, design.Say("web.settings.restore.owner"))
	}
	o.Answer = always(says)
	for _, compared := range r.in.Compare {
		o.Sections = append(o.Sections, design.Section{Title: kit.Lit(compared.Workspace), Body: func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Lit(compared.Workspace), Plain: true, Rows: always(comparisonRows(ctx, compared))})
		}})
	}
	if r.in.NeedsOwner {
		return design.Record(ctx, o)
	}
	label := "web.settings.restore.add"
	if len(r.in.Compare) > 0 {
		label = "web.settings.restore.save"
	}
	o.Main = &widgets.Action{ID: "accept", Label: kit.Msg(label), Busy: p.run.IsBusy, OnClick: func() {
		var kept *settings.Copy
		p.act(kit.Text{}, func(ctx context.Context) (err error) {
			kept, err = p.area.Accept(ctx, r.in.ID)
			return err
		}, func() {
			close()
			p.offerBack(kit.Msg("web.settings.restore.done."+string(r.in.Kind)), kept)
		})
	}}
	return design.Record(ctx, o)
}

func incomingSays(ctx context.Context, in settings.Incoming) []design.Sentence {
	out := []design.Sentence{design.Say("web.settings.restore.kind." + string(in.Kind))}
	if !in.Made.IsZero() {
		out = append(out, design.Say("web.settings.restore.made", design.Word("day", design.DaySaid(in.Made, design.DayFull))))
	}
	names := make([]string, len(in.Compare))
	for i, compared := range in.Compare {
		names[i] = compared.Workspace
	}
	if len(names) > 0 {
		out = append(out, design.Say("web.settings.restore.replaces", design.Figure("names", list(ctx, names), design.Plain)), design.Say("web.settings.restore.copy"))
	}
	if len(in.Added) > 0 {
		out = append(out, design.Say("web.settings.restore.adds", design.Word("names", list(ctx, in.Added))))
	}
	return out
}

// list writes names in a sentence: "Home, Business and Boat".
func list(ctx context.Context, names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	last := len(names) - 1
	return design.Joined(i18n.T(ctx, "web.settings.and", i18n.Str("some", strings.Join(names[:last], i18n.T(ctx, "web.settings.sep"))), i18n.Str("last", names[last])), names[last])
}

// comparisonRows has a line for each number, now and after. What gets less is said in words.
func comparisonRows(ctx context.Context, c settings.Comparison) []design.Row {
	row := func(id string, now, after int) design.Row {
		return design.Row{ID: id, Title: i18n.T(ctx, "web.settings.compare."+id),
			Reading: i18n.T(ctx, "web.settings.moved", i18n.Str("before", number(now)), i18n.Str("after", number(after)))}
	}
	lost := func(row design.Row, fewer int) design.Row {
		if fewer > 0 {
			row.Note, row.NoteTone = message(ctx, "restore.fewer", fewer), design.Bad
		}
		return row
	}
	rows := []design.Row{
		lost(row("transactions", c.Now.Transactions, c.After.Transactions), c.Fewer),
		lost(row("accounts", c.Now.Accounts, c.After.Accounts), c.FewerAccounts),
		row("budgets", c.Now.Budgets, c.After.Budgets), row("goals", c.Now.Goals, c.After.Goals), row("files", c.Now.Files, c.After.Files),
	}
	if c.Earlier {
		day := func(name string, at string) i18n.Arg { return i18n.Str(name, at) }
		rows[0].Facts = []design.Fact{{Tone: design.Bad, Text: i18n.T(ctx, "web.settings.restore.newest",
			day("after", design.DaySaid(c.NewestAfter, design.DayFull)), day("now", design.DaySaid(c.NewestNow, design.DayFull)))}}
	}
	// Nothing to compare is nothing to read.
	return slices.DeleteFunc(rows, func(r design.Row) bool {
		return r.Reading == i18n.T(ctx, "web.settings.moved", i18n.Str("before", "0"), i18n.Str("after", "0"))
	})
}
