// SPDX-License-Identifier: MIT

package rules

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// fewSuggestions is how many suggestions stand above the rules until somebody asks for all.
const fewSuggestions = 3

// evidence is the picture, the search and filter, and the rules below them.
func (p *page) evidence(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(context.Context) h.Node { return p.sources(s) },
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return s(t).Count > 0 || len(s(t).Suggestions) > 0 }, func(ctx context.Context) h.Node {
				return design.Filters(ctx, p.rc, design.FiltersOpts{
					Search: kit.Msg("web.rules.search"), KeepSearch: true, Filters: p.filters(ctx),
					Matches: design.Field(p.data, func(s sheet) string { return matchesText(ctx, s) }),
				})
			})
		},
		func(context.Context) h.Node { return p.list(s) },
	}})
}

func (p *page) filters(ctx context.Context) []design.Filter {
	return []design.Filter{{ID: categoryKey, Label: kit.Msg("web.rules.filter.category"), Options: design.Field(p.data, func(s sheet) []kit.Option {
		out := []kit.Option{{Label: kit.Msg("web.rules.filter.any")}}
		return append(out, choices(ctx, s.filterCategories())...)
	})}}
}

// filterCategories combines saved-rule categories with suggestion categories so filtering works
// even before any rule has been saved.
func (s sheet) filterCategories() []rules.Choice {
	seen := make(map[string]bool, len(s.Categories))
	out := make([]rules.Choice, 0, len(s.Categories))
	for _, c := range s.Categories {
		seen[c.ID] = true
		out = append(out, c)
	}
	for _, idea := range s.Suggestions {
		if idea.Category.ID == "" || idea.Category.Gone || seen[idea.Category.ID] {
			continue
		}
		seen[idea.Category.ID] = true
		out = append(out, idea.Category)
	}
	slices.SortFunc(out, func(a, b rules.Choice) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
	return out
}

func (s sheet) matchingSuggestions() []rules.Suggestion {
	if !s.look.filtered() {
		return s.Suggestions
	}
	q := strings.ToLower(strings.TrimSpace(s.look.Search))
	var out []rules.Suggestion
	for _, idea := range s.Suggestions {
		if s.look.CategoryID != "" && idea.Category.ID != s.look.CategoryID {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(idea.Text), q) && !strings.Contains(strings.ToLower(idea.Category.Name), q) {
			continue
		}
		out = append(out, idea)
	}
	return out
}

func matchesText(ctx context.Context, s sheet) string {
	ideas := len(s.matchingSuggestions())
	switch {
	case len(s.Suggestions) == 0:
		return plural(ctx, "matches", s.Matching)
	case s.Count == 0, s.Matching == 0 && ideas > 0:
		return plural(ctx, "matches.suggestions", ideas)
	case ideas > 0:
		return say(ctx, "matches.both",
			design.Named("rules", plural(ctx, "count.rules", s.Matching)),
			design.Named("suggestions", plural(ctx, "count.suggestions", ideas)))
	}
	return plural(ctx, "matches", s.Matching)
}

// choices are records to pick from.
func choices(ctx context.Context, from []rules.Choice) []kit.Option {
	out := make([]kit.Option, len(from))
	for i, choice := range from {
		out[i] = kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name)}
		if choice.Gone {
			out[i].Label = kit.Lit(say(ctx, "gone"))
		}
	}
	return out
}

// found says what there is to list.
type found int

const (
	something found = iota
	nothingYet
	noMatch
)

func (s sheet) found() found {
	switch {
	case s.Count == 0 && len(s.Suggestions) == 0:
		return nothingYet
	case s.look.filtered() && s.Matching == 0 && len(s.matchingSuggestions()) == 0:
		return noMatch
	}
	return something
}

func (p *page) list(s rx.Getter[sheet]) h.Node {
	return h.Key(func(t *rx.Track) found { return s(t).found() }, func(ctx context.Context, now found) h.Node {
		switch now {
		case nothingYet:
			o := widgets.EmptyOpts{HeadingLevel: 2, Title: kit.Msg("web.rules.empty.title"), Text: kit.Msg("web.rules.empty.text")}
			if s(rx.Untracked()).CanEdit {
				o.Actions = []widgets.Action{{ID: "add", Label: kit.Msg("web.rules.add"), OnClick: func() { p.open(panel{verb: openVerb, id: design.OpenNew}) }}}
			}
			return design.EmptyState(ctx, o)
		case noMatch:
			return p.noMatch(ctx, p.filters(ctx))
		}
		ideas := func(t *rx.Track) bool { return len(s(t).matchingSuggestions()) > 0 }
		rulesShown := func(t *rx.Track) bool {
			now := s(t)
			return now.Matching > 0 || (now.Count > 0 && !now.look.filtered())
		}
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(context.Context) h.Node {
				return h.If(ideas, func(ctx context.Context) h.Node { return p.suggestions(ctx, s) })
			},
			func(context.Context) h.Node {
				return h.If(rulesShown, func(ctx context.Context) h.Node { return p.own(ctx, s) })
			},
		}})
	})
}

func (p *page) noMatch(ctx context.Context, filters []design.Filter) h.Node {
	return design.NothingFound(ctx, widgets.EmptyOpts{HeadingLevel: 2, Title: kit.Msg("web.rules.none.title"), Actions: []widgets.Action{{
		ID: "clear", Label: kit.Msg("web.filter.clear"), Variant: kit.Secondary, OnClick: func() { design.ClearFilters(p.rc, filters) },
	}}})
}

