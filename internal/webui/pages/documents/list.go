// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"net/url"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// moreDone is how many finished imports the list grows by.
const moreDone = 25

// list is the view of all imports.
type list struct {
	*imports
	ctx  context.Context
	data *design.Data[documents.Page]
}

func (l *list) view(t *rx.Track) documents.View {
	done, err := strconv.Atoi(l.rc.Query(t, showKey))
	if err != nil {
		done = moreDone
	}
	account := l.rc.Query(t, accountKey)
	if l.rc.Query(t, design.OpenKey) == design.OpenNew {
		account = "" // it is the account to fill then
	}
	return documents.View{Search: l.rc.Query(t, design.SearchKey), AccountID: account, Kind: documents.Kind(l.rc.Query(t, kindKey)), Done: done}
}

func (l *list) draw(ctx context.Context) h.Node {
	l.ctx = ctx
	l.data = design.ReadBy(ctx, l.view, l.area.Page)
	l.refresh = l.data.Reload
	rx.WatchSync(ctx, l.toReview)
	l.watchShared(ctx)
	add := widgets.Action{ID: "add", Label: kit.Msg("web.documents.new"), OnClick: func() { l.open(design.OpenKey, design.OpenNew) }}
	smart := design.SmartWith(ctx, widgets.Action{
		ID: "import-smart", Label: kit.Msg("web.documents.smart.button"), Variant: kit.Outline,
		OnClick: func() { l.open(design.OpenKey, design.OpenNew, smartKey, smartValue) },
	}, "web.smart.import")
	canAdd := design.Field(l.data, func(page documents.Page) bool { return page.CanEdit && page.Answer.Case != documents.Empty })
	return h.Fragment(
		design.Page(ctx, design.PageOpts{
			Keys: map[string]func(){design.KeyAdd: func() {
				if canAdd(rx.Untracked()) && l.drawerKey(rx.Untracked()) == "" {
					add.OnClick()
				}
			}},
			Title: kit.Msg("web.documents.title"), Second: &smart, Main: &add, MainWhen: canAdd,
			MoreFn: design.Field(l.data, func(page documents.Page) []widgets.MenuEntry {
				if page.Answer.Case == documents.Empty {
					return nil
				}
				return []widgets.MenuEntry{{ID: "duplicates", Label: kit.Msg("web.documents.duplicates"), OnSelect: func() { l.rc.Navigate("/duplicates") }}}
			}),
			ViewOnly: func(t *rx.Track) bool { page, ok := l.data.Get(t); return ok && !page.CanEdit },
			Opening:  func(t *rx.Track) *design.Opening { page, _ := l.data.Get(t); return l.opening(ctx, page) },
			Body: func(ctx context.Context) h.Node {
				return stack(ctx, "", l.field, func(ctx context.Context) h.Node {
					return design.Load(ctx, design.LoadOpts[documents.Page]{
						Data: l.data, Lines: 8, View: l.evidence,
						Empty:     func(page documents.Page) bool { return page.Answer.Case == documents.Empty },
						EmptyView: &widgets.EmptyOpts{Title: kit.Msg("web.documents.empty.title"), Text: kit.Msg("web.documents.empty.text"), HeadingLevel: 2, Actions: l.first(add)},
					})
				})
			},
		}),
		l.drawer(ctx),
	)
}

// first is the action of an empty page, for who may use it.
func (l *list) first(add widgets.Action) []widgets.Action {
	add.Disabled = func(t *rx.Track) bool { page, ok := l.data.Get(t); return ok && !page.CanEdit }
	return []widgets.Action{add}
}

// toReview leads on from the address of a finished import that is not finished, such as after Undo.
func (l *list) toReview(t *rx.Track) {
	page, _ := l.data.Get(t)
	id := l.rc.Query(t, design.OpenKey)
	for _, row := range page.Open {
		if row.ID != id {
			continue
		}
		word := reviewKey
		if row.Unread {
			word = sendKey
		}
		rx.After(l.ctx, 0, func() { l.replace(design.OpenKey, "", word, id) })
	}
}

func (l *list) evidence(ctx context.Context, page rx.Getter[documents.Page]) h.Node {
	return stack(ctx, "",
		func(ctx context.Context) h.Node { return l.reaches(ctx, page) },
		func(ctx context.Context) h.Node { return l.search(ctx, page) },
		func(context.Context) h.Node {
			some := func(t *rx.Track) bool { return len(page(t).Open)+len(page(t).Done) > 0 }
			return h.IfElse(some, func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.documents.title"), Groups: func(t *rx.Track) []design.Group { return l.groups(ctx, page(t)) }})
			}, func(ctx context.Context) h.Node {
				return h.Div(h.Role("status"), h.Aria("live", "polite"), design.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.documents.none.found"), HeadingLevel: 2, Actions: []widgets.Action{{
					ID: "clear", Label: kit.Msg("web.documents.none.clear"), Variant: kit.Secondary, OnClick: func() { l.replace(design.SearchKey, "", accountKey, "", kindKey, "") },
				}}}))
			})
		},
	)
}

