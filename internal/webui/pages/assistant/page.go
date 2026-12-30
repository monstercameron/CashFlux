// SPDX-License-Identifier: MIT

// Package assistant is the page that answers questions about the money. page.go holds the page,
// look.go what its address asks for, answer.go what it says first, start.go the question box and the
// list of conversations, conversation.go and message.go one conversation, ask.go what a question sets
// off, send.go, review.go and why.go what opens beside it, insights.go and automations.go the other
// two views, words.go how what the kernel says reads, and the copy files the wording.
//
// Nothing is sent to a service here but by send in ask.go, and only after a person pressed.
package assistant

import (
	"context"
	"errors"
	"maps"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// page is the page while it is open.
type page struct {
	area assistant.API
	rc   *router.Context
	do   *design.Command
	// asking runs questions and requests, so that they do not wait for other changes.
	asking *design.Command

	start         *design.Data[assistant.Page]
	found         *design.Data[assistant.Page]
	starter       *design.Data[*assistant.Fact]
	deferFindings bool
	talk          *design.Data[talk]
	insights      *design.Data[assistant.Insights]
	runs          *design.Data[assistant.Automations]

	// draft is what stands in the question box, and means the suggestion it came from.
	draft *rx.Signal[string]
	means *rx.Signal[*assistant.Fact]
	// replaces is the question that is being changed.
	replaces *rx.Signal[string]
	// around holds the question box and the list, for the keys that go there.
	around *h.ElRef
	// coming is the answer that is on its way. comingID changes only when streaming starts or stops.
	coming   *rx.Signal[coming]
	comingID *rx.Memo[string]
	// unsent is the answer whose request was refused, because something changed after it was agreed to.
	unsent *rx.Signal[string]
	// folds are the groups and rows somebody opened or closed.
	folds *rx.Signal[map[string]bool]

	mu   sync.Mutex
	stop context.CancelFunc
}

// talk is the open conversation, or the word that it is gone.
type talk struct {
	id   string
	gone bool
	assistant.Conversation
}

// Page returns the page on the assistant area.
func Page(area assistant.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &page{
			area: area, rc: rc, do: design.NewCommand(ctx), asking: design.NewCommand(ctx),
			draft: rx.New(""), means: rx.New[*assistant.Fact](nil), replaces: rx.New(""), around: &h.ElRef{},
			coming: rx.New(coming{}), unsent: rx.New(""), folds: rx.NewEqual(map[string]bool{}, maps.Equal),
		}
		p.comingID = rx.NewMemo(ctx, func(t *rx.Track) string { return p.coming.Get(t).id })
		p.load(ctx)
		p.watchReturn(ctx)
		rx.OnCleanup(ctx, p.halt) // leaving the page stops the answer
		return h.Fragment(
			h.Div(h.Ref(p.around), design.Page(ctx, design.PageOpts{
				Keys: map[string]func(){
					design.KeyAdd:    func() { p.around.Find("textarea").Focus() },
					design.KeySearch: func() { p.around.Find("input[type=search], input[role=searchbox]").Focus() },
				},
				Title:    kit.Fn(func(t *rx.Track) string { return p.title(ctx, t) }),
				Main:     &widgets.Action{ID: "new", Label: kit.Msg("web.assistant.new"), OnClick: func() { p.goTo(design.OpenKey, "") }},
				MainWhen: p.isOpen,
				MoreFn:   func(t *rx.Track) []widgets.MenuEntry { return p.more(ctx, t) },
				ViewOnly: func(t *rx.Track) bool { s, ok := p.start.Get(t); return ok && !s.CanEdit },
				Opening:  func(t *rx.Track) *design.Opening { return p.opening(ctx, t) },
				Tabs:     p.tabs(ctx),
				TabsWhen: func(t *rx.Track) bool { return !p.isOpen(t) },
				Body:     p.conversationView,
			})),
			p.drawer(ctx),
		)
	}
}

// load reads what the page shows. The other two views wait until somebody looks at them. When the
// area supports splitting off findings, they follow after the first paint so opening stays fast.
func (p *page) load(ctx context.Context) {
	split, canSplit := p.area.(assistant.Opener)
	p.deferFindings = canSplit
	p.start = design.ReadBy(ctx, rx.At(p.rc.Query, wordsKey), func(ctx context.Context, words string) (assistant.Page, error) {
		if canSplit {
			return split.PageWithoutFindings(ctx, assistant.View{Words: words})
		}
		return p.area.Page(ctx, assistant.View{Words: words})
	})
	if canSplit {
		asked := rx.New(false)
		rx.AfterCommit(ctx, func() {
			if ctx.Err() == nil {
				asked.Set(true)
			}
		})
		p.found = design.ReadBy(ctx, asked.Get, func(ctx context.Context, ready bool) (assistant.Page, error) {
			if !ready {
				return assistant.Page{}, nil
			}
			return split.FindingsSummary(ctx)
		})
	}
	p.talk = design.ReadBy(ctx, rx.At(p.rc.Query, design.OpenKey), p.conversation)
	// Latch each secondary tab once opened so switching away and back never wipes loaded data
	// back to a zero value and flashes empty panels on revisit.
	seenInsights, seenRuns := rx.New(p.shows(insightsView)(rx.Untracked())), rx.New(p.shows(automationsView)(rx.Untracked()))
	rx.WatchSync(ctx, func(t *rx.Track) {
		if p.shows(insightsView)(t) && !seenInsights.Peek() {
			seenInsights.Set(true)
		}
		if p.shows(automationsView)(t) && !seenRuns.Peek() {
			seenRuns.Set(true)
		}
	})
	p.insights = design.ReadBy(ctx, seenInsights.Get, func(ctx context.Context, shown bool) (out assistant.Insights, err error) {
		if shown {
			out, err = p.area.Insights(ctx)
		}
		return out, err
	})
	p.runs = design.ReadBy(ctx, seenRuns.Get, func(ctx context.Context, shown bool) (out assistant.Automations, err error) {
		if shown {
			out, err = p.area.Automations(ctx)
		}
		return out, err
	})
	p.prefill(ctx)
}

