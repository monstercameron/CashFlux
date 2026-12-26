// SPDX-License-Identifier: MIT

package dashboard

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Views says what saved views of transactions come to.
type Views interface {
	SavedAnswers(ctx context.Context, viewIDs []string, memberID string) (map[string]transactions.SavedAnswer, error)
}

// drawn returns how a tile is drawn: a standard one, a saved view of transactions, or one from Studio.
// One of the household's own that cannot be shown says so, because a tile somebody made must not be
// missing without a word. It is nil only for a standard tile of the old dashboard.
func (p *home) drawn(s sheet, id string) func(context.Context) design.Tile {
	if standard := describe(id); standard != nil {
		return func(ctx context.Context) design.Tile { return standard(p, ctx) }
	}
	if !s.board.Own(id) {
		return nil
	}
	switch own, known := s.Own[id]; {
	case own.Broken:
	case own.Pinned != nil && p.others.Views != nil:
		return func(ctx context.Context) design.Tile { return p.pinnedTile(ctx, id, own.Pinned.ViewID) }
	case own.Pinned == nil && p.others.CustomTile != nil && (known || s.OwnFailed != nil):
		return func(ctx context.Context) design.Tile { return p.madeTile(ctx, id) }
	}
	return func(ctx context.Context) design.Tile { return p.brokenTile(ctx, id) }
}

// size is the width a tile is shown in. The kernel says which one suits a tile of the household's own.
func (s sheet) size(id string, columns int) design.TileSize {
	return cmp.Or(sizes[cmp.Or(s.Own[id].Width, columns)], design.TileHalf)
}

// brokenTile keeps the place of a tile that cannot be shown. Taking it off keeps what is stored of it.
func (p *home) brokenTile(ctx context.Context, id string) design.Tile {
	return design.Tile{
		Title: kit.Fn(func(t *rx.Track) string { return p.title(ctx, t, id) }),
		Empty: rx.Const(&widgets.EmptyOpts{Title: kit.Msg("web.dashboard.own.broken"), Actions: []widgets.Action{{
			ID: "off", Label: kit.Msg("web.board.remove"), OnClick: func() { p.hide(id) },
		}}}),
	}
}

// title names a tile where it is arranged, and one of the household's own on the board too.
func (p *home) title(ctx context.Context, t *rx.Track, id string) string {
	if key := tileNames[id]; key != "" {
		return i18n.T(ctx, key)
	}
	s, _ := p.data.Get(t)
	own, now := s.Own[id], ""
	if own.Title == "—" {
		own.Title = "" // the kernel's mark for a tile without a name
	}
	if own.Pinned != nil {
		saved, _ := p.views.Get(t)
		now = saved.answers[own.Pinned.ViewID].Name
	}
	return cmp.Or(now, own.Title, s.board.Specs[id].Title, i18n.T(ctx, "web.dashboard.own.title"))
}

// madeTile is a tile from Studio, about the member whose figures the page shows.
func (p *home) madeTile(ctx context.Context, id string) design.Tile {
	s := p.data.Peek()
	if s.Own[id].Unsaved {
		return p.unsavedTile(ctx, id)
	}
	tile := p.others.CustomTile(ctx, s.member, id)
	tile.Title = kit.Fn(func(t *rx.Track) string { return p.title(ctx, t, id) })
	tile.Failed = design.Field(p.data, func(s sheet) error {
		if _, known := s.Own[id]; known {
			return nil
		}
		return s.OwnFailed
	})
	tile.Retry = p.data.Reload
	return tile
}

// unsavedTile waits for the visit that stores a figure of the old dashboard as a tile. Studio does not
// know it before, so it is asked only then.
func (p *home) unsavedTile(ctx context.Context, id string) design.Tile {
	unsaved := design.Field(p.data, func(s sheet) bool { return s.Own[id].Unsaved })
	return design.Tile{
		Title: kit.Fn(func(t *rx.Track) string { return p.title(ctx, t, id) }),
		Failed: func(t *rx.Track) error {
			if unsaved(t) && p.unvisited.Get(t) {
				return errUnsaved
			}
			return nil
		},
		Retry: func() { p.visit() },
		Body: func(ctx context.Context) h.Node {
			return h.IfElse(unsaved,
				func(ctx context.Context) h.Node { return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: 3}) },
				func(ctx context.Context) h.Node {
					made := p.others.CustomTile(ctx, p.data.Peek().member, id)
					return filled(ctx, tile{Says: made.Says, Empty: made.Empty, Body: made.Body})
				})
		},
	}
}

var errUnsaved = errors.New("dashboard: the tile could not be stored")

// pinned are the answers of the saved views on the board, and which views were asked for: one that
// was asked for and has no answer has been deleted.
type pinned struct {
	asked   []string
	answers map[string]transactions.SavedAnswer
}

