// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"errors"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/wrong"
)

// The drawers of the section.
const (
	backupDrawer  = "backup"
	restoreDrawer = "restore"
	checkDrawer   = "check"
)

func (p *page) files(ctx context.Context) h.Node {
	data := design.Read(ctx, p.area.Safety)
	if p.device.CheckOffline != nil {
		app.Go(ctx, p.device.CheckOffline)
	}
	visible := observers.PageVisibility(ctx)
	wasHidden := false
	rx.WatchSync(ctx, func(t *rx.Track) {
		shown := visible(t)
		if !shown {
			wasHidden = true
			return
		}
		if wasHidden {
			wasHidden = false
			data.Reload()
			if p.device.CheckOffline != nil {
				app.Go(ctx, p.device.CheckOffline)
			}
		}
	})
	top := section{main: &widgets.Action{ID: "back-up", Label: kit.Msg("web.settings.backup.now"), OnClick: p.open(backupDrawer)}}
	return h.Fragment(
		top.draw(ctx, design.Load(ctx, design.LoadOpts[settings.Safety]{Data: data, Lines: 8, View: p.fileLists})),
		drawerOf(ctx, p, data, func(id string) kit.Text {
			switch id {
			case backupDrawer, restoreDrawer, checkDrawer:
				return kit.Msg("web.settings." + id + ".title")
			}
			return title(files)
		}, func(id string, a, b settings.Safety) bool {
			return a.CanEdit == b.CanEdit && (id != backupDrawer || design.Same(a.Here, b.Here))
		}, func(ctx context.Context, now settings.Safety, id string, close func()) h.Node {
			switch {
			case id == backupDrawer:
				return p.backup(ctx, now, close)
			case id == restoreDrawer && !now.CanEdit:
				return viewOnlyDrawer(ctx, close)
			case id == restoreDrawer:
				return p.restore(ctx, close)
			case id == checkDrawer:
				return p.checks(ctx, now.CanEdit, close)
			}
			return design.Gone(ctx, close)
		}),
	)
}

func (p *page) fileLists(ctx context.Context, now rx.Getter[settings.Safety]) h.Node {
	tongue := design.Tongue(ctx)
	list := func(name string, rows rx.Getter[[]design.Row]) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.data." + name), Title: kit.Msg("web.settings.data." + name), Rows: func(t *rx.Track) []design.Row {
			tongue(t)
			return rows(t)
		}})
	}
	return h.Fragment(
		list("backup", func(t *rx.Track) []design.Row { return p.backupRows(ctx, now(t), t) }),
		list("other", func(*rx.Track) []design.Row {
			var rows []design.Row
			for _, kind := range []settings.ExportKind{settings.ExportJSON, settings.ExportAllCSV, settings.ExportTransactions, settings.ExportSQLite, settings.ExportEmergency} {
				rows = append(rows, p.exportRow(ctx, kind))
			}
			return rows
		}),
		h.If(func(t *rx.Track) bool { return len(now(t).Copies) > 0 || p.hasBefore(t) }, func(ctx context.Context) h.Node {
			return list("copies", func(t *rx.Track) []design.Row {
				all := now(t)
				var rows []design.Row
				if p.device.Before != nil {
					if at := p.device.Before(t); !at.IsZero() {
						rows = append(rows, design.Row{
							ID:      "before-switch",
							Title:   i18n.T(ctx, "web.settings.before.title"),
							Reading: design.Moment(ctx, at, all.Today),
							Detail:  i18n.T(ctx, "web.settings.before.text"),
						})
					}
				}
				for _, kept := range all.Copies {
					rows = append(rows, p.copyRow(ctx, kept, all))
				}
				return rows
			})
		}),
		list("app", func(t *rx.Track) []design.Row {
			checks := design.Row{ID: checkDrawer, Title: i18n.T(ctx, "web.settings.check"), Detail: i18n.T(ctx, "web.settings.check.text"),
				Href: "?" + design.OpenKey + "=" + checkDrawer, Reading: counted(ctx, "check.count", now(t).Findings)}
			return []design.Row{checks, p.exportRow(ctx, settings.ExportLog)}
		}),
	)
}

func (p *page) hasBefore(t *rx.Track) bool {
	return p.device.Before != nil && !p.device.Before(t).IsZero()
}

