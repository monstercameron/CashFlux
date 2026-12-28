// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// accepted are the kinds of file the picker offers. The kernel says what it can read.
const accepted = ".csv,.txt,.ofx,.qfx,.xlsx,.pdf,image/*"

// adding takes files, in the drawer or in the field on the page.
type adding struct {
	*list
	// ctx lasts as long as the drawer or the field.
	ctx context.Context
	// onPage: it is the field on the page, so that Back returns to the list.
	onPage bool
	// sayErrors reports read failures in a persistent toast when no inline message box is visible (shared files on phones).
	sayErrors bool
	// smart: the drawer was opened for Smart+ reading, so every file leads to the send step.
	smart   bool
	onPlain func()
	onDone  func(documents.Outcome, int)
	payment string
	account *rx.Signal[string]
	keep    *rx.Signal[bool]
	text    *rx.Signal[string]
	// reading is the name of the file being read, wrong what went wrong, and again tries that once more.
	reading *rx.Signal[string]
	done    *rx.Signal[int]
	total   *rx.Signal[int]
	busy    *rx.Signal[bool]
	wrong   *rx.Signal[[]string]
	again   []chosen
	cancel  atomic.Pointer[context.CancelFunc]
	runID   atomic.Uint64
}

// chosen is one file with the id of its import, which stays the same when it is tried again.
type chosen struct {
	id     string
	name   string
	fileID string
	mime   string
	bytes  func(context.Context) ([]byte, error)
}

// adding draws the drawer. With a fileID it reads that file from Files at once.
func (l *list) adding(ctx context.Context, fileID string) h.Node {
	file := chosen{id: kernel.NewID(), fileID: fileID}
	return h.Key(l.canAdd, func(ctx context.Context, can canAdd) h.Node {
		switch {
		case can != canRead:
			return cannotAdd(ctx, can, "account")
		case fileID != "":
			a := l.newAdding(ctx, l.isSmart(rx.Untracked()))
			rx.After(ctx, 0, func() { a.read([]chosen{file}) })
			return a.draw(ctx)
		}
		return h.Key(l.isSmart, func(ctx context.Context, smart bool) h.Node { return l.newAdding(ctx, smart).draw(ctx) })
	})
}

// canAdd says whether files can be read here, or what is in the way.
type canAdd string

const (
	canRead   canAdd = ""
	onlyLooks canAdd = "viewer"
	noAccount canAdd = "account"
)

func (l *list) canAdd(t *rx.Track) canAdd {
	switch page, _ := l.data.Get(t); {
	case !page.CanEdit:
		return onlyLooks
	case len(page.Accounts) == 0:
		return noAccount
	}
	return canRead
}

func cannotAdd(ctx context.Context, why canAdd, buttonID string) h.Node {
	if why == onlyLooks {
		return design.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx)})
	}
	return design.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: kit.Msg("web.documents.none.account"), Actions: []widgets.Action{
		{ID: buttonID, Label: kit.Msg("web.documents.none.account.do"), Href: "/accounts?open=new"},
	}})
}

// page is what the list has now: accounts to choose from, limits, and whether the service can be asked.
func (a *adding) page(t *rx.Track) documents.Page { page, _ := a.data.Get(t); return page }

func (a *adding) draw(ctx context.Context) h.Node {
	if !a.smart {
		return stack(ctx, "", a.message, a.where, a.drop, a.photo, a.paste, help)
	}
	return stack(ctx, "", a.smartLead, a.serviceNotice, a.plainLink, a.message, a.where, a.drop, a.photo, a.paste, help)
}

func (a *adding) smartLead(ctx context.Context) h.Node {
	return h.P(kit.Msg("web.documents.smart.lead").Node(ctx))
}

func (a *adding) serviceNotice(context.Context) h.Node {
	return h.Key(func(t *rx.Track) documents.Blocked { return a.page(t).ServiceBlocked }, blockedNotice)
}

func blockedNotice(ctx context.Context, why documents.Blocked) h.Node {
	if why == "" {
		return h.Fragment()
	}
	o := widgets.AlertOpts{Common: kit.Common{ID: "smart-blocked"}, Tone: widgets.ToneWarning, Text: kit.Msg("web.documents.send.blocked." + string(why))}
	switch why {
	case documents.BlockedKey:
		o.Actions = []widgets.Action{{ID: "key", Label: kit.Msg("web.documents.send.addKey"), Variant: kit.Secondary, Href: aiSettings}}
	case documents.BlockedOffline:
	default:
		o.Actions = []widgets.Action{{ID: "setup", Label: kit.Msg("web.documents.send.settings"), Variant: kit.Secondary, Href: aiSettings}}
	}
	return design.Notice(ctx, o)
}

