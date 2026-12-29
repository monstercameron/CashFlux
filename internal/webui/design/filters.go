// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"net/url"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// SearchKey is the word of the address that holds what was searched for.
const SearchKey = "q"

// restBeforeSearch is how long typing pauses before the page searches.
const restBeforeSearch = 250 * time.Millisecond

// Filter is one thing to filter by. Its ID is its word in the address.
type Filter struct {
	ID    string
	Label kit.Text
	// Options are the choices. The first one is the default and is not in the address.
	Options rx.Getter[[]kit.Option]
	// Several lets people choose more than one. Its word holds them with commas, for SplitWord, and
	// no option stands for all of them: that is none chosen.
	Several bool
	// Range asks for two amounts instead of an option.
	Range *AmountRange
	// Clears names other words of the address removed when this filter's value changes in the drawer.
	Clears []string
	// HideChip reports whether this filter's chip should be hidden right now (for example, while
	// another word in the address overrides it).
	HideChip func(*rx.Track) bool
}

// FiltersOpts parameterises Filters.
type FiltersOpts struct {
	// Search names the search field, such as "Search to-dos". Without it there is none.
	Search kit.Text
	// KeepSearch leaves the search field on the page on phones too.
	KeepSearch bool
	Filters    []Filter
	// Matches says what the page shows by now: "Show 14 to-dos".
	Matches rx.Getter[string]
	// Ready holds the filter drawer closed until deferred filter options have loaded so options
	// never appear mid-open and push controls down. Nil opens immediately.
	Ready rx.Getter[bool]
	Views *ViewsOpts
}

// ViewsOpts are the combinations of filters a person has saved under a name.
type ViewsOpts struct {
	Names rx.Getter[[]string]
	// Active is the view the filters add up to now, or nothing.
	Active               rx.Getter[string]
	Choose, Save, Forget func(name string)
	// Actions are what else the page can do with the view in use, such as "Show on Home". They stand beside
	// "Forget this view". One that turns into its opposite keeps its ID, and with it the focus.
	Actions func(t *rx.Track, name string) []widgets.Action
}

var (
	// In a horizontal toolbar row, flex: 1 1 0% with min-inline-size: min(12rem, 100%) keeps
	// sibling controls like "Select" on the same line without inflating height to 12rem when
	// Filters stands inside a vertical widgets.Stack.
	filtersStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-sm); flex: 1 1 0%; min-inline-size: min(12rem, 100%)"))
	}}
	filterRowStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-xs) var(--fw-space-sm)"))
	}}
	chosenRowStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("min-width: 0; overflow-wrap: anywhere")) }}
	// searchRowStyle lines the controls up at their lower edge: a field without a label in view
	// keeps a gap above it. Beside tabs the field gives way, because a flex line breaks before anything
	// in it shrinks. A phone has the row to itself and may need two lines for large text.
	searchRowStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; align-items: end; gap: var(--fw-space-xs) var(--fw-space-sm)"),
			css.Media(ds.BelowMD, css.Decls("flex-wrap: wrap")))
	}}
	fieldAndButtonStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: end; gap: var(--fw-space-sm)"))
	}}
	searchStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: 0 1 20rem; min-width: 0"),
			// On a phone it leaves the button beside it as much room as that needs.
			css.Media(ds.BelowMD, css.Decls("flex: 1 1 8rem")))
	}}
)

// filters is a Filters on a page.
type filters struct {
	FiltersOpts
	rc *router.Context
	// typed is what is in the search field. It outlives the drawer, so that closing it in the
	// middle of a word still searches for that word.
	typed      *rx.Signal[string]
	search     func()            // at once
	pause      func(string)      // once typing rests
	folded     rx.Getter[bool]   // the search field is in the drawer
	active     rx.Getter[[]chip] // memoized filters currently on
	badAmounts *rx.Signal[bool]  // an amount filter field holds an unreadable or negative value
	button     *h.ElRef
}

// Filters is one button with the number of filters that are on, and the drawer it opens. Changes
// apply at once. The search field stands beside the button, and on phones in the drawer. Filters
// that are on show as chips below, each with a way to take it off. The key / leads to the search.
//
// The FilterBar of Widgets folds as well, but takes no options that load and no range of amounts:
// monstercameron/GoWebFrameWidgets#317.
func Filters(ctx context.Context, rc *router.Context, o FiltersOpts) h.Node {
	f := &filters{FiltersOpts: o, rc: rc, typed: rx.New(""), badAmounts: rx.New(false), button: &h.ElRef{}}
	f.followSearch(ctx)
	if o.Search.Zero() || o.KeepSearch {
		f.folded = rx.Const(false)
	} else {
		f.folded = observers.MatchMedia(ctx, ds.BelowMD)
	}
	f.active = rx.NewMemoEqual(ctx, slices.Equal[[]chip], func(t *rx.Track) []chip { return f.on(ctx, t) }).Get
	field := &h.ElRef{}
	return h.Div(filtersStyle.Sheet(),
		SingleKeyShortcut(ctx, "/", func(h.Event) {
			switch {
			case o.Search.Zero() || rc.PeekQuery(OpenKey) != "":
			case f.folded(rx.Untracked()):
				f.open()
			default:
				field.Focus()
			}
		}, h.SkipEditable()),
		h.Div(searchRowStyle.Sheet(),
			h.If(func(t *rx.Track) bool { return !o.Search.Zero() && !f.folded(t) }, func(ctx context.Context) h.Node {
				return h.Div(searchStyle.Sheet(), f.searchField(ctx, kit.Common{ID: "search", AriaLabel: o.Search, Attrs: []h.Item{h.Ref(field)}}))
			}),
			h.If(rx.Const(len(o.Filters) > 0 || !o.KeepSearch), f.opener),
		),
		f.chips(ctx),
		Drawer(ctx, DrawerOpts{
			id: filtersID, Key: rx.At(rc.Query, OpenKey), Ready: o.Ready, Title: func(string) kit.Text { return f.name(ctx) }, Body: f.drawer,
			Close: func() { SetWord(rc, OpenKey, "") },
		}),
	)
}