func (p *page) backupRows(ctx context.Context, now settings.Safety, t *rx.Track) []design.Row {
	last := design.Row{ID: "last", Title: i18n.T(ctx, "web.settings.backup.last"), Reading: i18n.T(ctx, "web.settings.backup.never"), Tone: design.Watch}
	if at := now.Backup.At; !at.IsZero() {
		last.Reading, last.Tone = design.Moment(ctx, at, now.Today), design.Plain
		last.Detail = i18n.T(ctx, "web.settings.backup.open")
		if now.Backup.Encrypted {
			last.Detail = i18n.T(ctx, "web.settings.backup.encrypted")
		}
	}
	offline := ""
	if p.device.Offline != nil {
		offline = p.device.Offline(t)
	}
	rows := []design.Row{last}
	if now.Lasting != settings.PermissionNone || offline != "" {
		rows = append(rows, p.lastingRow(ctx, now.Lasting, offline))
	}
	if now.CanEdit {
		rows = append(rows, design.Row{
			ID: restoreDrawer, Title: i18n.T(ctx, "web.settings.restore.title"), Detail: i18n.T(ctx, "web.settings.restore.text"),
			Actions: []widgets.Action{button("bring-in", "web.settings.restore.choose", p.open(restoreDrawer))},
		})
	}
	reminder := design.Row{ID: "reminder", Title: i18n.T(ctx, "web.settings.backup.reminder"), Detail: i18n.T(ctx, "web.settings.backup.reminder.text")}
	if now.CanEdit {
		reminder.Href = at(alerts, reminderDrawer)
	}
	return append(rows, reminder)
}

// lastingRow says in one plain sentence whether the browser has promised lasting storage and whether
// the app is ready to start without a network.
func (p *page) lastingRow(ctx context.Context, now settings.Permission, offline string) design.Row {
	about := "web.settings.lasting"
	row := design.Row{ID: "lasting", Title: i18n.T(ctx, about), Detail: deviceSentence(ctx, now, offline)}
	switch now {
	case settings.PermissionOn:
		row.Reading = i18n.T(ctx, about+".on")
	case settings.PermissionOff:
		row.Reading = i18n.T(ctx, about+".off")
	case settings.PermissionRefused:
		row.Reading, row.Tone = i18n.T(ctx, about+".refused"), design.Watch
	case settings.PermissionNone:
		if offline == "yes" {
			row.Reading = i18n.T(ctx, "web.settings.offline.ready")
		}
	}
	if offline == "noRoom" || offline == "failed" {
		row.Tone = design.Watch
	}
	if now != settings.PermissionOff && now != settings.PermissionRefused {
		return row
	}
	label := about + ".ask"
	if now == settings.PermissionRefused {
		label = about + ".again"
	}
	row.Actions = []widgets.Action{button("ask-lasting", label, func() {
		var got settings.Permission
		p.act(kit.Text{}, func(ctx context.Context) (err error) {
			got, err = p.area.AskLasting(ctx)
			return err
		}, func() {
			tone, said := widgets.ToneWarning, about+".no"
			if got == settings.PermissionOn {
				tone, said = widgets.ToneSuccess, about+".yes"
			}
			p.tell(tone, kit.Msg(said), kit.Text{}, nil)
		})
	})}
	return row
}

func deviceSentence(ctx context.Context, lasting settings.Permission, offline string) string {
	key := "web.settings.device.lasting."
	switch lasting {
	case settings.PermissionOn:
		key += "on"
	case settings.PermissionOff:
		key += "off"
	case settings.PermissionRefused:
		key += "refused"
	default:
		key += "none"
	}
	first := i18n.T(ctx, key)
	switch offline {
	case "yes", "notYet", "noRoom", "failed", "never":
		return i18n.T(ctx, "web.settings.device.sentence", i18n.Str("lasting", first), i18n.Str("offline", i18n.T(ctx, "web.settings.device.offline."+offline)))
	}
	return i18n.T(ctx, "web.settings.device.only", i18n.Str("lasting", first))
}

