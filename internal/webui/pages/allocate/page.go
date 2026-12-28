// SPDX-License-Identifier: MIT

// Package allocate is the page that decides where spare money goes. page.go holds the page,
// answer.go its first sentence, amount.go the question, picture.go where the amount goes, trial.go the
// amount of one place that can be dragged, share.go the button that shares it out, debts.go the question
// whether a goal is there to pay off a debt, places.go the list and one place, aside.go what is beside the list, and rules.go how money is shared.
package allocate

import (
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// What the address says beside the open drawer.
const (
	amountKey  = "amount"
	accountKey = "account"
	memberKey  = "member"
	// fixedKey holds the amounts a person chose, by place, and tryKey the place whose amount can be
	// dragged.
	fixedKey = "set"
	tryKey   = "try"
)

// The drawers that are not about a place.
const (
	openRules  = "rules"
	openPoints = "points"
)

// look is what the address asks for. The amount is text, because only its account says how many
// decimals it has, and so are the amounts that were chosen.
type look struct{ amount, account, member, fixed string }

// sheet is what the kernel returned, with what it was asked. While another amount loads, the page
// keeps showing the one before, and shares out exactly that one. While nobody asks for an amount, it is
// all that can be spared.
type sheet struct {
	look    look
	ask     allocation.Ask
	sources []allocation.Source
	allocation.Plan
}

type page struct {
	area  allocation.API
	debts Debts
	rc    *router.Context
	do    *design.Command
	data  *design.Data[sheet]
	// trial is the place whose amount can be dragged. changed says that the split became another one
	// than the one somebody wanted to share out.
	trial   *trial
	changed *rx.Signal[bool]
	wrong   *rx.Signal[bool]
}

// Page returns the page on the allocation area.
func Page(area allocation.API, debts Debts) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &page{area: area, debts: debts, rc: rc, do: design.NewCommand(ctx), changed: rx.New(false), wrong: rx.New(false)}
		p.data = design.ReadBy(ctx, p.look, p.read)
		p.trial = p.tries(ctx)
		// Whoever changes the question has seen that the split is another one.
		rx.WatchSync(ctx, func(t *rx.Track) {
			p.look(t)
			p.changed.Set(false)
		})
		dock := p.dock(ctx)
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Title:    kit.Msg("web.allocate.title"),
				MoreFn:   p.more,
				ViewOnly: func(t *rx.Track) bool { s, ok := p.data.Get(t); return ok && !s.CanEdit },
				Opening:  func(t *rx.Track) *design.Opening { s, _ := p.data.Get(t); return p.opening(ctx, s) },
				Dock:     &dock,
				Body: func(ctx context.Context) h.Node {
					return design.Load(ctx, design.LoadOpts[sheet]{
						Data: p.data, Lines: 5, View: func(ctx context.Context, now rx.Getter[sheet]) h.Node {
							return h.Key(func(t *rx.Track) string {
								s := now(t)
								switch {
								case s.Opening.Case != allocation.CaseEmpty || len(s.Waiting) > 0:
									return "view"
								case s.CanEdit:
									return "empty-edit"
								}
								return "empty-view"
							}, func(ctx context.Context, state string) h.Node {
								if state == "view" {
									return p.view(ctx, now, dock)
								}
								empty := widgets.EmptyOpts{
									Title: kit.Msg("web.allocate.empty.title"), Text: kit.Msg("web.allocate.empty.text"), HeadingLevel: 2,
								}
								if state == "empty-edit" {
									empty.Actions = []widgets.Action{
										{ID: "account", Label: kit.Msg("web.allocate.empty.account"), Href: "/accounts?open=new"},
										{ID: "goal", Label: kit.Msg("web.allocate.empty.goal"), Href: "/goals?open=new", Variant: kit.Outline},
									}
								}
								return design.EmptyState(ctx, empty)
							})
						},
					})
				},
			}),
			p.drawer(ctx),
		)
	}
}