func (a *adding) plainLink(ctx context.Context) h.Node {
	return design.TextLink(ctx, widgets.Action{
		ID: "plain-import", Label: kit.Msg("web.documents.smart.plain"),
		OnClick: func() {
			if a.onPlain != nil {
				a.onPlain()
				return
			}
			a.replace(smartKey, "")
		},
	})
}

func (l *list) newAdding(ctx context.Context, smart bool) *adding {
	return &adding{
		list: l, ctx: ctx, smart: smart, account: rx.New(l.rc.PeekQuery(accountKey)), keep: rx.New(false), text: rx.New(""),
		reading: rx.New(""), done: rx.New(0), total: rx.New(0), busy: rx.New(false),
		wrong: rx.NewEqual([]string(nil), nil),
	}
}

// field takes files on the page itself, where there is room to drop one. The file says which account
// it is for, or that becomes a question.
func (l *list) field(ctx context.Context) h.Node {
	phone := observers.MatchMedia(ctx, ds.BelowMD)
	return h.If(func(t *rx.Track) bool {
		page, ok := l.data.Get(t)
		return ok && !phone(t) && page.CanEdit && len(page.Accounts) > 0
	}, func(ctx context.Context) h.Node {
		a := l.newAdding(ctx, false)
		a.onPage = true
		a.account.Set("")
		return stack(ctx, widgets.GapSM, a.message, func(ctx context.Context) h.Node { return a.target(ctx, "drop-here") })
	})
}

// step changes the address: from the page as a step for Back, from the drawer in its place.
func (a *adding) step(words ...string) {
	if a.onPage {
		a.open(words...)
		return
	}
	a.replace(words...)
}

// message says what is being read and what could not be. What a person chose stays either way.
func (a *adding) message(context.Context) h.Node {
	return h.Fragment(
		h.If(a.busy.Get, func(ctx context.Context) h.Node {
			label := kit.Fn(func(t *rx.Track) string {
				name := fileName(ctx, a.reading.Get(t))
				total := a.total.Get(t)
				if total > 1 {
					return i18n.T(ctx, "web.documents.reading.of", i18n.Int("number", min(a.done.Get(t)+1, total)), design.Count("total", total), i18n.Str("file", name))
				}
				return i18n.T(ctx, "web.documents.reading", i18n.Str("file", name))
			})
			return stack(ctx, widgets.GapXS,
				func(ctx context.Context) h.Node {
					return design.Notice(ctx, widgets.AlertOpts{
						Common: kit.Common{ID: "reading-notice"}, Live: true, Text: label,
						Actions: []widgets.Action{{ID: "cancel-read", Label: kit.Msg("web.documents.cancel"), Variant: kit.Secondary, OnClick: a.stop}},
					})
				},
				func(ctx context.Context) h.Node {
					return kit.Progress(ctx, kit.ProgressOpts{
						Common:          kit.Common{ID: "reading-progress"},
						Label:           label,
						IndeterminateFn: func(t *rx.Track) bool { return a.total.Get(t) <= 1 },
						Value:           func(t *rx.Track) float64 { return float64(a.done.Get(t)) },
						Max:             float64(max(1, a.total.Peek())),
						Status:          kit.ProgressStatusActive,
					})
				},
			)
		}),
		h.Key(func(t *rx.Track) string {
			switch {
			case a.busy.Get(t) || len(a.wrong.Get(t)) == 0:
				return ""
			case len(a.again) == 0:
				return "refused"
			}
			return "failed"
		}, func(ctx context.Context, state string) h.Node {
			if state == "" {
				return h.Fragment()
			}
			o := widgets.AlertOpts{Common: kit.Common{ID: "wrong"}, Tone: widgets.ToneDanger, Live: true, Text: kit.Fn(func(t *rx.Track) string { return strings.Join(a.wrong.Get(t), " ") })}
			if state == "failed" {
				o.Actions = []widgets.Action{{ID: "again", Label: kit.Msg("web.load.retry"), Variant: kit.Secondary, OnClick: func() { a.read(a.again) }}}
			}
			return design.Notice(ctx, o)
		}),
	)
}

// where is asked before the file, because reading begins as soon as there is one.
func (a *adding) where(ctx context.Context) h.Node {
	return kit.Select(ctx, kit.SelectOpts{
		Common: kit.Common{ID: "for", Disabled: a.busy.Get}, Label: kit.Msg("web.documents.for"), Value: a.account,
		OptionsFn: func(t *rx.Track) []kit.Option {
			return append([]kit.Option{{Label: kit.Msg("web.documents.for.file")}}, choices(a.page(t).Accounts)...)
		},
	})
}

