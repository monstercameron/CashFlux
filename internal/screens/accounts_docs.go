// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"log/slog"
	"strings"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/docfile"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// This file holds the account-documents drawer (statements, contracts, titles and
// payoff letters) and the expiry-reminder date taken on attach. A document references a
// stored domain.Artifact, the same blob store receipts and goal images use, through
// domain.AccountDocRef. The drawer holds only the metadata and the join; the bytes live
// once in the artifact store.

// attachPickGuard is how long a second attach click is ignored after the file picker opens. The
// picker reports nothing when it is cancelled, so the guard is a short window rather than a flag
// that would have to be cleared by an event that may never come.
const attachPickGuard = time.Second

// lastAttachPick is when the file picker was last opened for an attachment.
var lastAttachPick time.Time

// renewalTask is the wording of the task that reminds of a document that runs out.
func renewalTask() accounts.RenewalTask {
	return accounts.RenewalTask{
		Title: func(document string) string {
			if document == "" {
				return uistate.T("accounts.renewalUnnamed")
			}
			return uistate.T("accounts.renewalTitle", document)
		},
		Notes: uistate.T("accounts.renewalNotes"),
	}
}

// attachAccountDoc checks the renewal date, opens the file picker (PDF or image), and keeps the
// chosen file with the account. onDone runs after it worked, so the caller can clear its inputs; a
// failure is told in a notice and leaves them untouched.
func attachAccountDoc(accountID, label, expiryISO string, onDone func()) {
	app := appstate.Default
	if app == nil {
		return
	}
	var renews time.Time
	if day := strings.TrimSpace(expiryISO); day != "" {
		var err error
		if renews, err = time.Parse(time.DateOnly, day); err != nil {
			uistate.PostNotice(uistate.T("accounts.documentExpiryInvalid"), true)
			return
		}
	}
	now := time.Now()
	if now.Sub(lastAttachPick) < attachPickGuard {
		return
	}
	lastAttachPick = now
	draft := accounts.DocumentDraft{AccountID: accountID, FileID: kernel.NewID(), Label: label, Renews: renews}
	pickFile("application/pdf,image/*", func(name, mime string, data []byte) {
		draft.Name, draft.MIME, draft.Data = name, mime, data
		// The file store is IndexedDB, which only answers once this FileReader
		// callback has returned; waiting for it here would freeze the page.
		go func() {
			var err error
			if draft.Kept, err = app.KeepFile(draft.FileID, mime, data); err != nil {
				slog.Error("keep account document", "account", accountID, "err", err)
				uistate.PostNotice(uistate.T("accounts.documentFailed"), true)
				return
			}
			if !changeAccounts(func(ctx context.Context, api accounts.API) error {
				_, err := api.AttachDocument(ctx, draft, renewalTask())
				return err
			}) {
				app.DropFile(draft.FileID)
				return
			}
			uistate.PostNotice(uistate.T("accounts.documentAttached"), false)
			if onDone != nil {
				onDone()
			}
		}()
	})
}

// removeAccountDoc takes a document off an account.
func removeAccountDoc(accountID, fileID string) {
	app := appstate.Default
	if app == nil {
		return
	}
	// Removing the file waits on IndexedDB, so it runs outside the click callback.
	go func() {
		var removed accounts.RemovedDocument
		if !changeAccounts(func(ctx context.Context, api accounts.API) (err error) {
			removed, err = api.RemoveDocument(ctx, accountID, fileID, renewalTask())
			return err
		}) {
			return
		}
		if removed.FileUnused {
			app.DropFile(fileID)
		}
		uistate.PostNotice(uistate.T("accounts.documentRemoved"), false)
	}()
}

// docBlobRevokeDelay is how long an opened document's object URL stays valid; the
// new tab has loaded it well within this window.
const docBlobRevokeDelay = time.Minute

// inlineMIME lists the media types a browser may render in a tab. Anything else is downloaded
// instead, so a stored file cannot run script on the app's own origin.
var inlineMIME = map[string]bool{
	"application/pdf": true,
	"image/png":       true,
	"image/jpeg":      true,
	"image/gif":       true,
	"image/webp":      true,
}