func (p *page) look(t *rx.Track) look {
	return look{p.rc.Query(t, amountKey), p.rc.Query(t, accountKey), p.rc.Query(t, memberKey), p.rc.Query(t, fixedKey)}
}

// waits says that the page shows another amount than the address asks for. An amount that was dragged
// shows at once, so it does not count.
func (p *page) waits(t *rx.Track) bool {
	s, _ := p.data.Get(t)
	now := p.look(t)
	now.fixed = s.look.fixed
	return now != s.look
}

// shown is the sheet with the amount that is being dragged.
func (p *page) shown(t *rx.Track) sheet {
	s, _ := p.data.Get(t)
	if stop, ok := p.trial.trying(t); ok {
		s.Plan = stop.Plan
	}
	return s
}

// read asks for the plan in one call when the address has no amount or picked splits to parse in the
// source account's currency.
func (p *page) read(ctx context.Context, at look) (sheet, error) {
	s := sheet{look: at, ask: allocation.Ask{FromAccountID: at.account, MemberID: at.member, UseAvailable: true}}
	var err error
	if at.amount != "" || at.fixed != "" {
		if s.sources, err = p.area.Sources(ctx, at.member); err != nil {
			return s, err
		}
		if from := s.source(at.account); from != nil {
			s.ask.FromAccountID, s.ask.Fixed = from.AccountID, picked(at.fixed, from.Free.Currency)
			if amount, ok := parse(at.amount, from.Free.Currency); ok {
				s.ask.Amount = &amount
			}
		}
	}
	if s.Plan, err = p.area.Plan(ctx, s.ask); err != nil {
		return s, err
	}
	s.ask.UseAvailable = false
	if len(s.sources) == 0 {
		s.sources = s.Plan.Sources
	}
	if s.ask.Amount == nil && s.Plan.Amount != nil {
		amount := *s.Plan.Amount
		s.ask.Amount = &amount
	}
	if s.Plan.Source != nil {
		s.ask.FromAccountID = s.Plan.Source.AccountID
	}
	return s, nil
}

// source returns the account with this id, else the first, as the kernel does.
func (s sheet) source(id string) *allocation.Source {
	if len(s.sources) == 0 {
		return nil
	}
	return &s.sources[max(0, slices.IndexFunc(s.sources, func(a allocation.Source) bool { return a.AccountID == id }))]
}

// parse reads an amount above zero. Commas may stand between thousands and nowhere else, so that
// "1,50" is not taken for 150, nor "0,125" for 125.
func parse(text, code string) (money.Money, bool) {
	amount, ok := design.PlainAmount(text, code)
	return amount, ok && amount.IsPositive()
}

// written is an amount as the address holds it.
func written(m money.Money) string { return m.Format(currency.Decimals(m.Currency)) }

// picked reads the amounts that were chosen, "goal%3Atrip=150.00&…". Zero is an amount here.
func picked(text, code string) map[string]money.Money {
	places, err := url.ParseQuery(text)
	if err != nil {
		return nil
	}
	out := map[string]money.Money{}
	for id := range places {
		if minor, err := money.ParseMinor(places.Get(id), currency.Decimals(code)); err == nil && minor >= 0 {
			out[id] = money.New(minor, code)
		}
	}
	return out
}

// choosing returns the chosen amounts with another one for a place, or without one for it.
func choosing(text, id string, amount *money.Money) string {
	places, err := url.ParseQuery(text)
	if err != nil {
		places = url.Values{}
	}
	places.Del(id)
	if amount != nil {
		places.Set(id, written(*amount))
	}
	return places.Encode()
}

// put changes words of the address without a step in the history. An empty one goes away.
func (p *page) put(words map[string]string) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for key, value := range words {
		if query.Del(key); value != "" {
			query.Set(key, value)
		}
	}
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithReplace(), router.WithScroll(false))
}

