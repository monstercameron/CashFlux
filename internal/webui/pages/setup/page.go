// SPDX-License-Identifier: MIT

// Package setup is the page that helps a new household start: one question at a time, each of which
// can be left for later.
//
// The first question is the account people pay from, together with the currency. One amount is enough
// for an answer: what can be spent, which every bill after it makes more true.
//
// page.go holds the frame and which step is open, answer.go what the page says first, steps.go what a
// step shows and form.go what the forms share. accounts.go, regular.go, categories.go and
// people.go are the steps themselves, and overview.go the page once nothing is left to ask.
package setup

import (
	"context"
	"fmt"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const (
	viewKey = "view"
	path    = "/setup"
	home    = "/"
	backup  = "/settings?view=data&open=backup"
)

// guide is the open page.
type guide struct {
	area     Area
	rc       *router.Context
	data     *design.Data[setup.Page]
	accounts *design.Data[accounts.Page]
	spend    *design.Data[dashboard.Spendable]
	change   *design.Command
	// first is the step the page opened with. An answer changes Page.Next, and the page must not jump
	// to the next question before the person has seen what became of this one.
	first *rx.Signal[*setup.Step]
	// saved counts the forms that were saved here, so that the next one starts blank.
	saved *rx.Signal[int]
}

// Page returns the page. Steps without the commands that add what they ask for lead nowhere, so
// there is no page until steps is an Area.
func Page(steps setup.API) router.PageFunc {
	area, ok := steps.(Area)
	if !ok {
		return nil
	}
	return func(ctx context.Context, rc *router.Context) h.Node {
		view := setup.View{Languages: device.PreferredLanguages(ctx)}
		g := &guide{
			area: area, rc: rc, change: design.NewCommand(ctx), first: rx.New[*setup.Step](nil), saved: rx.New(0),
			data: design.Read(ctx, func(ctx context.Context) (setup.Page, error) { return area.Page(ctx, view) }),
		}
		needAccounts := func(t *rx.Track) bool {
			page, ok := g.data.Get(t)
			return ok && asking(page) && g.step(t) == setup.Accounts && stateOf(page, setup.Accounts).Done
		}
		needSpend := func(t *rx.Track) bool {
			page, ok := g.data.Get(t)
			if !ok || !asking(page) {
				return false
			}
			step := g.step(t)
			return step == "" || step == setup.Bills || (step == setup.Accounts && stateOf(page, setup.Accounts).Done)
		}
		g.accounts = design.ReadBy(ctx, needAccounts, func(ctx context.Context, need bool) (accounts.Page, error) {
			if !need {
				return accounts.Page{}, nil
			}
			return area.Accounts(ctx)
		})
		g.spend = design.ReadBy(ctx, needSpend, func(ctx context.Context, need bool) (dashboard.Spendable, error) {
			if !need {
				return dashboard.Spendable{State: dashboard.Unknown}, nil
			}
			return area.Spendable(ctx)
		})
		rx.WatchSync(ctx, func(t *rx.Track) {
			if page, ok := g.data.Get(t); ok && g.first.Peek() == nil {
				g.first.Set(&page.Next)
			}
		})
		return design.Page(ctx, design.PageOpts{
			Keys:    map[string]func(){design.KeyAdd: g.moreHere},
			Title:   kit.Msg("web.setup.title"),
			Scope:   g.menu,
			Step:    g.place,
			Opening: func(t *rx.Track) *design.Opening { return g.opening(ctx, t) },
			Body: func(ctx context.Context) h.Node {
				return design.Load(ctx, design.LoadOpts[setup.Page]{Data: g.data, Lines: 4, View: g.body})
			},
		})
	}
}

// page is where the household stands now.
func (g *guide) page(t *rx.Track) setup.Page { page, _ := g.data.Get(t); return page }

// step is the one that is open, or empty for the overview.
func (g *guide) step(t *rx.Track) setup.Step {
	page, _ := g.data.Get(t)
	if asked := askedWith(setup.Step(g.rc.Query(t, viewKey))); indexOf(page, asked) >= 0 {
		return asked
	}
	if first := g.first.Get(t); first != nil {
		return askedWith(*first)
	}
	return ""
}

// askedWith is the step whose form asks for something. The currency is a field of the first account
// and no question of its own.
func askedWith(step setup.Step) setup.Step {
	if step == setup.Currency {
		return setup.Accounts
	}
	return step
}

// questions are the steps with a form of their own.
func questions(page setup.Page) []setup.StepState {
	return slices.DeleteFunc(slices.Clone(page.Steps), func(s setup.StepState) bool { return askedWith(s.Step) != s.Step })
}

// place names what is on the page, down to which form it is: the form for the next person takes the
// place of the one before. When it changes, the focus goes to the answer. It is empty until
// the steps are known, and on arrival nothing takes the focus.
func (g *guide) place(t *rx.Track) string {
	if !g.data.Ready(t) || g.first.Get(t) == nil {
		return ""
	}
	s := g.shape(t)
	return fmt.Sprint(s.step, s.kind, s.form)
}

func indexOf(page setup.Page, step setup.Step) int {
	return slices.IndexFunc(questions(page), func(s setup.StepState) bool { return s.Step == step })
}

func stateOf(page setup.Page, step setup.Step) setup.StepState {
	if i := indexOf(page, step); i >= 0 {
		return questions(page)[i]
	}
	return setup.StepState{Step: step}
}

func address(step setup.Step) string { return path + "?" + viewKey + "=" + string(step) }

// after is where "Next" and "Skip" lead: the step that follows, or Home after the last one.
func after(page setup.Page, step setup.Step) string {
	if next := following(page, step); next != "" {
		return address(next)
	}
	return home
}

func following(page setup.Page, step setup.Step) setup.Step {
	if all, i := questions(page), indexOf(page, step)+1; i > 0 && i < len(all) {
		return all[i].Step
	}
	return ""
}

// asking reports that the steps can be shown at all: they are the person's own, and theirs to take.
func asking(page setup.Page) bool { return page.CanEdit && !page.Sample && len(page.Steps) > 0 }

// menu says how far the person is and leads to any step. It marks nothing as skipped.
func (g *guide) menu(context.Context) h.Node {
	shown := func(t *rx.Track) int {
		if page, _ := g.data.Get(t); asking(page) {
			return len(questions(page))
		}
		return 0
	}
	return h.Key(shown, func(ctx context.Context, count int) h.Node {
		if count == 0 {
			return h.Fragment()
		}
		label := func(t *rx.Track) string {
			page, _ := g.data.Get(t)
			if place := indexOf(page, g.step(t)) + 1; place > 0 {
				return i18n.T(ctx, "web.setup.step", i18n.Int("place", place), design.Count("count", count))
			}
			return i18n.T(ctx, "web.setup.step.none")
		}
		var entries []widgets.MenuEntry
		for _, state := range questions(g.data.Peek()) {
			entries = append(entries, g.entry(ctx, state.Step))
		}
		entries = append(entries, widgets.MenuEntry{ID: "end", Separator: true},
			widgets.MenuEntry{ID: "leave", Label: kit.Msg("web.setup.leave"), OnSelect: func() { g.rc.Navigate(home) }})
		return design.Menu(ctx, widgets.MenuOpts{Label: kit.Fn(label), Items: entries, Variant: kit.Ghost})
	})
}

func (g *guide) entry(ctx context.Context, step setup.Step) widgets.MenuEntry {
	return widgets.MenuEntry{
		ID: string(step), Radio: true,
		Checked:  func(t *rx.Track) bool { return g.step(t) == step },
		OnSelect: func() { g.rc.Navigate(address(step)) },
		Label: kit.Fn(func(t *rx.Track) string {
			name := i18n.T(ctx, "web.setup."+string(step))
			if page, _ := g.data.Get(t); stateOf(page, step).Done {
				return i18n.T(ctx, "web.setup.step.done", i18n.Str("step", name))
			}
			return name
		}),
	}
}
