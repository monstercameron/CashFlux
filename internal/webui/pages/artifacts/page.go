// SPDX-License-Identifier: MIT

// Package artifacts is the page that keeps files: where a receipt or a contract is, and whether it
// can still be opened.
package artifacts

import (
	"context"
	"slices"
	"sync/atomic"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address that are not the design language's own.
const (
	showKey    = "show"
	sortKey    = "sort"
	attachKey  = "attach"
	editKey    = "edit"
	restoreKey = "restore"
	removeKey  = "remove"
	kindKey    = "kind"
)

// more is how many files the page shows at first, and how many "Show more" adds.
const more = 20

// files is one opened page.
type files struct {
	area    artifacts.API
	rc      *router.Context
	page    *design.Data[artifacts.Page]
	open    *design.Data[opened]
	limit   *rx.Signal[int]
	checked *rx.Signal[int]
	// checkStarted makes sure the background damage check runs once after the list loads.
	checkStarted atomic.Bool
	change       *design.Command
	// pointed is the kind of file that is pointed at, in the picture or in the list.
	pointed *rx.Signal[string]
	// narrow is a window in which a button would take a line of its own in every row.
	narrow rx.Getter[bool]
}

type pageKey struct {
	view    artifacts.View
	checked int
}

// Page returns the page on the area.
func Page(area artifacts.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		f := &files{area: area, rc: rc, limit: rx.New(more), checked: rx.New(0), change: design.NewCommand(ctx), pointed: rx.New(""), narrow: observers.MatchMedia(ctx, ds.BelowMD)}
		f.page = design.ReadBy(ctx, func(t *rx.Track) pageKey {
			return pageKey{view: f.view(t), checked: f.checked.Get(t)}
		}, func(readCtx context.Context, k pageKey) (artifacts.Page, error) {
			out, err := area.Page(readCtx, k.view)
			if err == nil && !out.Opening.Closed && out.Opening.Files > 0 && k.view.Show != artifacts.ShowBroken && f.checkStarted.CompareAndSwap(false, true) {
				// Run the content integrity check on the page context after the list is returned so opening /artifacts does not read up to 16 MiB first.
				app.Go(ctx, func(bgCtx context.Context) {
					checked, checkErr := area.Page(bgCtx, artifacts.View{Show: artifacts.ShowBroken})
					if checkErr == nil && bgCtx.Err() == nil && (checked.Opening.Broken != out.Opening.Broken || !slices.Equal(checked.Alerts, out.Alerts)) {
						f.checked.Update(func(n int) int { return n + 1 })
					}
				})
			}
			return out, err
		})
		f.open = design.ReadBy(ctx, f.fileID, f.readFile)
		add := widgets.Action{ID: "add", Label: kit.Msg("web.artifacts.add"), OnClick: f.goTo(design.OpenKey, design.OpenNew)}
		// An empty page has the same button in its middle.
		inHead := func(t *rx.Track) bool { p, _ := f.page.Get(t); return canAdd(p) && p.Opening.Files > 0 }
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Keys: map[string]func(){design.KeyAdd: func() {
					if inHead(rx.Untracked()) && f.drawerKey(rx.Untracked()) == "" {
						add.OnClick()
					}
				}},
				Title: kit.Msg("web.artifacts.title"), Main: &add, MainWhen: inHead,
				Drop:     &design.DropOpts{PickFilesOpts: f.adding("web.artifacts.drop"), When: func(t *rx.Track) bool { p, _ := f.page.Get(t); return canAdd(p) }},
				ViewOnly: func(t *rx.Track) bool { p, ok := f.page.Get(t); return ok && !p.CanEdit },
				Opening: func(t *rx.Track) *design.Opening {
					p, _ := f.page.Get(t)
					return opening(ctx, p)
				},
				Body: func(ctx context.Context) h.Node {
					empty := &widgets.EmptyOpts{Title: kit.Msg("web.artifacts.empty.title"), Text: kit.Msg("web.artifacts.empty.text"), HeadingLevel: 2}
					return design.Load(ctx, design.LoadOpts[artifacts.Page]{
						Data: f.page, Lines: 6, View: f.body,
						Empty: func(p artifacts.Page) bool {
							empty.Actions = nil
							if canAdd(p) {
								empty.Actions = []widgets.Action{add}
							}
							return p.Opening.Files == 0
						},
						EmptyView: empty,
					})
				},
			}),
			f.drawer(ctx),
		)
	}
}

// canAdd reports that there is somebody who may add files and a place to keep them.
func canAdd(p artifacts.Page) bool { return p.CanEdit && !p.Opening.Closed }

