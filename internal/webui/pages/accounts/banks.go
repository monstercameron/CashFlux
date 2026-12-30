// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func (p *page) bankList(ctx context.Context) h.Node {
	open := p.follow(ctx)
	return p.directory(ctx, directory{
		word: "bank", listID: banksID, canEdit: func(t *rx.Track) bool { return open(t).banks.CanEdit },
		rows: func(t *rx.Track) []design.Row {
			banks := open(t).banks
			out := make([]design.Row, len(banks.Rows))
			for i, bank := range banks.Rows {
				out[i] = p.named(ctx, banksID, bank.Key, bank.Name, bank.Accounts, bank.Archived, banks.CanEdit)
			}
			return out
		},
	})
}

// bankOf finds a bank in the directory by the key of its row.
func bankOf(banks accounts.Institutions, key string) (accounts.InstitutionRow, bool) {
	i := slices.IndexFunc(banks.Rows, func(row accounts.InstitutionRow) bool { return row.Key == key })
	if i < 0 {
		return accounts.InstitutionRow{}, false
	}
	return banks.Rows[i], true
}

func (p *page) bankForm(ctx context.Context, open record) h.Node {
	o := design.EditorOpts[accounts.InstitutionDraft]{
		Fields: bankFields, Close: p.back, Save: p.area.AddInstitution,
		SaveLabel: kit.Msg("web.accounts.bank.add"), Saved: kit.Msg("web.accounts.bank.added"),
	}
	if open.panel.sub == design.OpenNew {
		o.Initial.ID = kernel.NewID()
		return design.Editor(ctx, o)
	}
	bank, ok := bankOf(open.banks, open.panel.sub)
	if !ok {
		return design.Gone(ctx, p.back)
	}
	o.Initial, o.SaveLabel = bank.InstitutionDraft, kit.Text{}
	if bank.ID == "" { // accounts have its name and nobody has entered more, so there is no record to change or delete
		o.Initial.ID, o.Saved = kernel.NewID(), kit.Text{}
		return design.Editor(ctx, o)
	}
	o.Stored, o.Save = true, p.saveBank(bank.InstitutionEdit)
	o.RemoveLabel, o.Removed = kit.Msg("web.accounts.bank.remove"), removed("bank", bank.Accounts+bank.Archived)
	o.Remove = func(ctx context.Context) (kernel.Receipt, error) { return p.area.RemoveInstitution(ctx, bank.ID) }
	return design.Editor(ctx, o)
}

func (p *page) saveBank(before accounts.InstitutionEdit) func(context.Context, accounts.InstitutionDraft) (kernel.Receipt, error) {
	return func(ctx context.Context, draft accounts.InstitutionDraft) (kernel.Receipt, error) {
		return p.area.EditInstitution(ctx, accounts.InstitutionEdit{InstitutionDraft: draft, Stamp: before.Stamp})
	}
}

func bankFields(m *validate.TypedForm[accounts.InstitutionDraft]) []widgets.FormField[accounts.InstitutionDraft] {
	text := func(name, key string, kind widgets.FieldKind, at func(*accounts.InstitutionDraft) *string) widgets.FormField[accounts.InstitutionDraft] {
		return design.TextInput(m, widgets.Field{Name: name, Label: kit.Msg("web.accounts.bank." + key), Kind: kind, Required: name == "name"},
			func(d accounts.InstitutionDraft) string { return *at(&d) }, func(d *accounts.InstitutionDraft, v string) { *at(d) = v })
	}
	return []widgets.FormField[accounts.InstitutionDraft]{
		text("name", "name", widgets.FieldText, func(d *accounts.InstitutionDraft) *string { return &d.Name }),
		text("support-url", "site", widgets.FieldText, func(d *accounts.InstitutionDraft) *string { return &d.SupportURL }),
		text("support-phone", "phone", widgets.FieldTel, func(d *accounts.InstitutionDraft) *string { return &d.SupportPhone }),
		text("note", "note", widgets.FieldTextarea, func(d *accounts.InstitutionDraft) *string { return &d.Note }),
	}
}