// own are the rules in the order in which they run. A row and its part of the picture light each
// other up.
func (p *page) own(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.rules.list"), Pointed: p.pointed, Groups: func(t *rx.Track) []design.Group {
		now := s(t)
		group := design.Group{ID: "rules", Title: say(ctx, "list"), Count: now.Matching}
		if now.Count > 1 {
			group.Note = say(ctx, "list.note")
		}
		for _, rule := range now.Rules {
			group.Rows = append(group.Rows, p.row(ctx, now, rule))
		}
		return []design.Group{group}
	}})
}

// suggestions are rules worth adding. Filtering shows all matching suggestions right away.
func (p *page) suggestions(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return h.Key(func(t *rx.Track) bool { return s(t).look.filtered() }, func(ctx context.Context, filtered bool) h.Node {
		limit := fewSuggestions
		if filtered {
			limit = 0
		}
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.rules.suggest"), Limit: limit, Groups: func(t *rx.Track) []design.Group {
			matched := s(t).matchingSuggestions()
			group := design.Group{ID: "suggestions", Title: say(ctx, "suggest"), Count: len(matched)}
			for _, idea := range matched {
				group.Rows = append(group.Rows, p.suggestion(ctx, idea))
			}
			return []design.Group{group}
		}})
	})
}

func (p *page) suggestion(ctx context.Context, idea rules.Suggestion) design.Row {
	form := panel{verb: openVerb, id: design.OpenNew, seed: rules.Seed{Text: idea.Text, CategoryID: idea.Category.ID}}
	return design.Row{
		ID: "suggestion-" + idea.Key, Title: idea.Text, Href: form.href(),
		Detail: say(ctx, "suggest.why", design.Count("count", idea.Agree), design.Count("total", idea.Seen), design.Named("category", idea.Category.Name)),
		Actions: []widgets.Action{
			{ID: "accept", Label: kit.Msg("web.rules.suggest.add"), Variant: kit.Outline, OnClick: func() { p.accept(idea.Key) }},
			{ID: "later", Label: kit.Msg("web.rules.suggest.later"), Variant: kit.Ghost, OnClick: func() { p.dismiss(idea.Key) }},
		},
		ActionLabels: []kit.Text{
			kit.Msg("web.rules.action", i18n.Str("action", say(ctx, "suggest.add")), design.Named("name", idea.Text)),
			kit.Msg("web.rules.action", i18n.Str("action", say(ctx, "suggest.later")), design.Named("name", idea.Text)),
		},
	}
}

func (p *page) row(ctx context.Context, s sheet, rule rules.Row) design.Row {
	out := design.Row{ID: rule.ID, Part: rule.ID, Title: title(ctx, rule), Href: panel{verb: openVerb, id: rule.ID}.href(), Reading: times(ctx, rule.Decided)}
	add := func(texts ...string) {
		for _, text := range texts {
			if text != "" {
				out.Facts = append(out.Facts, design.Fact{Text: text})
			}
		}
	}
	add(goesTo(ctx, rule.Does))
	add(onlyWhen(ctx, rule, s.Today)...)
	add(alsoDoes(ctx, rule.Does)...)
	if trouble := rule.Trouble; trouble != nil {
		out.Note, out.NoteTone = say(ctx, "note."+string(trouble.Kind), design.Named("other", s.name(ctx, trouble.OtherID, trouble.Other))), tone(trouble.Kind)
	}
	if s.CanEdit {
		out.Menu, out.OnMenu = menu(rule, !s.look.filtered(), true), func(id string) { p.choose(rule, id) }
	}
	return out
}

func times(ctx context.Context, n int) string {
	if n == 0 {
		return say(ctx, "times.never")
	}
	return plural(ctx, "times", n)
}

// menu is what can be done with a rule. Its place can only be changed where the whole order is in
// sight, and Edit is left out where it has a button.
func menu(rule rules.Row, whole, edit bool) []widgets.MenuEntry {
	var out []widgets.MenuEntry
	add := func(when bool, id string) {
		if when {
			out = append(out, widgets.MenuEntry{ID: id, Label: kit.Msg("web.rules.do." + id)})
		}
	}
	add(edit, "edit")
	add(whole && rule.Top != nil, "top")
	add(whole && rule.Up != nil, "up")
	add(whole && rule.Down != nil, "down")
	add(edit, "past")
	add(true, "delete")
	return out
}

// choose does what was picked from the menu.
func (p *page) choose(rule rules.Row, id string) {
	switch id {
	case "edit":
		p.open(panel{verb: editVerb, id: rule.ID})
	case "top":
		p.move(rule.ID, rule.Top)
	case "up":
		p.move(rule.ID, rule.Up)
	case "down":
		p.move(rule.ID, rule.Down)
	case "past":
		p.open(panel{verb: applyVerb, id: rule.ID})
	case "delete":
		p.remove(rule.ID)
	}
}

// move puts a rule right before another one, or at the end when before is empty. Nil leaves it where
// it is. Somebody may press several times quickly.
func (p *page) move(id string, before *string) {
	if before == nil {
		return
	}
	p.do.Queue(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Move(ctx, id, *before) },
		Done: kit.Msg("web.rules.did.move"),
	})
}

func (p *page) remove(id string) {
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Remove(ctx, id) },
		Done: kit.Msg("web.rules.did.delete"), Then: func(kernel.Receipt) {
			if at := panelAt(p.rc)(rx.Untracked()); at.id == id {
				p.close()
			}
		},
	})
}

func (p *page) accept(key string) {
	id := kernel.NewID()
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Accept(ctx, key, id) },
		Done: kit.Msg("web.rules.did.add"),
	})
}

func (p *page) dismiss(key string) {
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Dismiss(ctx, key) },
		Done: kit.Msg("web.rules.did.later"),
	})
}