// openAccountDocument opens a stored document. A type on the inline allowlist opens in a new tab;
// any other type downloads with its original name. The object URL is built here, when the link is
// activated, so no document is encoded while the list renders. Chrome blocks top-frame navigation
// to data URLs, so the bytes go through a Blob. A document whose file is missing, or a tab that the
// browser blocks, is reported in a notice.
func openAccountDocument(artifactID string) {
	app := appstate.Default
	if app == nil {
		return
	}
	for _, art := range app.Artifacts() {
		if art.ID != artifactID {
			continue
		}
		if len(art.Bytes) > 0 {
			showDocumentBytes(art, art.Bytes)
			return
		}
		// The bytes live in IndexedDB, which cannot answer inside a click callback.
		// The browser still counts the click when the tab opens a moment later.
		go func() {
			data, err := app.GetBlobForArtifact(art.ID)
			if err != nil {
				slog.Error("read account document", "id", art.ID, "error", err)
			}
			if err != nil || len(data) == 0 {
				uistate.PostNotice(uistate.T("accounts.documentFileMissing"), true)
				return
			}
			showDocumentBytes(art, data)
		}()
		return
	}
	uistate.PostNotice(uistate.T("accounts.documentFileMissing"), true)
}

// showDocumentBytes hands a stored document to the browser: a new tab for an
// allowlisted type, otherwise a download under the original name. Where no new tab opens it is a download too.
func showDocumentBytes(art domain.Artifact, data []byte) {
	mime := docfile.DownloadMIME(art.MIME, data)
	inline := inlineMIME[mime]
	if !inline {
		mime = "application/octet-stream"
	}
	buf := js.Global().Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(buf, data)
	parts := js.Global().Get("Array").New()
	parts.Call("push", buf)
	blob := js.Global().Get("Blob").New(parts, map[string]any{"type": mime})
	urlAPI := js.Global().Get("URL")
	url := urlAPI.Call("createObjectURL", blob)
	time.AfterFunc(docBlobRevokeDelay, func() { urlAPI.Call("revokeObjectURL", url) })
	if !inline {
		downloadBlobURL(url, art.Name)
		return
	}
	win := js.Global().Call("open", url, "_blank")
	if win.IsNull() || win.IsUndefined() {
		// The browser blocks new tabs, or this is the desktop app, which opens none.
		downloadBlobURL(url, art.Name)
		uistate.PostNotice(uistate.T("accounts.documentDownloaded"), false)
		return
	}
	win.Set("opener", nil)
}

// downloadBlobURL saves a blob URL under name through a transient anchor, so the browser downloads it
// rather than rendering it.
func downloadBlobURL(url js.Value, name string) {
	doc := js.Global().Get("document")
	link := doc.Call("createElement", "a")
	link.Set("href", url)
	link.Set("download", name)
	doc.Get("body").Call("appendChild", link)
	link.Call("click")
	doc.Get("body").Call("removeChild", link)
}

// accountDocsDrawerProps configures the per-account documents disclosure.
type accountDocsDrawerProps struct {
	Account domain.Account
}

// accountDocsDrawer renders the documents disclosure for one account row: a toggle naming how many
// documents are filed and, expanded, the dated list (open / remove each) plus an "Attach a
// document" mini-form with an optional label and an optional expiry date. It is its own component,
// so it slots into AccountRow at a stable position without disturbing the row's other toggles. It
// holds the attach form's inputs, so a half-typed label survives a collapse; the body component
// renders only while the disclosure is open, which keeps the artifact lookup off closed rows.
func accountDocsDrawer(props accountDocsDrawerProps) ui.Node {
	a := props.Account
	labelS := ui.UseState("")
	expiryS := ui.UseState("")

	toggleLabel := uistate.T("accounts.documentsSection")
	if n := len(a.DocRefs); n > 0 {
		toggleLabel = uistate.T("accounts.documentsToggleShow", n)
	}
	summary := Span(css.Class(tw.InlineFlex, tw.ItemsCenter, tw.Gap15),
		uiw.Icon(icon.Paperclip, css.Class(tw.ShrinkO, tw.W4, tw.H4)),
		Span(toggleLabel),
	)
	body := ui.CreateElement(accountDocsBody, accountDocsBodyProps{
		Account:   a,
		Label:     labelS.Get(),
		Expiry:    expiryS.Get(),
		SetLabel:  func(v string) { labelS.Set(v) },
		SetExpiry: func(v string) { expiryS.Set(v) },
		Attach: func() {
			attachAccountDoc(a.ID, labelS.Get(), expiryS.Get(), func() {
				labelS.Set("")
				expiryS.Set("")
			})
		},
	})
	return uiw.Disclosure(uiw.DisclosureProps{
		ID: "acct-docs-body-" + a.ID, Summary: summary, Body: body,
		TestID: "acct-docs-toggle-" + a.ID, Class: "acct-docs",
	})
}

// accountDocsBodyProps carries the account and the attach form's state for the open drawer.
type accountDocsBodyProps struct {
	Account   domain.Account
	Label     string
	Expiry    string
	SetLabel  func(string)
	SetExpiry func(string)
	Attach    func()
}