func (a *adding) drop(ctx context.Context) h.Node {
	return stack(ctx, widgets.GapSM, func(ctx context.Context) h.Node {
		return kit.Switch(ctx, kit.SwitchOpts{Common: kit.Common{ID: "keep", Disabled: a.busy.Get}, Label: kit.Msg("web.documents.keep"), On: a.keep})
	}, func(ctx context.Context) h.Node { return a.target(ctx, "drop") })
}

func (a *adding) target(ctx context.Context, id string) h.Node {
	return widgets.FileDrop(ctx, widgets.FileDropOpts{
		Common: kit.Common{ID: id, Disabled: a.busy.Get}, Title: kit.Msg("web.documents.drop"), Prompt: kit.Msg("web.documents.drop.kinds"), Accept: accepted, Compact: true,
		Multiple: true, MaxFiles: a.page(rx.Untracked()).Limits.Files, MaxFileBytes: a.page(rx.Untracked()).Limits.Bytes,
		OnFiles: func(files []device.File) { a.take(files) }, OnReject: func(refused []kit.FileRejection) { a.refused(ctx, refused) },
	})
}

func (a *adding) photo(ctx context.Context) h.Node {
	return kit.FileField(ctx, kit.FileFieldOpts{
		Common: kit.Common{ID: "photo", Disabled: a.busy.Get}, Label: kit.Msg("web.documents.photo.label"), Prompt: kit.Msg("web.documents.photo"), Accept: "image/*", Capture: "environment",
		MaxFileBytes: a.page(rx.Untracked()).Limits.Bytes,
		OnFiles:      func(files []device.File) { a.take(files) }, OnReject: func(refused []kit.FileRejection) { a.refused(ctx, refused) },
	})
}

func (a *adding) paste(ctx context.Context) h.Node {
	return kit.Disclosure(ctx, kit.DisclosureOpts{Common: kit.Common{ID: "paste"}, Quiet: true, Summary: kit.Msg("web.documents.paste"), Body: func(ctx context.Context) h.Node {
		return stack(ctx, widgets.GapSM, func(ctx context.Context) h.Node {
			return kit.TextField(ctx, kit.TextFieldOpts{Common: kit.Common{ID: "text"}, Label: kit.Msg("web.documents.paste.label"), Value: a.text, Multiline: true, Rows: 6, NoSpellcheck: true})
		}, func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: "read", Disabled: func(t *rx.Track) bool { return a.busy.Get(t) || strings.TrimSpace(a.text.Get(t)) == "" }},
				Label:  kit.Msg("web.documents.paste.do"), Variant: kit.Secondary, OnClick: func() {
					text := a.text.Peek()
					a.read([]chosen{{id: kernel.NewID(), mime: "text/plain", bytes: func(context.Context) ([]byte, error) { return []byte(text), nil }}})
				},
			})
		})
	}})
}

func help(ctx context.Context) h.Node {
	return kit.Disclosure(ctx, kit.DisclosureOpts{Common: kit.Common{ID: "help"}, Quiet: true, Summary: kit.Msg("web.documents.help"), Body: func(ctx context.Context) h.Node {
		return h.P(kit.Msg("web.documents.help.text").Node(ctx))
	}})
}

func (a *adding) refused(ctx context.Context, files []kit.FileRejection) {
	texts := make([]string, len(files))
	for i, file := range files {
		texts[i] = why(ctx, kernel.Problem{Code: documents.ProblemSize, Args: []any{file.File.Name, a.page(rx.Untracked()).Limits.Bytes}})
		if file.Code == kit.FileTooMany {
			texts = []string{i18n.T(ctx, "web.documents.bad.many", i18n.Int("limit", a.page(rx.Untracked()).Limits.Files))}
			break
		}
	}
	a.again = nil
	a.wrong.Set(texts)
}

func (a *adding) take(files []device.File) {
	if len(files) == 0 {
		return
	}
	list := make([]chosen, len(files))
	for i, file := range files {
		list[i] = chosen{id: kernel.NewID(), name: file.Name, mime: file.Type, bytes: file.Bytes}
	}
	a.read(list)
}

// stop cancels the active file read and clears the progress state without altering what the user chose.
func (a *adding) stop() {
	a.runID.Add(1)
	if fn := a.cancel.Swap(nil); fn != nil {
		(*fn)()
	}
	a.busy.Set(false)
	a.reading.Set("")
	a.done.Set(0)
	a.total.Set(0)
}