func (f *filters) open() { f.rc.SetQuery(OpenKey, openFilters, router.WithScroll(false)) }

func (f *filters) name(ctx context.Context) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
		Tongue(ctx)(t)
		if f.folded(t) {
			return i18n.T(ctx, "web.filter.both")
		}
		return i18n.T(ctx, "web.filter")
	})
}

// followSearch keeps the field and the address the same. The address follows a little later while
// somebody types, and must not put older text back into the field then.
func (f *filters) followSearch(ctx context.Context) {
	last := ""
	f.search = func() {
		last = f.typed.Peek()
		SetWord(f.rc, SearchKey, last)
	}
	rx.WatchSync(ctx, func(t *rx.Track) {
		if asked := f.rc.Query(t, SearchKey); asked != last {
			last = asked
			f.typed.Set(asked)
		}
	})
	pause := rx.Debounce(ctx, restBeforeSearch, func() { f.search() })
	f.pause = func(string) { pause() }
}

func (f *filters) searchField(ctx context.Context, common kit.Common) h.Node {
	label := kit.Text{}
	if common.AriaLabel.Zero() {
		label = f.Search
	}
	return kit.SearchField(ctx, kit.SearchFieldOpts{
		Common: common, Label: label, Placeholder: f.Search, Value: f.typed, Clearable: true,
		OnInput: f.pause, OnSearch: func(string) { f.search() },
	})
}

func (f *filters) opener(ctx context.Context) h.Node {
	count := func(t *rx.Track) int { return len(f.active(t)) }
	name := f.name(ctx).Getter(ctx)
	return Button(ctx, kit.ButtonOpts{
		Label: f.name(ctx), Variant: kit.Outline, OnClick: f.open,
		Common: kit.Common{ID: "filters-open", Attrs: []h.Item{h.Ref(f.button)}, AriaLabel: kit.Fn(func(t *rx.Track) string {
			if n := count(t); n > 0 {
				return name(t) + ", " + i18n.Plural(ctx, "web.filter.on", float64(n), Count("count", n))
			}
			return name(t)
		})},
		Badge: kit.Fn(func(t *rx.Track) string {
			if n := count(t); n > 0 {
				return writeWhole(int64(n))
			}
			return ""
		}),
	})
}

// chip is a filter that is on, by its ID.
type chip struct{ key, text string }

// on returns the filters that are on. A search that is out of sight in the drawer counts as one.
func (f *filters) on(ctx context.Context, t *rx.Track) []chip {
	var out []chip
	if asked := f.rc.Query(t, SearchKey); asked != "" && f.folded(t) {
		Tongue(ctx)(t)
		out = append(out, chip{SearchKey, i18n.T(ctx, "web.filter.searched", i18n.Str("text", asked))})
	}
	for _, filter := range f.Filters {
		if text, on := filter.says(ctx, t, f.rc); on {
			out = append(out, chip{filter.ID, text})
		}
	}
	return out
}

func (f *filters) takeOff(id string) {
	rewrite(f.rc, func(words url.Values) {
		words.Del(id)
		for _, filter := range f.Filters {
			if filter.ID == id {
				for _, word := range filter.words() {
					words.Del(word)
				}
			}
		}
	})
}

func (f *filters) chips(ctx context.Context) h.Node {
	on := f.active
	return h.If(func(t *rx.Track) bool { return len(on(t)) > 0 }, func(ctx context.Context) h.Node {
		return chosenRow(h.Role("group"), kit.Msg("web.filter").Attr(ctx, "aria-label"),
			h.ForSlice(on, func(c chip) string { return c.key + "=" + c.text }, func(a, b chip) bool { return a == b },
				func(ctx context.Context, item rx.Read[chip], _ rx.Read[int]) h.Node {
					c := item.Peek()
					return kit.Chip(ctx, kit.ChipOpts{Label: kit.Lit(c.text), Removable: true, OnRemove: func() {
						f.takeOff(c.key)
						f.button.Focus() // the button that had the focus is gone
					}})
				}),
			h.If(func(t *rx.Track) bool { return len(on(t)) > 1 }, func(ctx context.Context) h.Node {
				return Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.filter.clear"), Variant: kit.Ghost, Common: kit.Common{Size: kit.SizeSm},
					OnClick: func() { ClearFilters(f.rc, f.Filters); f.button.Focus() }})
			}))
	})
}

// ClearFilters takes all filters off and empties the search, for a page on which nothing matches.
func ClearFilters(rc *router.Context, all []Filter) {
	rewrite(rc, func(words url.Values) {
		words.Del(SearchKey)
		for _, filter := range all {
			for _, word := range filter.words() {
				words.Del(word)
			}
		}
	})
}

// chosenRow holds what somebody chose, each with a button that takes it away. A name in one long word breaks, or
// it would push that button beyond the edge of a phone.
func chosenRow(items ...h.Item) h.Node {
	return h.Div(append([]h.Item{filterRowStyle.Sheet(), chosenRowStyle.Sheet()}, items...)...)
}