func (a pinned) gone(viewID string) bool {
	_, there := a.answers[viewID]
	return !there && slices.Contains(a.asked, viewID)
}

// readViews reads what the pinned views come to, apart from the page, so that Home opens without them.
// Those that were taken off are asked for as well: they are listed under the name they have now.
func (p *home) readViews(ctx context.Context) *design.Data[pinned] {
	type question struct{ ids, member string }
	asked := func(t *rx.Track) question {
		s, _ := p.data.Get(t)
		var ids []string
		for _, tile := range s.Own {
			if tile.Pinned != nil && p.others.Views != nil {
				ids = append(ids, tile.Pinned.ViewID)
			}
		}
		slices.Sort(ids)
		return question{strings.Join(slices.Compact(ids), "\n"), s.member}
	}
	return design.ReadBy(ctx, asked, func(ctx context.Context, q question) (pinned, error) {
		if q.ids == "" {
			return pinned{}, nil
		}
		ids := strings.Split(q.ids, "\n")
		answers, err := p.others.Views.SavedAnswers(ctx, ids, q.member)
		return pinned{ids, answers}, err
	})
}

func (p *home) pinnedTile(ctx context.Context, id, viewID string) design.Tile {
	answer := func(a pinned) (transactions.Answer, bool) {
		found, there := a.answers[viewID]
		return found.Answer, there && found.Answer.Case != transactions.NothingListed
	}
	return design.Tile{
		Title: kit.Fn(func(t *rx.Track) string { return p.title(ctx, t, id) }),
		Link:  p.leadsToView(viewID),
		Empty: design.Field(p.views, func(a pinned) *widgets.EmptyOpts {
			if a.gone(viewID) {
				out := &widgets.EmptyOpts{Title: kit.Msg("web.dashboard.view.gone")}
				if p.data.Peek().CanEdit {
					out.Actions = []widgets.Action{{ID: "delete", Label: kit.Msg("web.board.delete"), OnClick: func() { p.unpin(viewID) }}}
				}
				return out
			}
			if a.answers[viewID].Answer.Case == transactions.NothingListed {
				return &widgets.EmptyOpts{Title: kit.Msg("web.dashboard.view.none")}
			}
			return nil
		}),
		Says: design.Field(p.views, func(a pinned) *design.Sentence {
			if found, there := answer(a); there {
				return comesTo(found)
			}
			return nil
		}),
		Body: func(ctx context.Context) h.Node {
			return design.Load(ctx, design.LoadOpts[pinned]{Data: p.views, Lines: 2, View: func(ctx context.Context, a rx.Getter[pinned]) h.Node {
				says := func(say func(transactions.Answer) *design.Sentence) rx.Getter[*design.Sentence] {
					return func(t *rx.Track) *design.Sentence {
						if found, there := answer(a(t)); there {
							return say(found)
						}
						return nil
					}
				}
				return h.Fragment(
					line(ctx, says(func(found transactions.Answer) *design.Sentence { return daysOf(ctx, found, p.data.Peek().Today) })),
					line(ctx, says(func(found transactions.Answer) *design.Sentence { return besides(ctx, found) })))
			}})
		},
	}
}

// leadsToView opens a saved view in Transactions, which knows its filters. The member goes along, and
// counts there as here: only for a view that names no members itself.
func (p *home) leadsToView(viewID string) *widgets.Action {
	return &widgets.Action{ID: "page", Label: kit.Msg("web.dashboard.view.open"), Href: p.data.Peek().address("/transactions?saved=", viewID)}
}

// unpin deletes the tile of a saved view. The view itself stays in Transactions.
func (p *home) unpin(viewID string) {
	p.change("web.board.deleted", func(ctx context.Context) (kernel.Receipt, error) { return p.area.UnpinView(ctx, viewID) })
}

// ownActions are what else can be done with a tile of the household's own, for those who may.
func (p *home) ownActions(id string) []widgets.Action {
	s := p.data.Peek()
	own, known := s.Own[id]
	switch {
	case !known || !s.CanEdit:
		return nil
	case own.Pinned != nil:
		return []widgets.Action{{ID: "delete", Label: kit.Msg("web.board.delete"), OnClick: func() { p.unpin(own.Pinned.ViewID) }}}
	case own.Broken:
		return []widgets.Action{{ID: "delete", Label: kit.Msg("web.board.delete"), OnClick: func() {
			p.change("web.board.deleted", func(ctx context.Context) (kernel.Receipt, error) { return p.area.RemoveTile(ctx, id) })
		}}}
	}
	return []widgets.Action{{ID: "change", Label: kit.Msg("web.dashboard.own.change"), Href: "/studio?edit=" + url.QueryEscape(id)}}
}
