// SPDX-License-Identifier: MIT

// Package goals is the page that says what a household's goals need this month. page.go holds the
// page, look.go what its address asks for, answer.go what it says first, list.go the goals, places.go
// the accounts they are in, drawer.go what opens beside them, and the copy files the wording.
package goals

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// page is the page while it is open.
type page struct {
	area goals.API
	// read reads a photo from the files of the household. Without it no goal shows or takes one.
	read   ReadPhoto
	rc     *router.Context
	look   rx.Getter[look]
	data   *design.Data[sheet]
	opened *design.Data[record]
	do     *design.Command
	trial  *trial
	// folded holds the parts of the list that were folded or unfolded by hand.
	folded *rx.Signal[map[string]bool]
}

// sheet is what the kernel returned, with what it was asked for. While another view loads, the page
// keeps showing the one before.
type sheet struct {
	look look
	goals.Page
}

// WithPhotos returns the page on the goals area, for a household that keeps photos in its files. A nil
// photos leaves them out.
func WithPhotos(photos ReadPhoto) func(goals.API) router.PageFunc {
	return func(area goals.API) router.PageFunc { return build(area, photos) }
}

func build(area goals.API, photos ReadPhoto) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &page{area: area, read: photos, rc: rc, look: lookAt(rc), do: design.NewCommand(ctx), folded: rx.NewEqual(map[string]bool{}, nil)}
		p.data = design.ReadBy(ctx, p.look, func(ctx context.Context, asked look) (sheet, error) {
			out, err := area.Page(ctx, asked.view)
			return sheet{asked, out}, err
		})
		p.trial = p.tries(ctx)
		p.opened = design.ReadBy(ctx, func(t *rx.Track) panel { return panelAt(rc, t) }, p.record)
		aside := panel{verb: design.OpenKey, id: asideID}
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Keys:     map[string]func(){design.KeyAdd: func() { p.start() }},
				Title:    kit.Msg("web.goals.title"),
				Scope:    p.members,
				Main:     &widgets.Action{ID: "aside", Label: kit.Msg("web.goals.aside"), Href: aside.href(), Attrs: []h.Item{kit.Msg("web.goals.title.aside").Attr(ctx, "aria-label")}},
				MainWhen: p.canSetAside,
				MoreFn:   p.more,
				ViewOnly: func(t *rx.Track) bool { s, ok := p.data.Get(t); return ok && !s.CanEdit },
				Opening:  func(t *rx.Track) *design.Opening { s, _ := p.data.Get(t); return p.opening(ctx, s) },
				Body: func(ctx context.Context) h.Node {
					return design.Load(ctx, design.LoadOpts[sheet]{Data: p.data, Lines: 7, View: p.evidence})
				},
			}),
			p.drawer(ctx),
		)
	}
}

func (p *page) canSetAside(t *rx.Track) bool {
	s, _ := p.data.Get(t)
	return s.CanEdit && s.CanSetAside
}

// start opens what people do here most: setting money aside, or without a goal adding one.
func (p *page) start() {
	switch s := p.data.Peek(); {
	case !s.CanEdit || panelAt(p.rc, rx.Untracked()) != panel{}:
	case s.CanSetAside:
		p.show(panel{verb: design.OpenKey, id: asideID})
	default:
		p.show(panel{verb: design.OpenKey, id: design.OpenNew})
	}
}

// members chooses whose goals the page shows. Goals of nobody in particular are a choice too.
func (p *page) members(ctx context.Context) h.Node {
	shared := kit.Msg("web.goals.shared").Getter(ctx)
	return design.MemberFilter(ctx, p.rc, func(t *rx.Track) []design.MemberChoice {
		s, _ := p.data.Get(t)
		if len(s.Members) == 0 {
			return nil
		}
		out := make([]design.MemberChoice, len(s.Members), len(s.Members)+1)
		for i, member := range s.Members {
			out[i] = design.MemberChoice(member)
		}
		return append(out, design.MemberChoice{ID: goals.Household, Name: shared(t)})
	})
}

// more are the things people do here a few times a year.
func (p *page) more(t *rx.Track) []widgets.MenuEntry {
	s, ok := p.data.Get(t)
	if !ok {
		return nil
	}
	var out []widgets.MenuEntry
	open := func(when bool, id, key string) {
		if when {
			out = append(out, widgets.MenuEntry{ID: id, Label: kit.Msg("web.goals." + key), OnSelect: func() { p.show(panel{verb: design.OpenKey, id: id}) }})
		}
	}
	open(s.CanEdit, design.OpenNew, "add")
	open(s.CanEdit && s.CanOrder, orderID, "order")
	open(s.CanEdit && s.CanSetAside, roundUpsID, "roundups")
	if s.CanEdit {
		out = append(out, widgets.MenuEntry{Separator: true})
	}
	toggle := func(id, key, word string, on rx.Getter[bool]) {
		out = append(out, widgets.MenuEntry{ID: id, Label: kit.Msg("web.goals." + key), Checked: on, OnSelect: func() {
			if on(rx.Untracked()) {
				word = ""
			}
			p.put(map[string]string{id: word, accountKey: ""})
		}})
	}
	toggle(groupKey, "byAccount", byAccount, func(t *rx.Track) bool { return p.look(t).places })
	if s.HasFinished {
		toggle(archivedKey, "finished.show", "1", func(t *rx.Track) bool { return p.look(t).view.Finished })
	}
	return out
}
