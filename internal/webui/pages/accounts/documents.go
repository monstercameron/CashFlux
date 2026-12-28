// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"log/slog"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// renewal is the wording of the to-do that reminds of a document that runs out.
func renewal(ctx context.Context) accounts.RenewalTask {
	return accounts.RenewalTask{Notes: i18n.T(ctx, "web.accounts.file.renew.note"), Title: func(document string) string {
		if document == "" {
			return i18n.T(ctx, "web.accounts.file.renew.any")
		}
		return i18n.T(ctx, "web.accounts.file.renew", design.Named("document", document))
	}}
}

// remind adds the to-dos for documents that began to run out since the page was open last. Nobody asked
// for it, so nobody is told when it fails: the page says by itself when the household cannot be read.
func (p *page) remind(ctx context.Context) {
	app.Go(ctx, func(ctx context.Context) {
		if _, err := p.area.RemindOfRenewals(ctx, renewal(ctx)); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "no reminders of documents that run out", "err", err)
		}
	})
}

// documents are the files kept with an account. A title leads to its file.
func (p *page) documents(ctx context.Context, can buttons, now rx.Getter[accounts.Details]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.accounts.files"), Plain: true, Rows: func(t *rx.Track) []design.Row {
				var out []design.Row
				for _, document := range now(t).Documents {
					out = append(out, p.document(ctx, can, document))
				}
				return out
			}})
		},
		func(ctx context.Context) h.Node {
			if !can.edit {
				return h.Fragment()
			}
			action := p.inPlace(panel{verb: attachVerb, id: can.id}, widgets.Action{ID: "attach", Label: kit.Msg("web.accounts.attach")})
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "attach-document"}, Label: action.Label, Href: action.Href, OnClick: action.OnClick, Variant: kit.Outline})
		},
	}})
}

func (p *page) document(ctx context.Context, can buttons, d accounts.DocumentRow) design.Row {
	day := func(key string, day time.Time) string {
		return i18n.T(ctx, "web.accounts.file."+key, i18n.Str("day", design.Day(ctx, day, p.today())))
	}
	row := design.Row{ID: d.FileID, Title: d.Name, Facts: []design.Fact{{Text: day("added", d.FiledOn)}}}
	if row.Title == "" {
		row.Title = i18n.T(ctx, "web.accounts.file.unnamed")
	}
	switch {
	case d.Renews.IsZero():
	case d.Renews.Before(p.today()):
		row.Facts = append(row.Facts, design.Fact{Text: day("over", d.Renews), Tone: design.Bad})
	default:
		row.Facts = append(row.Facts, design.Fact{Text: day("until", d.Renews)})
	}
	if d.CanOpen {
		row.Href = pageOf("/artifacts", design.OpenKey, d.FileID)
	}
	if can.edit {
		row.Actions = []widgets.Action{{ID: "remove", Label: kit.Msg("web.accounts.file.remove"), Variant: kit.Ghost, OnClick: func() {
			p.do.Run(design.RunOpts{Done: kit.Msg("web.accounts.file.removed"), Do: func(ctx context.Context) (kernel.Receipt, error) {
				removed, err := p.area.RemoveDocument(ctx, can.id, d.FileID, renewal(ctx))
				return removed.Receipt, err
			}})
		}}}
		row.ActionLabels = []kit.Text{kit.Msg("web.accounts.file.removeOf", design.Named("name", row.Title))}
	}
	return row
}

// paper is a document in its form. File is the name of the chosen one; what is in it is read when the
// form is saved.
type paper struct {
	File, Label string
	Renews      time.Time
}

// attaching is the form for a new document. It leads back to the account.
func (p *page) attaching(ctx context.Context, accountID string, canEdit bool) h.Node {
	if !canEdit {
		return design.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: kit.Msg("web.viewOnly")})
	}
	var file device.File
	var fileID string
	choose := func(chosen device.File) { file, fileID = chosen, kernel.NewID() }
	return design.Editor(ctx, design.EditorOpts[paper]{
		Close: p.back(accountID), SaveLabel: kit.Msg("web.accounts.file.save"), Saved: kit.Msg("web.accounts.file.saved"),
		Save: func(ctx context.Context, d paper) (kernel.Receipt, error) {
			data, err := file.Bytes(ctx)
			if err != nil {
				return kernel.Receipt{}, err
			}
			return p.area.AttachDocument(ctx, accounts.DocumentDraft{
				AccountID: accountID, FileID: fileID, Name: file.Name, MIME: file.Type, Data: data, Label: d.Label, Renews: d.Renews,
			}, renewal(ctx))
		},
		Fields: func(m *validate.TypedForm[paper]) []widgets.FormField[paper] {
			return []widgets.FormField[paper]{
				design.TextInput(m, widgets.Field{Name: "file", Label: kit.Msg("web.accounts.file.file"), Required: true, Span: -1,
					Render: func(ctx context.Context, b widgets.FieldBinding) h.Node { return fileField(ctx, b, choose) }},
					func(d paper) string { return d.File }, func(d *paper, v string) { d.File = v }),
				design.TextInput(m, widgets.Field{Name: "label", Label: kit.Msg("web.accounts.file.label")},
					func(d paper) string { return d.Label }, func(d *paper, v string) { d.Label = v }),
				design.DayInput(m, widgets.Field{Name: "expires", Label: kit.Msg("web.accounts.file.expires"), Help: kit.Msg("web.accounts.file.expiresHelp")},
					func(d paper) time.Time { return d.Renews }, func(d *paper, v time.Time) { d.Renews = v }),
			}
		},
	})
}

// fileField takes one file. The form knows it by its name.
func fileField(ctx context.Context, b widgets.FieldBinding, choose func(device.File)) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return widgets.FileDrop(ctx, widgets.FileDropOpts{
				Common: kit.Common{ID: b.ID, Disabled: b.Disabled, Attrs: []h.Item{h.Ref(b.Ref)}}, Compact: true,
				Title: b.Label, Prompt: kit.Msg("web.accounts.file.prompt"), Accept: "image/*,.pdf", MaxFiles: 1, MaxFileBytes: accounts.MaxDocumentBytes,
				OnFiles: func(files []device.File) {
					if len(files) == 0 {
						b.Set("")
						return
					}
					choose(files[0])
					b.Set(files[0].Name)
				},
			})
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return !b.Error(t).Zero() }, func(ctx context.Context) h.Node {
				return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneDanger, Text: kit.Fn(func(t *rx.Track) string { return b.Error(t).Getter(ctx)(t) })})
			})
		},
	}})
}