func (p *page) copyRow(ctx context.Context, kept settings.Copy, all settings.Safety) design.Row {
	row := design.Row{ID: kept.ID, Title: message(ctx, "copy."+string(kept.Why), kept.Count)}
	row.Detail = i18n.T(ctx, "web.settings.copy.of", design.Named("name", kept.Workspace), i18n.Str("at", design.Moment(ctx, kept.At, all.Today)))
	save := p.saveFile(func(ctx context.Context) (settings.File, error) { return p.area.CopyFile(ctx, kept.ID) })
	if !all.CanEdit {
		row.Menu = []widgets.MenuEntry{{ID: "save", Label: kit.Msg("web.settings.copy.save"), OnSelect: save}}
		return row
	}
	row.Actions = []widgets.Action{button("back-"+kept.ID, "web.settings.restore.back", func() { p.goBack(kept.ID) })}
	row.ActionLabels = []kit.Text{actionOf(ctx, row.Actions[0].Label, row.Title)}
	row.Menu = []widgets.MenuEntry{
		{ID: "save", Label: kit.Msg("web.settings.copy.save"), OnSelect: save},
		{ID: "delete", Label: kit.Msg("web.settings.copy.delete"), Tone: widgets.ToneDanger, OnSelect: func() {
			p.act(kit.Msg("web.settings.copy.deleted"), func(ctx context.Context) error { return p.area.RemoveCopy(ctx, kept.ID) }, nil)
		}},
	}
	return row
}

// goBack puts a copy in place. The kernel keeps what was there, so there is a way back again.
func (p *page) goBack(id string) {
	var before settings.Copy
	p.act(kit.Text{}, func(ctx context.Context) (err error) {
		before, err = p.area.GoBack(ctx, id)
		return err
	}, func() { p.offerBack(kit.Msg("web.settings.restore.went"), &before) })
}

// offerBack says what was replaced, with a way back to it when a copy was kept.
func (p *page) offerBack(done kit.Text, kept *settings.Copy) {
	if kept == nil {
		p.say(done, kit.Text{}, nil)
		return
	}
	p.say(done, kit.Msg("web.settings.restore.back"), func() { p.goBack(kept.ID) })
}

func (p *page) exportRow(ctx context.Context, kind settings.ExportKind) design.Row {
	key := "web.settings.export." + string(kind)
	row := design.Row{ID: string(kind), Title: i18n.T(ctx, key), Detail: i18n.T(ctx, key+".text"), Actions: []widgets.Action{
		button("save-"+string(kind), "web.settings.export.save", p.saveFile(func(ctx context.Context) (settings.File, error) { return p.area.Export(ctx, kind) })),
	}}
	row.ActionLabels = []kit.Text{actionOf(ctx, row.Actions[0].Label, row.Title)}
	return row
}

// backupDraft is encrypted unless a person decides otherwise.
type backupDraft struct {
	Protect           bool
	Passphrase, Again string
}

func (p *page) backup(ctx context.Context, now settings.Safety, close func()) h.Node {
	return ask(ctx, p, question[backupDraft]{
		text:    []kit.Text{kit.Lit(message(ctx, "backup.what", now.Here.Workspaces, i18n.Str("inside", amounts(ctx, now.Here))))},
		initial: backupDraft{Protect: true}, save: kit.Msg("web.settings.backup.save"), slow: kit.Msg("web.editor.slow.backup"), close: close, fields: backupFields,
		do: func(saving context.Context, draft backupDraft) error {
			if draft.Protect {
				trimmed := strings.TrimSpace(draft.Passphrase)
				if trimmed == "" {
					return errors.New(i18n.T(saving, "web.settings.backup.passphrase.empty"))
				}
				if key := passphraseHint(trimmed); key != "" {
					return errors.New(i18n.T(saving, key))
				}
			}
			if !draft.Protect {
				draft.Passphrase = ""
			}
			file, err := p.area.Backup(saving, draft.Passphrase)
			if err != nil {
				return err
			}
			taken, err := p.deliver(saving, file, true)
			if err != nil {
				return err
			}
			done := fileOutcome(taken, "web.settings.backup.saved")
			if taken && draft.Protect {
				done = kit.Msg("web.settings.backup.saved.protected")
			}
			if taken && len(file.Left) > 0 {
				done = kit.Lit(message(ctx, "backup.missing", len(file.Left), design.Named("names", strings.Join(file.Left, i18n.T(ctx, "web.settings.sep")))))
			}
			tone := widgets.ToneSuccess
			if !taken {
				tone = widgets.ToneInfo
			}
			p.tell(tone, done, kit.Text{}, nil)
			return nil
		},
	})
}