// accountDocsBody is the open drawer: the filed documents as rows, or an empty-state callout, and
// the attach form. It is its own component, so the artifact lookup and the form's hooks run only
// while the drawer is open.
func accountDocsBody(props accountDocsBodyProps) ui.Node {
	a := props.Account
	onExpiry := ui.UseEvent(func(v string) { props.SetExpiry(v) })
	attach := ui.UseEvent(Prevent(props.Attach))

	var view accounts.Documents
	if err := runAccounts(func(ctx context.Context, api accounts.API) (err error) {
		view, err = api.Documents(ctx, a.ID)
		return err
	}); err != nil {
		return uiw.Callout(uiw.CalloutProps{Tone: uiw.CalloutWarn, Body: Span(uistate.KernelProblem(err))})
	}
	rows := make([]ui.Node, 0, len(view.Rows))
	for _, d := range view.Rows {
		label := d.Name
		if label == "" {
			label = uistate.T("accounts.documentUnnamed")
		}
		meta := uistate.T("accounts.documentFiledOn", fmtShortDate(d.FiledOn))
		if !d.Renews.IsZero() {
			meta = uistate.T("accounts.documentMeta", meta, uistate.T("accounts.documentExpiresOn", fmtShortDate(d.Renews)))
		}
		rows = append(rows, WithKey(ui.CreateElement(accountDocRow, accountDocRowProps{
			AccountID: a.ID, ArtifactID: d.FileID, Label: label, Meta: meta, CanOpen: d.CanOpen,
		}), d.FileID))
	}

	return Div(Attr("data-testid", "acct-docs-drawer-"+a.ID),
		If(len(rows) == 0, uiw.Callout(uiw.CalloutProps{Body: Span(uistate.T("accounts.documentsEmpty"))})),
		If(len(rows) > 0, Div(css.Class("rows", tw.Mt1), rows)),
		Div(css.Class(tw.Mt2), Attr("data-testid", "acct-docs-attach-"+a.ID),
			Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap2, tw.ItemsCenter),
				uiw.TextInput(uiw.TextFieldProps{
					Value: props.Label, Placeholder: uistate.T("accounts.documentLabelPh"),
					AriaLabel: uistate.T("accounts.documentLabelField"), OnInput: props.SetLabel, Class: "acct-doc-label",
					Extra: []any{Attr("data-testid", "acct-doc-label-"+a.ID)},
				}),
				Input(css.Class("field"), Type("date"), Attr("data-testid", "acct-doc-expiry-"+a.ID),
					AriaLabel(uistate.T("accounts.documentExpiryField")), Title(uistate.T("accounts.documentExpiryField")), OnInput(onExpiry), uiw.FieldValue(props.Expiry)),
				uiw.ToolButton(uiw.ToolButtonProps{Label: uistate.T("accounts.attachDocument"), TestID: "acct-doc-attach-btn-" + a.ID}, OnClick(attach)),
			),
			P(css.Class("t-caption", tw.TextDim, "acct-docs-hint"), uistate.T("accounts.documentExpiryHint")),
		),
	)
}

// accountDocRowProps carries the data + callback for one filed-document row.
type accountDocRowProps struct {
	AccountID  string
	ArtifactID string
	Label      string
	Meta       string
	CanOpen    bool // false when the referenced artifact's bytes are missing
}

// accountDocRow is one document line in the drawer: its label and date meta, an Open action (when
// the bytes resolved), and Remove. It is its own component so the click hooks stay stable across
// the variable-length document list (never an On* handler inside a loop).
func accountDocRow(props accountDocRowProps) ui.Node {
	remove := ui.UseEvent(Prevent(func() {
		uistate.ConfirmModal(uistate.T("accounts.documentRemoveConfirm"), true, func(ok bool) {
			if ok {
				removeAccountDoc(props.AccountID, props.ArtifactID)
			}
		})
	}))
	open := ui.UseEvent(Prevent(func() { openAccountDocument(props.ArtifactID) }))
	openBtn := uiw.ToolButton(uiw.ToolButtonProps{
		Label: uistate.T("accounts.documentOpen"), AriaLabel: uistate.T("accounts.documentOpenAria", props.Label),
		TestID: "acct-doc-open-" + props.ArtifactID,
	}, OnClick(open))
	removeBtn := uiw.ToolButton(uiw.ToolButtonProps{
		Label: uistate.T("accounts.documentRemove"), AriaLabel: uistate.T("accounts.documentRemoveAria", props.Label),
		TestID: "acct-doc-remove-" + props.ArtifactID,
	}, OnClick(remove))
	actions := []ui.Node{removeBtn}
	if props.CanOpen {
		actions = []ui.Node{openBtn, removeBtn}
	}
	return Div(css.Class("acct-entity"), Attr("data-testid", "acct-doc-row-"+props.ArtifactID),
		uiw.EntityRow(uiw.EntityRowProps{Title: props.Label, Meta: []string{props.Meta}, Actions: actions}),
	)
}