// reload asks again for everything on screen. A change in the kernel does that by itself; the
// examples of the preview have no kernel behind them.
func (p *page) reload() {
	p.start.Reload()
	if p.found != nil {
		p.found.Reload()
	}
	if p.starter != nil {
		p.starter.Reload()
	}
	p.talk.Reload()
	p.insights.Reload()
	p.runs.Reload()
}

// change runs a command and then calls then, which may be nil.
func (p *page) change(done kit.Text, do func(context.Context) (kernel.Receipt, error), then func()) {
	p.do.Run(design.RunOpts{Do: do, Done: done, Then: func(kernel.Receipt) {
		p.reload()
		if then != nil {
			then()
		}
	}})
}

func (p *page) title(ctx context.Context, t *rx.Track) string {
	if now, ok := p.talk.Get(t); ok && now.ID != "" && now.id == p.rc.Query(t, design.OpenKey) {
		return titled(ctx, now.Title, now.Helper, now.Kept)
	}
	return kit.Msg("web.assistant.title").Getter(ctx)(t)
}

// tabs are the three views while no conversation is open.
func (p *page) tabs(ctx context.Context) *widgets.TabsOpts {
	findingsError := func(t *rx.Track) bool {
		return p.deferFindings && p.found != nil && !p.isOpen(t) && p.view(t) == askView && p.found.Err(t) != nil
	}
	starterError := func(t *rx.Track) bool {
		return p.starter != nil && !p.isOpen(t) && p.view(t) == askView && p.starter.Err(t) != nil
	}
	view := rx.New(p.view(rx.Untracked()))
	rx.WatchSync(ctx, func(t *rx.Track) { view.Set(p.view(t)) })
	return &widgets.TabsOpts{
		Label: kit.Msg("web.assistant.view"), Value: view, PanelInset: widgets.TabPanelInsetNone,
		Tabs: []widgets.Tab{
			{ID: askView, Label: kit.Msg("web.assistant.view.ask"), Body: func(ctx context.Context) h.Node {
				return h.Fragment(
					h.If(starterError, func(ctx context.Context) h.Node {
						err := p.starter.Err(rx.Untracked())
						if errors.Is(err, kernel.ErrNotFound) || errors.Is(err, kernel.ErrInvalid) { // trying again changes nothing
							return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneInfo, Text: kit.Msg("web.assistant.about.gone")})
						}
						return design.LoadFailed(ctx, err, p.starter.Reload)
					}),
					h.If(findingsError, func(ctx context.Context) h.Node {
						return design.LoadFailed(ctx, p.found.Err(rx.Untracked()), p.found.Reload)
					}),
					p.startView(ctx),
				)
			}},
			{ID: insightsView, Label: kit.Msg("web.assistant.view.insights"), Body: func(ctx context.Context) h.Node { return h.If(p.shows(insightsView), p.noticed) }},
			{ID: automationsView, Label: kit.Msg("web.assistant.view.automations"), Body: func(ctx context.Context) h.Node { return h.If(p.shows(automationsView), p.byItself) }},
		},
		OnChange: func(id string) {
			if id == askView {
				id = ""
			}
			p.rc.SetQuery(viewKey, id)
		},
	}
}

// folded reports whether a group or a row hides what is in it. first is how it begins.
func (p *page) folded(t *rx.Track, id string, first bool) bool {
	if folded, chosen := p.folds.Get(t)[id]; chosen {
		return folded
	}
	return first
}

func (p *page) fold(id string, folded bool) {
	next := maps.Clone(p.folds.Peek())
	next[id] = folded
	p.folds.Set(next)
}

// watchReturn returns focus to the conversation's row (or the page heading) when leaving an open
// conversation swaps the Workbench back to the start tabs.
func (p *page) watchReturn(ctx context.Context) {
	wasOpen := p.isOpen(rx.Untracked())
	lastID := p.rc.Query(rx.Untracked(), design.OpenKey)
	rx.WatchSync(ctx, func(t *rx.Track) {
		id := p.rc.Query(t, design.OpenKey)
		if id != "" {
			lastID = id
		}
		now := id != ""
		if now == wasOpen {
			return
		}
		wasOpen = now
		if now {
			return
		}
		target := lastID
		rx.AfterCommit(ctx, func() {
			if target != "" {
				for _, row := range p.around.FindAll("[data-row]") {
					if row.Data("row") == target {
						if link := row.Find(`[data-control="title"]`); link != nil && link.IsConnected() {
							link.Focus()
							return
						}
					}
				}
			}
			if h1 := p.around.Find("h1"); h1 != nil && h1.IsConnected() {
				h1.Focus()
			}
		})
	})
}
