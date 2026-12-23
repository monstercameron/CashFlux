// SPDX-License-Identifier: MIT

package specimen

import (
	"context"
	"encoding/base64"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The parts for settings, files and making things.
func toolParts() []part {
	return []part{
		{"topics", "An index beside its topics", topicsPage},
		{"files", "Showing and printing files", filesPage},
		{"workbench", "A list, a thing and its settings", workbench},
	}
}

func topicsPage(ctx context.Context, _ *router.Context) h.Node {
	erase := rx.New(false)
	topic := func(id, title, summary string, body func(context.Context) h.Node) design.Topic {
		return design.Topic{ID: id, Title: kit.Lit(title), For: kit.Lit("For everyone in the household."), Summary: rx.Const(summary), Body: body}
	}
	backup := topic("topics-backup", "Backup and files", "41 days ago", func(ctx context.Context) h.Node { return dangers(ctx, erase) })
	backup.Tone = rx.Const(design.Watch)
	return h.Fragment(
		design.Page(ctx, design.PageOpts{
			Title:   kit.Lit("Settings"),
			Opening: rx.Const(&design.Opening{Answer: []design.Sentence{design.Written(design.Word("", "Your last backup is from "), design.Figure("", "Nov 10", design.Watch), design.Word("", "."))}}),
			Topics: &design.TopicsOpts{Label: kit.Lit("Settings"), Groups: []design.TopicGroup{
				{Title: kit.Lit("How we count"), Topics: []design.Topic{
					topic("topics-money", "Currencies", "US dollar, 2 rates", moneySettings),
					topic("topics-calendar", "Calendar", "Weeks from Sunday", moneySettings),
				}},
				{Title: kit.Lit("Your data"), Topics: []design.Topic{backup}},
			}},
		}),
		design.ConfirmName(ctx, design.ConfirmNameOpts{
			Open: erase, Title: kit.Lit("Erase this device"), Text: kit.Lit("This removes 2 workspaces and 9 accounts from this device. The copy on the server stays."),
			Button: kit.Lit("Erase this device"), Name: rx.Const("Home"), Do: func() {},
			Other: &widgets.Action{ID: "backup", Label: kit.Lit("Save a backup first"), Variant: kit.Secondary},
		}),
	)
}

func moneySettings(ctx context.Context) h.Node {
	cents := rx.New(true)
	return h.Fragment(
		design.SettingList(ctx, kit.Lit("Amounts"),
			design.Setting{ID: "base", Label: kit.Lit("Main currency"), Help: kit.Lit("Totals on every page are shown in it."), Reading: rx.Const("US dollar"), Action: &widgets.Action{ID: "base", Label: kit.Lit("Change"), Variant: kit.Secondary}},
			design.Setting{ID: "cents", Label: kit.Lit("Show cents"), Control: func(ctx context.Context) h.Node {
				return kit.Switch(ctx, kit.SwitchOpts{Common: kit.Common{AriaLabel: kit.Lit("Show cents")}, On: cents})
			}}),
		design.SettingList(ctx, kit.Lit("Keys"), keySettings()...),
	)
}

func keySettings() []design.Setting {
	var out []design.Setting
	for _, key := range design.Shortcuts() {
		out = append(out, design.Setting{ID: key.Keys, Label: key.Does, Control: func(ctx context.Context) h.Node { return kit.Kbd(ctx, kit.KbdOpts{Keys: key.Keys}) }})
	}
	return out
}

func dangers(ctx context.Context, open *rx.Signal[bool]) h.Node {
	return design.SettingList(ctx, kit.Lit("Start over"), design.Setting{
		ID: "erase", Label: kit.Lit("Erase this device"), Help: kit.Lit("The copy on the server stays."),
		Action: &widgets.Action{ID: "erase", Label: kit.Lit("Erase"), Variant: kit.Danger, OnClick: func() { open.Set(true) }},
	})
}

func filesPage(ctx context.Context, _ *router.Context) h.Node {
	receipt := design.PickedFile{Name: "receipt.png", MIME: "image/png", Data: tinyPicture}
	load := func(file design.PickedFile, err error) func(context.Context, string) (design.PickedFile, error) {
		return func(context.Context, string) (design.PickedFile, error) { return file, err }
	}
	page := ctx
	return design.Page(ctx, design.PageOpts{
		Title: kit.Lit("Receipts"),
		More:  []widgets.MenuEntry{{ID: "download", Label: kit.Lit("Download"), OnSelect: func() { _ = design.DownloadFile(page, receipt) }}},
		Main: &widgets.Action{ID: "print", Label: kit.Lit("Print"), OnClick: func() {
			app.Go(page, func(ctx context.Context) { _ = design.Print(ctx) })
		}},
		Drop: &design.DropOpts{PickFilesOpts: design.PickFilesOpts{Label: kit.Lit("Drop to add"), Accept: "image/*", Multiple: true, Add: func(context.Context, string, design.PickedFile) (kernel.Receipt, error) {
			return kernel.Receipt{}, nil
		}}},
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(
				design.FileView(ctx, design.FileViewOpts{ID: "receipt", Name: kit.Lit("A chequered square"), Load: load(receipt, nil)}),
				design.FileView(ctx, design.FileViewOpts{ID: "contract", Name: kit.Lit("A contract"), Load: load(design.PickedFile{MIME: "application/pdf"}, nil)}),
				design.Photo(ctx, design.PhotoOpts{ID: "small", Load: load(receipt, nil)}),
				design.Photo(ctx, design.PhotoOpts{ID: "wide", Load: load(receipt, nil), Wide: true, Name: kit.Lit("A chequered square")}),
			)
		},
	})
}

func workbench(ctx context.Context, rc *router.Context) h.Node {
	return design.Page(ctx, design.PageOpts{Title: kit.Lit("Your tiles"), Body: func(ctx context.Context) h.Node {
		return design.Workbench(ctx, design.WorkbenchOpts{
			Open: func(t *rx.Track) bool { return rc.Query(t, design.OpenKey) != "" }, Close: func() { rc.SetQuery(design.OpenKey, "") },
			Back: kit.Lit("All tiles"), CanvasLabel: kit.Lit("Preview"), InspectorLabel: kit.Lit("Settings"),
			List: func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Tiles"), Rows: rx.Const([]design.Row{
					{ID: "food", Title: "Food by month", Href: "?open=food"}, {ID: "cash", Title: "Cash and savings", Href: "?open=cash"},
				})})
			},
			Canvas: func(ctx context.Context) h.Node {
				return panel(ctx, "Food by month", "The chart stands here, in its frame.")
			},
			Inspector: func(ctx context.Context) h.Node {
				return widgets.Panel(ctx, widgets.PanelOpts{Title: kit.Lit("Settings"), Body: func(ctx context.Context) h.Node {
					return kit.TextField(ctx, kit.TextFieldOpts{Label: kit.Lit("Title"), Value: rx.New("Food by month")})
				}})
			},
		})
	}})
}

// tinyPicture is a chequered PNG.
var tinyPicture, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAGAAAABACAIAAABqVuVZAAAAiklEQVR42u3ZsQkAIAwEQAdxGKdxfxAEO0eITZp4kPoh1z3f9lnh9TnCq5rTAAECBAgQIECAAAECBCgB6OfnX3IAAQIECBAgQIAAAQIEKANIWdXmAQECBAgQIECAAAECZBfT5gEBAgQIECBAgAABAmQXU1YBAQIECBAgQIAAAQIEyC6mzQMCVCznAp4WsoYO9Ik9AAAAAElFTkSuQmCC")
