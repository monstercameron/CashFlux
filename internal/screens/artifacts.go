// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strings"
	"sync/atomic"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel"
	files "github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// filesRead is what the kernel said about the files. It has to ask the browser, so a screen gets it after
// it is drawn, never while it is.
type filesRead struct {
	page files.Page
	err  error
	done bool
}

// useFiles reads the newest files again after every change to the household.
func useFiles(limit int) filesRead {
	read := ui.UseState(filesRead{})
	app := appstate.Default
	rev := uistate.UseDataRevision().Get()
	seqRef := ui.UseRef((*atomic.Uint64)(nil))
	if seqRef.Get() == nil {
		seqRef.Set(&atomic.Uint64{})
	}
	ui.UseEffect(func() func() {
		seq := seqRef.Get()
		reqID := seq.Add(1)
		ctx, cancel := context.WithCancel(context.Background())
		var queue renderQueue
		current := func() bool {
			return ctx.Err() == nil && seq.Load() == reqID && appstate.Default == app
		}
		go func() {
			next := filesRead{done: true}
			host, err := uistate.Kernel()
			if err == nil {
				next.page, err = host.Artifacts.Page(ctx, files.View{Limit: limit})
			}
			next.err = err
			if !current() {
				return
			}
			queue.post(func() {
				if current() {
					read.Set(next)
				}
			})
		}()
		return func() {
			seq.Add(1)
			cancel()
			queue.close()
		}
	}, app, rev, limit)
	return read.Get()
}

const filesAtOnce = 20

// Artifacts is the Files screen: what the household keeps, what each file belongs to, and adding, renaming,
// downloading and deleting them. The kernel decides all of it.
//
// Route: /artifacts.
func Artifacts() ui.Node {
	if appstate.Default == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}
	limit := ui.UseState(filesAtOnce)
	read := useFiles(limit.Get())
	add := ui.UseEvent(Prevent(func() { pickFileLimited("", files.MaxBytes, fileTooLarge, addFile) }))
	more := ui.UseEvent(Prevent(func() { limit.Set(limit.Get() + filesAtOnce) }))

	page := read.page
	var body ui.Node
	switch {
	case read.err != nil:
		body = P(css.Class("empty"), Attr("role", "alert"), uistate.KernelProblem(read.err))
	case !read.done:
		body = P(css.Class("empty"), Attr("role", "status"), uistate.T("artifacts.reading"))
	case page.Opening.Files == 0:
		body = P(css.Class("empty"), uistate.T("artifacts.empty"))
	default:
		body = Fragment(
			MapKeyed(page.Groups, func(g files.Group) any { return g.Month.Unix() }, fileGroup),
			If(page.Left > 0, Button(css.Class("btn"), Type("button"), Attr("data-testid", "artifacts-more"), OnClick(more), uistate.T("artifacts.more", page.Left))),
		)
	}
	action := Button(css.Class("btn btn-primary"), Type("button"), Attr("data-testid", "artifact-add"), OnClick(add), uistate.T("artifacts.add"))
	return Div(css.Class("bento bento-vault"),
		rptTile("vault-list", "1 / span 4",
			rptSection("sec-vault-list", uistate.T("artifacts.title"), action, Fragment(
				If(read.done && read.err == nil, P(css.Class("muted"), Attr("data-testid", "vault-takeaway"), filesOpening(page))),
				body,
			))),
	)
}

// filesOpening says how many files there are, what they take up, and what needs attention.
func filesOpening(page files.Page) string {
	o := page.Opening
	if o.Files == 0 {
		return uistate.T("artifacts.addHint", files.MaxBytes/1_000_000)
	}
	said := []string{uistate.TN("artifacts.countOne", "artifacts.count", o.Files, artifacts.HumanSize64(o.Bytes))}
	switch {
	case o.Closed:
		said = append(said, uistate.T("kernel.noFiles"))
	case o.Broken > 0:
		said = append(said, uistate.TN("artifacts.brokenOne", "artifacts.broken", o.Broken))
	}
	if page.Space.Nearly {
		said = append(said, uistate.T("artifacts.nearlyFull"))
	}
	if page.Space.MayVanish {
		said = append(said, uistate.T("artifacts.mayVanish"))
	}
	return strings.Join(said, " ")
}

func fileTooLarge(int, int) {
	uistate.PostNotice(uistate.T(files.ProblemTooLarge, files.MaxBytes/1_000_000), true)
}