func (p *page) more(*rx.Track) []widgets.MenuEntry {
	return []widgets.MenuEntry{
		{ID: "goals", Label: kit.Msg("web.allocate.more.goals"), OnSelect: func() { p.rc.Navigate("/goals") }},
		{ID: "ask", Label: kit.Msg("web.allocate.ask"), OnSelect: func() { p.rc.Navigate("/assistant?about=allocate") }},
		{ID: "studio", Label: kit.Msg("web.allocate.more.studio"), OnSelect: func() { p.rc.Navigate("/studio") }},
	}
}

type drawing func(context.Context, rx.Getter[sheet]) h.Node

// whenAllOut draws a part only while every place is left out, or only while not. Then the places to
// bring back are what the page is about, and stand where the others would.
func whenAllOut(all bool, draw drawing) drawing {
	return func(_ context.Context, now rx.Getter[sheet]) h.Node {
		return h.If(func(t *rx.Track) bool { return (now(t).Opening.Case == allocation.CaseLeftOut) == all }, func(ctx context.Context) h.Node { return draw(ctx, now) })
	}
}

// view is what is under the answer: how much, where it goes and the button that shares it out on the
// left, the rest beside it.
func (p *page) view(ctx context.Context, now rx.Getter[sheet], dock design.DockOpts) h.Node {
	stack := func(items ...func(context.Context) h.Node) func(context.Context) h.Node {
		return func(ctx context.Context) h.Node {
			return design.Stacked(ctx, items...)
		}
	}
	part := func(draw drawing) func(context.Context) h.Node {
		return func(ctx context.Context) h.Node { return draw(ctx, now) }
	}
	// The question, the picture and the button come first. The browser gets a turn before each of the
	// others, so that a tap does not wait until all of them are drawn.
	stage := design.NewStage(ctx, design.StageOptions{Initial: 1})
	later := func(at int, draw drawing) func(context.Context) h.Node {
		return func(ctx context.Context) h.Node { return stage.Wrap(ctx, at, 0, part(draw)) }
	}
	return h.Fragment(stage.Listeners(), design.Beside(ctx,
		stack(part(p.question), part(p.picture), func(ctx context.Context) h.Node { return p.share(ctx, now, dock) }, part(p.debtQuestion), later(1, p.places), later(1, whenAllOut(true, p.leftOut))),
		stack(later(2, p.waiting), later(2, whenAllOut(false, p.leftOut)), later(3, p.rules))))
}

// drawer shows what the address opens: the rules or a place. A member who may only look sees the page
// instead of the rules.
func (p *page) drawer(ctx context.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key: func(t *rx.Track) string {
			word := p.rc.Query(t, design.OpenKey)
			s, _ := p.data.Get(t)
			if (word == openRules || word == openPoints) && !s.CanEdit {
				return ""
			}
			return word
		},
		Ready: p.data.Ready,
		Close: p.close,
		Title: func(word string) kit.Text { return p.drawerTitle(ctx, word) },
		Body: func(ctx context.Context, word string, _ func()) h.Node {
			switch word {
			case openRules:
				return p.changeRules(ctx)
			case openPoints:
				return p.changePoints(ctx)
			}
			return p.place(ctx, word)
		},
	})
}

func (p *page) drawerTitle(ctx context.Context, word string) kit.Text {
	switch word {
	case "":
		return kit.Text{} // no drawer has been open yet
	case openRules:
		return kit.Msg("web.allocate.rules")
	case openPoints:
		return kit.Msg("web.allocate.points")
	}
	name := i18n.T(ctx, "web.allocate.list")
	return kit.Fn(func(t *rx.Track) string {
		if now, _ := p.data.Get(t); now.find(word) != nil {
			name = now.find(word).Name // it keeps its name while the drawer slides out
		}
		return name
	})
}

func (p *page) open(word string) { p.rc.SetQuery(design.OpenKey, word, router.WithScroll(false)) }
func (p *page) close()           { design.CloseDrawer(p.rc) }

// run carries out a command that says what it did.
func (p *page) run(done kit.Text, then func(), do func(context.Context) (kernel.Receipt, error)) {
	p.do.Run(design.RunOpts{Do: do, Done: done, Then: func(kernel.Receipt) {
		if then != nil {
			then()
		}
	}})
}