func (f *files) view(t *rx.Track) artifacts.View {
	return artifacts.View{
		Search: f.rc.Query(t, design.SearchKey), Show: artifacts.Show(f.rc.Query(t, showKey)),
		Kind: artifacts.Kind(f.rc.Query(t, kindKey)), Sort: artifacts.Sort(f.rc.Query(t, sortKey)), Limit: f.limit.Get(t),
	}
}

// goTo returns a press that opens something named in the address.
func (f *files) goTo(key, value string) func() {
	return func() { f.rc.SetQuery(key, value, router.WithScroll(false)) }
}

// opening says how many files there are, whether they can be opened, and how many could go.
func opening(ctx context.Context, p artifacts.Page) *design.Opening {
	o := p.Opening
	if o.Files == 0 {
		return nil
	}
	size := design.Figure("size", design.Bytes(ctx, o.Bytes), design.Plain)
	count := func(tone design.Tone) design.Part {
		return design.Figure("files", countOf(ctx, o.Files), tone)
	}
	answer := design.SayCount("web.artifacts.answer", o.Files, count(design.Plain), size)
	switch {
	case o.Closed:
		answer = design.Say("web.artifacts.answer.closed", count(design.Plain))
	case o.Broken == o.Files:
		answer = design.SayCount("web.artifacts.answer.none", o.Files, count(design.Bad))
	case o.Broken > 0:
		some := i18n.T(ctx, "web.artifacts.answer.broken", design.Count("broken", o.Broken), design.Count("files", o.Files))
		answer = design.SayCount("web.artifacts.answer.some", o.Broken, design.Figure("broken", some, design.Bad))
	}
	sentences := []design.Sentence{answer}
	if not := o.Elsewhere + o.NotHere; not > 0 {
		if o.Broken == 0 { // otherwise what is wrong comes first
			sentences = nil
		}
		sentences = append(sentences, away(o))
	}
	out := &design.Opening{Answer: append(sentences, unused(ctx, o))}
	if o.Elsewhere+o.NotHere > 0 && o.Elsewhere+o.NotHere < o.Files {
		out.Links = append(out.Links, widgets.Action{ID: "away", Label: kit.Msg("web.artifacts.answer.away.show"), Href: "?" + showKey + "=" + string(artifacts.ShowElsewhere)})
	}
	if o.Unused > 0 && o.Unused < o.Files {
		out.Links = append(out.Links, widgets.Action{ID: "unused", Label: kit.Msg("web.artifacts.unused.show"), Href: "?" + showKey + "=" + string(artifacts.ShowUnused)})
	}
	for _, alert := range p.Alerts {
		out.Attention = append(out.Attention, attention(ctx, alert))
	}
	return out
}

// away says how many files are on another device. When nobody can tell that of some of them, it only says that
// they are not here.
func away(o artifacts.Opening) design.Sentence {
	key, count := "web.artifacts.answer.elsewhere", o.Elsewhere+o.NotHere
	if o.NotHere > 0 {
		key = "web.artifacts.answer.notHere"
	}
	if o.Files == 1 {
		return design.Say(key + ".only")
	}
	return design.SayCount(key, count, design.Figure("files", design.CountText(o.Files), design.Plain))
}

// unused says what may go.
func unused(ctx context.Context, o artifacts.Opening) design.Sentence {
	switch o.Unused {
	case 0:
		return design.SayCount("web.artifacts.unused.none", o.Files)
	case o.Files:
		return design.SayCount("web.artifacts.unused.all", o.Files)
	}
	if o.UnusedBytes == 0 { // they take up nothing here
		return design.SayCount("web.artifacts.unused.away", o.Unused)
	}
	return design.SayCount("web.artifacts.unused", o.Unused, design.Word("size", design.Bytes(ctx, o.UnusedBytes)))
}

func attention(ctx context.Context, alert artifacts.Alert) design.Attention {
	out := design.Attention{ID: string(alert.Kind), Tone: design.Bad, Action: widgets.Action{ID: "show", Label: kit.Msg("web.artifacts.alert.show")}}
	if alert.Kind == artifacts.AlertFull {
		out.Tone, out.Text = design.Watch, design.Say("web.artifacts.alert.full")
		out.Action.Label, out.Action.Href = kit.Msg("web.artifacts.alert.largest"), "?"+sortKey+"="+string(artifacts.SortSize)
		return out
	}
	out.Text = design.SayCount("web.artifacts.alert."+string(alert.Kind), alert.Count, design.Word("file", nameOf(ctx, alert.Name)))
	out.Action.Href = "?" + showKey + "=" + string(artifacts.ShowBroken)
	if alert.FileID != "" {
		out.Action.Href = openHref(alert.FileID)
	}
	return out
}

// nameOf returns the name of a file, or words for one that has none.
func nameOf(ctx context.Context, name string) string {
	if name == "" {
		return i18n.T(ctx, "web.artifacts.unnamed")
	}
	return name
}
