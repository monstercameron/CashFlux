// SPDX-License-Identifier: MIT

package artifacts

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func (f *files) renameForm(ctx context.Context, close func()) h.Node {
	at := f.open.Peek().id
	opened := f.open.Follow(ctx, func(o opened) bool { return o.id == at && o.err == nil })
	now := func(t *rx.Track) artifacts.File { return opened(t).file }
	return design.Anew(ctx, now, nil, func(ctx context.Context, file artifacts.File) h.Node { return f.rename(ctx, file, close) })
}

func (f *files) rename(ctx context.Context, file artifacts.File, close func()) h.Node {
	return design.Editor(ctx, design.EditorOpts[string]{
		Initial: file.Name, Stored: true, SaveLabel: kit.Msg("web.artifacts.name.save"), Saved: kit.Msg("web.artifacts.did.renamed"), Close: close,
		Fields: func(model *validate.TypedForm[string]) []widgets.FormField[string] {
			return []widgets.FormField[string]{design.TextInput(model, widgets.Field{Name: "name", Label: kit.Msg("web.artifacts.name"), Required: true},
				func(name string) string { return name }, func(name *string, v string) { *name = v })}
		},
		Save: func(ctx context.Context, name string) (kernel.Receipt, error) {
			return f.area.Rename(ctx, file.ID, name, file.Stamp)
		},
	})
}

// belonging is what a file is attached to. Each kind keeps its own choice, so that a look at the
// other one loses nothing.
type belonging struct {
	kind                 artifacts.UseKind
	transaction, account string
}

func (b *belonging) record() *string {
	if b.kind == artifacts.ForAccount {
		return &b.account
	}
	return &b.transaction
}

func (f *files) attachForm(ctx context.Context, close func()) h.Node {
	fileID := f.open.Peek().id
	return design.Editor(ctx, design.EditorOpts[belonging]{
		Initial: belonging{kind: artifacts.ForTransaction}, SaveLabel: kit.Msg("web.artifacts.attach.save"), Saved: kit.Msg("web.artifacts.did.attached"), Close: close,
		Fields: func(model *validate.TypedForm[belonging]) []widgets.FormField[belonging] {
			return []widgets.FormField[belonging]{
				design.ChoiceInput(model, widgets.Field{Name: "kind", Label: kit.Msg("web.artifacts.attach.to"), Required: true},
					func(b belonging) string { return string(b.kind) }, func(b *belonging, v string) { b.kind = artifacts.UseKind(v) },
					[]kit.Option{
						{Value: string(artifacts.ForTransaction), Label: kit.Msg("web.artifacts.attach.transaction")},
						{Value: string(artifacts.ForAccount), Label: kit.Msg("web.artifacts.attach.account")},
					}),
				design.PickInput(model, widgets.Field{Name: "record", Label: kit.Msg("web.artifacts.attach.which"), Required: true},
					func(b belonging) string { return *b.record() }, func(b *belonging, v string) { *b.record() = v },
					func(ctx context.Context, b belonging) ([]kit.Option, error) { return f.targets(ctx, fileID, b.kind) }),
			}
		},
		Save: func(ctx context.Context, b belonging) (kernel.Receipt, error) {
			return f.area.Attach(ctx, fileID, artifacts.Target{Kind: b.kind, RecordID: *b.record()})
		},
	})
}

func (f *files) targets(ctx context.Context, fileID string, kind artifacts.UseKind) ([]kit.Option, error) {
	targets, err := f.area.Targets(ctx, fileID)
	if err != nil {
		return nil, err
	}
	choices, today := targets.Transactions, design.Today(ctx)
	if kind == artifacts.ForAccount {
		choices = targets.Accounts
	}
	options := make([]kit.Option, len(choices))
	for i, choice := range choices {
		options[i] = kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name)}
		if choice.Amount != nil {
			options[i].Label = kit.Lit(i18n.T(ctx, "web.artifacts.attach.choice", design.Named("name", choice.Name),
				i18n.Str("amount", design.AmountText(*choice.Amount)), i18n.Str("day", design.Day(ctx, choice.Day, today))))
		}
	}
	return options, nil
}