func (l *list) groups(ctx context.Context, page documents.Page) []design.Group {
	var out []design.Group
	if len(page.Open) > 0 {
		group := design.Group{ID: "open", Title: i18n.T(ctx, "web.documents.open"), Count: len(page.Open)}
		for _, row := range page.Open {
			group.Rows = append(group.Rows, l.openRow(ctx, page, row))
		}
		out = append(out, group)
	}
	if len(page.Done) > 0 {
		group := design.Group{ID: "done", Title: i18n.T(ctx, "web.documents.done"), Count: page.DoneCount}
		for _, row := range page.Done {
			group.Rows = append(group.Rows, l.doneRow(ctx, page, row))
		}
		if len(page.Done) < page.DoneCount {
			group.More = &widgets.Action{ID: "more", Label: kit.Msg("web.documents.more"), Variant: kit.Ghost, OnClick: func() {
				l.replace(showKey, strconv.Itoa(l.view(rx.Untracked()).Done+moreDone))
			}}
		}
		out = append(out, group)
	}
	return out
}

func (l *list) openRow(ctx context.Context, page documents.Page, row documents.Row) design.Row {
	href := "?" + reviewKey + "=" + url.QueryEscape(row.ID)
	out := design.Row{ID: row.ID, Title: fileName(ctx, row.File), Href: href, Facts: plainFacts(kindName(ctx, row.Kind), row.Shop, row.Account)}
	brought(&out, row)
	switch {
	case row.Unread:
		out.Href = "?" + sendKey + "=" + url.QueryEscape(row.ID)
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.documents.fact.unread"), Tone: design.Watch})
	case row.Counts.Need > 0:
		out.Facts = append(out.Facts, design.Fact{Text: i18n.Plural(ctx, "web.documents.review.need", float64(row.Counts.Need), design.Count("count", row.Counts.Need)), Tone: design.Watch})
	case row.Asks:
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.documents.fact.asks"), Tone: design.Watch})
	default:
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.documents.fact.ready")})
	}
	if page.CanEdit {
		out.Menu = []widgets.MenuEntry{{ID: "discard", Label: kit.Msg("web.documents.do.discard"), OnSelect: func() { l.discard(ctx, row.ID) }}}
	}
	return out
}

func (l *list) discard(ctx context.Context, id string) {
	l.run(ctx, kit.Msg("web.documents.did.discard"), func(ctx context.Context) (kernel.Receipt, error) { return l.area.Discard(ctx, id) }, nil)
}

func (l *list) doneRow(ctx context.Context, page documents.Page, row documents.Row) design.Row {
	counted := func(key string, count int) string {
		if count == 0 {
			return ""
		}
		return i18n.Plural(ctx, "web.documents.fact."+key, float64(count), design.Count("count", count))
	}
	out := design.Row{ID: row.ID, Title: fileName(ctx, row.File), Href: "?" + design.OpenKey + "=" + url.QueryEscape(row.ID)}
	brought(&out, row)
	out.Facts = plainFacts(kindName(ctx, row.Kind), row.Shop, row.Account, days(ctx, row, page), counted("added", row.Counts.New), counted("here", row.Counts.Here), counted("left", row.Counts.Left),
		i18n.T(ctx, "web.documents.fact.at", i18n.Str("day", design.Day(ctx, row.At, page.Today))))
	if row.Off != nil {
		if abs, err := row.Off.AbsChecked(); err == nil {
			out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.documents.fact.off", i18n.Str("amount", design.AmountText(abs))), Tone: design.Watch})
		}
	}
	if row.Waits {
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.documents.fact.waits"), Tone: design.Watch})
	}
	if row.TakenBack {
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.documents.fact.back")})
		return out
	}
	out.Menu = []widgets.MenuEntry{{ID: "see", Label: kit.Msg("web.documents.see"), OnSelect: func() { l.rc.Navigate(transactionsOf(row.ID)) }}}
	if page.CanEdit {
		out.Menu = append(out.Menu, widgets.MenuEntry{ID: "takeBack", Label: kit.Msg("web.documents.do.takeBack"), OnSelect: func() { l.takeBack(ctx, row.ID, documents.ChangedAsk) }})
	}
	return out
}

// brought shows what an import came to, as the list of transactions does: with a minus when it was
// spent.
func brought(out *design.Row, row documents.Row) {
	if row.Total == nil {
		return
	}
	if neg, err := row.Total.NegChecked(); err == nil {
		out.Total, out.Signed = &kernel.Total{Amount: neg}, true
	}
	if row.Total.IsNegative() {
		out.Tone = design.Good
	}
}

// kindName says what a file is, so that a receipt is not taken for a statement.
func kindName(ctx context.Context, kind documents.Kind) string {
	if kind == "" {
		return ""
	}
	return i18n.T(ctx, "web.documents.kind."+string(kind))
}

func transactionsOf(importID string) string {
	return "/transactions?document=" + url.QueryEscape(importID)
}

func days(ctx context.Context, row documents.Row, page documents.Page) string {
	if row.From.IsZero() {
		return ""
	}
	from := design.DayAlone(ctx, row.From, page.Today)
	if row.From.Equal(row.To) {
		return from
	}
	return i18n.T(ctx, "web.documents.fact.days", i18n.Str("from", from), i18n.Str("to", design.DayAlone(ctx, row.To, page.Today)))
}

// plainFacts leaves out what is empty.
func plainFacts(texts ...string) []design.Fact {
	var out []design.Fact
	for _, text := range texts {
		if text != "" {
			out = append(out, design.Fact{Text: text})
		}
	}
	return out
}