func backupFields(model *validate.TypedForm[backupDraft]) []widgets.FormField[backupDraft] {
	open := func(_ *rx.Track, values func(string) string) bool { return values("protect") != "true" }
	first := widgets.Field{
		Name: "passphrase", Kind: widgets.FieldPassword, Label: kit.Msg("web.settings.backup.passphrase"), Help: kit.Msg("web.settings.backup.passphrase.help"),
		Autocomplete: "off", Hidden: open,
		Validate: func(value string, values func(string) string) kit.Text {
			if values("protect") != "true" {
				return kit.Text{}
			}
			trimmed := strings.TrimSpace(value)
			if trimmed == "" {
				return kit.Msg("web.settings.backup.passphrase.empty")
			}
			if key := passphraseHint(trimmed); key != "" {
				return kit.Msg(key)
			}
			return kit.Text{}
		},
	}
	again := widgets.Field{
		Name: "again", Kind: widgets.FieldPassword, Label: kit.Msg("web.settings.again"), Autocomplete: "off", Hidden: open,
		Validate: func(value string, values func(string) string) kit.Text {
			if first := strings.TrimSpace(values("passphrase")); values("protect") == "true" && value == "" && first != "" && passphraseHint(first) != "" {
				return kit.Text{} // one message at a time
			}
			return sameAs("passphrase")(value, values)
		},
	}
	return []widgets.FormField[backupDraft]{
		design.SwitchInput(model, widgets.Field{Name: "protect", Label: kit.Msg("web.settings.backup.protect"), Help: kit.Msg("web.settings.backup.protect.help")},
			func(d backupDraft) bool { return d.Protect }, func(d *backupDraft, v bool) { d.Protect = v }),
		design.TextInput(model, first, func(d backupDraft) string { return d.Passphrase }, func(d *backupDraft, v string) { d.Passphrase = v }),
		design.TextInput(model, again, func(d backupDraft) string { return d.Again }, func(d *backupDraft, v string) { d.Again = v }),
	}
}

// passphraseHint is the message for a passphrase that would be refused, or nothing.
func passphraseHint(text string) string {
	switch settings.PassphraseProblem(text) {
	case settings.ProblemPassphrase:
		return "web.settings.backup.passphrase.short"
	case settings.ProblemPassphraseEasy:
		return "web.settings.backup.passphrase.easy"
	}
	return ""
}

// sameAs refuses a secret that was typed differently the second time.
func sameAs(other string) func(string, func(string) string) kit.Text {
	return func(value string, values func(string) string) kit.Text {
		if value != values(other) {
			return kit.Msg("web.settings.again.differs")
		}
		return kit.Text{}
	}
}

// checks lists what is odd in the records, each with the way to put it right.
func (p *page) checks(ctx context.Context, canEdit bool, close func()) h.Node {
	data, renewing := design.Read(ctx, p.area.Checks), design.NewCommand(ctx)
	return design.Record(ctx, design.RecordOpts{Sections: []design.Section{{Title: kit.Msg("web.settings.check.found"), Body: func(ctx context.Context) h.Node {
		return design.Load(ctx, design.LoadOpts[[]settings.Finding]{
			Data: data, Lines: 3, Empty: func(found []settings.Finding) bool { return len(found) == 0 },
			EmptyView: &widgets.EmptyOpts{Title: kit.Msg("web.settings.check.fine"), Text: kit.Msg("web.settings.check.fine.text"), HeadingLevel: 3},
			View: func(ctx context.Context, now rx.Getter[[]settings.Finding]) h.Node {
				return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.check.found"), Plain: true, Rows: func(t *rx.Track) []design.Row {
					var rows []design.Row
					for _, found := range now(t) {
						row := design.Row{ID: found.ID, Title: found.Name, Href: found.Href, Detail: message(ctx, "check."+string(found.Kind), found.Count)}
						if found.Wrong != nil {
							row.Title, row.Detail = wrong.Sentence(ctx, *found.Wrong), ""
							row.Actions = p.renew(*found.Wrong, canEdit, renewing)
						}
						if found.Kind.Calm() {
							row.Title, row.Detail = row.Detail, ""
						}
						if row.Title == "" {
							row.Title = i18n.T(ctx, "web.settings.check.noName")
						}
						rows = append(rows, row)
					}
					return rows
				}})
			},
		})
	}}}})
}

// renew offers to put the usual choice in place of a saved one that nobody can read.
func (p *page) renew(thing settings.Wrong, canEdit bool, do *design.Command) []widgets.Action {
	if !canEdit || thing.Kind != settings.WrongSaved {
		return nil
	}
	return []widgets.Action{{ID: "renew-" + thing.ID, Label: kit.Msg("web.settings.check.renew"), Variant: kit.Outline, Busy: do.IsBusy, OnClick: func() {
		do.Run(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) { return p.then(p.area.Renew(ctx, thing.ID)) }, Done: kit.Msg("web.settings.check.renewed")})
	}}}
}