// addFile keeps a file. It waits for the browser, so it must leave the callback of the picker first.
func addFile(name, mime string, data []byte) {
	go func() {
		host, err := uistate.Kernel()
		var receipt kernel.Receipt
		if err == nil {
			receipt, err = host.Artifacts.Add(context.Background(), files.Draft{FileID: kernel.NewID(), Upload: files.Upload{Name: name, MIME: mime, Data: data}})
		}
		if err != nil {
			uistate.PostNotice(uistate.KernelProblem(err), true)
			return
		}
		uistate.PostKernelUndo(uistate.T("artifacts.added"), receipt)
	}()
}

func fileGroup(g files.Group) ui.Node {
	month := uistate.T("artifacts.undated")
	if !g.Month.IsZero() {
		month = g.Month.Format("January 2006")
	}
	return Div(
		Div(css.Class("act-day", tw.FontDisplay), month),
		Div(css.Class("rows"), MapKeyed(g.Rows, func(row files.Row) any { return row.ID },
			func(row files.Row) ui.Node { return ui.CreateElement(fileRow, fileRowProps{Row: row}) })),
	)
}

type fileRowProps struct{ Row files.Row }

// fileRow is one file with its actions. It is a component of its own, so that its hooks stay in place.
func fileRow(props fileRowProps) ui.Node {
	row := props.Row
	picture := useFilePicture(row)
	rename := ui.UseEvent(Prevent(func() { uistate.SetArtifactEdit(row.ID) }))
	download := ui.UseEvent(Prevent(func() {
		go func() {
			got, err := fileContents(row.ID)
			if err != nil {
				uistate.PostNotice(uistate.KernelProblem(err), true)
				return
			}
			downloadBytes(got.Name, got.MIME, got.Data)
		}()
	}))
	remove := ui.UseEvent(Prevent(func() {
		host, err := uistate.Kernel()
		var receipt kernel.Receipt
		if err == nil {
			receipt, err = host.Artifacts.Remove(context.Background(), []string{row.ID})
		}
		if err != nil {
			uistate.PostNotice(uistate.KernelProblem(err), true)
			return
		}
		uistate.PostKernelUndo(uistate.T("artifacts.deleted"), receipt)
	}))

	name := row.Name
	if name == "" {
		name = uistate.T("artifacts.unnamed")
	}
	facts := []string{uistate.T("artifacts.kind." + string(row.Kind)), artifacts.HumanSize64(row.Bytes)}
	switch row.State {
	case files.Missing, files.Damaged:
		facts[1] = uistate.T("artifacts.state." + string(row.State))
	}
	if !row.Added.IsZero() {
		facts = append(facts, uistate.LoadPrefs().FormatDate(row.Added))
	}
	return Div(css.Class("row"),
		Div(css.Class("row-main", tw.Flex, tw.ItemsCenter),
			If(picture != "", Img(Attr("src", picture), Attr("alt", ""), css.Class(tw.W10, tw.H10, tw.ObjectCover, tw.Rounded, tw.Mr2))),
			Div(
				Div(css.Class("row-desc"), Attr("data-testid", "artifact-name"), name),
				Div(css.Class("row-meta"), Attr("data-testid", "artifact-refs"), fileUse(row)),
				Div(css.Class("row-meta"), strings.Join(facts, " · ")),
			),
		),
		Button(css.Class("btn", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"), OnClick(rename),
			uiw.Icon(icon.Pencil, css.Class(tw.ShrinkO, tw.W4, tw.H4)), Span(uistate.T("artifacts.renameTitle"))),
		uiw.KebabMenu(uiw.KebabMenuProps{
			ID: "artifact-menu-" + row.ID, AriaLabel: uistate.T("artifacts.menuAria"), ToggleTestID: "artifact-menu-btn-" + row.ID,
			Items: []ui.Node{
				Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"), Attr("data-testid", "artifact-download-"+row.ID), OnClick(download), uistate.T("artifacts.download")),
				Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"), Attr("data-testid", "artifact-delete-"+row.ID), OnClick(remove), uistate.T("action.delete")),
			},
		}),
	)
}

// fileUse says what a file belongs to.
func fileUse(row files.Row) string {
	if row.Use == nil {
		return uistate.T("artifacts.use.nothing")
	}
	said := uistate.T("artifacts.use."+string(row.Use.Kind), row.Use.Name)
	if row.Use.Kind == files.ForImport { // it has no name
		said = uistate.T("artifacts.use.import")
	}
	if row.MoreUses > 0 {
		said += " " + uistate.T("artifacts.use.more", row.MoreUses)
	}
	return said
}

func fileContents(id string) (files.Contents, error) {
	host, err := uistate.Kernel()
	if err != nil {
		return files.Contents{}, err
	}
	return host.Artifacts.Contents(context.Background(), id)
}

// useFilePicture returns the address of a picture once it is read, or "".
func useFilePicture(row files.Row) string {
	type shown struct{ id, url string }
	got := ui.UseState(shown{})
	app := appstate.Default
	seqRef := ui.UseRef((*atomic.Uint64)(nil))
	if seqRef.Get() == nil {
		seqRef.Set(&atomic.Uint64{})
	}
	wanted := row.Kind == files.Picture && row.State == files.Here
	ui.UseEffect(func() func() {
		if !wanted {
			return nil
		}
		seq := seqRef.Get()
		reqID := seq.Add(1)
		ctx, cancel := context.WithCancel(context.Background())
		var queue renderQueue
		current := func() bool {
			return ctx.Err() == nil && seq.Load() == reqID && appstate.Default == app
		}
		go func() {
			contents, err := fileContents(row.ID)
			if err != nil || !current() {
				return
			}
			next := shown{row.ID, artifacts.DataURL(contents.MIME, contents.Data)}
			queue.post(func() {
				if current() {
					got.Set(next)
				}
			})
		}()
		return func() {
			seq.Add(1)
			cancel()
			queue.close()
		}
	}, app, row.ID, row.Bytes, wanted)
	if now := got.Get(); wanted && now.id == row.ID {
		return now.url
	}
	return ""
}

// ArtifactRenameFormProps drives the rename form in the shell's modal.
type ArtifactRenameFormProps struct {
	ArtifactID string
	OnDone     func()
}

// ArtifactRenameForm renames one file. It reads the file when it opens, so it notices when the file changes
// meanwhile.
func ArtifactRenameForm(props ArtifactRenameFormProps) ui.Node {
	file := ui.UseState(files.File{})
	errS := ui.UseState("")
	nameS := ui.UseState("")
	app := appstate.Default
	seqRef := ui.UseRef((*atomic.Uint64)(nil))
	if seqRef.Get() == nil {
		seqRef.Set(&atomic.Uint64{})
	}
	onName := ui.UseEvent(func(v string) { nameS.Set(v) })
	ui.UseEffect(func() func() {
		seq := seqRef.Get()
		reqID := seq.Add(1)
		ctx, cancel := context.WithCancel(context.Background())
		var queue renderQueue
		current := func() bool {
			return ctx.Err() == nil && seq.Load() == reqID && appstate.Default == app
		}
		go func() {
			host, err := uistate.Kernel()
			var read files.File
			if err == nil {
				read, err = host.Artifacts.File(ctx, props.ArtifactID)
			}
			if !current() {
				return
			}
			queue.post(func() {
				if !current() {
					return
				}
				if err != nil {
					errS.Set(uistate.KernelProblem(err))
					return
				}
				file.Set(read)
				nameS.Set(read.Name)
			})
		}()
		return func() {
			seq.Add(1)
			cancel()
			queue.close()
		}
	}, app, props.ArtifactID)
	saveRename := ui.UseEvent(Prevent(func() {
		host, err := uistate.Kernel()
		if err == nil {
			_, err = host.Artifacts.Rename(context.Background(), props.ArtifactID, nameS.Get(), file.Get().Stamp)
		}
		if err != nil {
			errS.Set(uistate.KernelProblem(err))
			return
		}
		if props.OnDone != nil {
			props.OnDone()
		}
	}))
	ready := file.Get().ID != ""
	fieldID := "artifact-rename-" + props.ArtifactID
	ui.UseEffect(func() func() {
		focusByID(fieldID)
		return nil
	}, ready)

	return Form(css.Class("form-grid"), Attr("id", "artifact-rename-form"), OnSubmit(saveRename),
		If(ready, labeledField(uistate.T("artifacts.renameLabel"),
			Input(css.Class("field"), Attr("id", fieldID), Attr("aria-label", uistate.T("artifacts.renameLabel")), OnInput(onName), Attr("data-testid", "artifact-rename-input"), uiw.FieldValue(nameS.Get())))),
		If(errS.Get() != "", P(css.Class("notice-danger"), Attr("role", "alert"), errS.Get())),
	)
}