// read reads one file after the other. One that fails does not hold up the others.
func (a *adding) read(files []chosen) {
	if a.busy.Peek() || len(files) == 0 {
		return
	}
	id := a.runID.Add(1)
	readCtx, cancel := context.WithCancel(a.ctx)
	a.cancel.Store(&cancel)
	a.busy.Set(true)
	a.done.Set(0)
	a.total.Set(len(files))
	a.wrong.Set(nil)
	payment := a.payment
	if a.rc != nil {
		payment = a.rc.PeekQuery(paymentKey)
	}
	account, keep := a.account.Peek(), a.keep.Peek()
	smart := a.smart && len(files) == 1
	app.Go(a.ctx, func(ctx context.Context) {
		defer cancel()
		defer func() {
			if a.runID.Load() == id {
				a.cancel.Store(nil)
			}
		}()
		var texts []string
		var failed []chosen
		var last documents.Outcome
		for i, file := range files {
			if i > 0 {
				timer := time.NewTimer(time.Millisecond) // with 0 the browser would get no turn
				select {
				case <-readCtx.Done():
					timer.Stop()
					return
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
			if readCtx.Err() != nil || ctx.Err() != nil || a.runID.Load() != id {
				return
			}
			a.reading.Set(file.name)
			outcome, err := a.readOne(readCtx, file, documents.File{Name: file.name, MIME: file.mime, FileID: file.fileID, AccountID: account, TransactionID: payment, Keep: keep, Smart: smart})
			if errors.Is(err, context.Canceled) || readCtx.Err() != nil || ctx.Err() != nil || a.runID.Load() != id {
				return // cancelled or drawer closed; no partial file is committed
			}
			a.done.Set(i + 1)
			if err != nil {
				texts, failed = append(texts, failure(ctx, err)), append(failed, file)
				continue
			}
			last = outcome
		}
		if readCtx.Err() != nil || ctx.Err() != nil || a.runID.Load() != id {
			return
		}
		a.again = failed
		a.wrong.Set(texts)
		a.busy.Set(false)
		if a.refresh != nil {
			a.refresh()
		}
		if len(failed) == 0 {
			a.lead(ctx, last, len(files))
		} else if a.sayErrors {
			a.say(ctx, kit.Lit(strings.Join(texts, " ")))
		}
	})
}

func (a *adding) readOne(ctx context.Context, file chosen, as documents.File) (documents.Outcome, error) {
	if file.bytes != nil {
		data, err := file.bytes(ctx)
		if err != nil {
			return documents.Outcome{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "file", Code: documents.ProblemDamaged, Args: []any{file.name}}}}
		}
		as.Data = data
	}
	return a.area.Read(ctx, file.id, as)
}

// sayOthers says that a file became more imports than the one that is shown.
func sayOthers(ctx context.Context, outcome documents.Outcome) {
	key := "web.documents.others"
	if outcome.Sheets {
		key = "web.documents.others.sheets"
	}
	if n := outcome.Others; n > 0 {
		design.Use(ctx).Toasts.Show(widgets.Toast{ID: "others", Text: kit.Lit(i18n.Plural(ctx, key, float64(n), design.Count("count", n)))})
	}
}

// lead goes to what was read: the one file, or the list when there were several.
func (a *adding) lead(ctx context.Context, outcome documents.Outcome, files int) {
	if !outcome.Known.IsZero() {
		day := design.Day(ctx, outcome.Known, a.page(rx.Untracked()).Today)
		design.Use(ctx).Toasts.Show(widgets.Toast{ID: "known", Text: kit.Lit(i18n.T(ctx, "web.documents.again", i18n.Str("day", day)))})
	}
	// Of a file that was read before, the others may be finished.
	if files == 1 && outcome.Known.IsZero() {
		sayOthers(ctx, outcome)
	}
	if a.onDone != nil {
		a.onDone(outcome, files)
		return
	}
	switch {
	case files > 1:
		if !a.onPage {
			a.close()
		}
	case outcome.Finished:
		a.step(smartKey, "", fileKey, "", accountKey, "", paymentKey, "", design.OpenKey, outcome.ImportID)
	case outcome.NeedsService, outcome.ServiceToo, a.smart:
		a.step(design.OpenKey, "", smartKey, "", fileKey, "", accountKey, "", paymentKey, "", sendKey, outcome.ImportID)
	default:
		a.goTo(reviewKey, outcome.ImportID)
	}
}
