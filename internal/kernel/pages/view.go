// SPDX-License-Identifier: MIT

package pages

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

func (s service) Page(ctx context.Context, slug string) (Page, error) {
	now, today := s.k.Now(), s.k.Today()
	page, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		all, err := made.Read(r)
		if err != nil {
			return Page{}, err
		}
		found, ok := at(all, strings.TrimSpace(slug))
		if !ok {
			return Page{}, fmt.Errorf("pages: address %q: %w", slug, kernel.ErrNotFound)
		}
		out := Page{ID: found.ID, Name: found.Name, Slug: found.Slug}
		for _, stand := range found.Tiles {
			out.Tiles = append(out.Tiles, tile(all, found.ID, stand))
		}
		for _, one := range all.Tiles {
			if standing(found, one.ID) < 0 {
				out.Others = append(out.Others, tile(all, found.ID, all.Stand(one.ID)))
			}
		}
		for _, w := range found.Others() {
			if left := leftOf(w); left.Part != string(domain.KindSpacer) {
				out.Left = append(out.Left, left)
			}
		}
		out.Opening, err = opening(r, now, today, found.Opening)
		return out, err
	})
	page.CanEdit = s.k.Allows(kernel.EditRecords)
	return page, err
}

// leftOf names a widget that no tile can show. A newer one says in its Spec what it is.
func leftOf(w domain.PageWidget) Left {
	if w.Spec != nil {
		return Left{Title: strings.TrimSpace(cmp.Or(w.Title, w.Spec.Title)), Part: cmp.Or(w.Spec.NativeID, string(w.Spec.Kind), w.Type)}
	}
	return Left{Title: strings.TrimSpace(w.Title), Part: cmp.Or(w.Binding.Source, w.Type)}
}

// at returns the page that has an address now, or else the one that had it before, the newest first.
func at(all *made.Household, slug string) (made.Page, bool) {
	if slug == "" {
		return made.Page{}, false
	}
	for _, page := range all.Pages {
		if strings.EqualFold(page.Slug, slug) {
			return page, true
		}
	}
	var found made.Page
	best := -1
	for _, page := range all.Pages {
		// Of two pages that had it, the one that has been renamed less often since gave it up last.
		had := slices.IndexFunc(page.Former, func(former string) bool { return strings.EqualFold(former, slug) })
		if since := len(page.Former) - had; had >= 0 && (best < 0 || since < best) {
			found, best = page, since
		}
	}
	return found, best >= 0
}

func tile(all *made.Household, pageID string, stand made.Stand) Tile {
	out := Tile{ID: stand.TileID, Width: Width(stand.Width)}
	if one, ok := all.Tile(stand.TileID); ok {
		out.Title = one.Title
		for _, width := range one.Widths() {
			out.Widths = append(out.Widths, Width(width))
		}
	} else {
		unread, _ := all.UnreadTile(stand.TileID)
		out.Title, out.Widths, out.Damaged = unread.Title, []Width{out.Width}, true
	}
	out.Elsewhere = slices.ContainsFunc(all.Boards(stand.TileID), func(board string) bool { return board != pageID })
	return out
}

func (s service) List(ctx context.Context) (List, error) {
	list, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (List, error) {
		all, err := made.Read(r)
		if err != nil {
			return List{}, err
		}
		calls, err := kernelread.Calls(r)
		if err != nil {
			return List{}, err
		}
		var out List
		for i, page := range all.Pages {
			row := Row{
				Draft: Draft{ID: page.ID, Name: page.Name, Opening: tiles.RenameText(page.Opening, calls.Today), Hidden: page.Hidden},
				Slug:  page.Slug, Tiles: len(page.Tiles),
			}
			if row.Stamp, err = stampOf(page.CustomPage); err != nil {
				return List{}, err
			}
			if i > 0 {
				row.Above = all.Pages[i-1].ID
			}
			if i < len(all.Pages)-1 {
				row.Below = all.Pages[i+1].ID
			}
			out.Pages = append(out.Pages, row)
		}
		return out, nil
	})
	list.CanEdit = s.k.Allows(kernel.EditRecords)
	return list, err
}

func (s service) Address(ctx context.Context, name, id string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", nil
	}
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (string, error) {
		stored, err := kernel.List(r, kernel.CustomPages)
		if err != nil {
			return "", err
		}
		before := domain.CustomPage{ID: id}
		if at := slices.IndexFunc(stored, func(p domain.CustomPage) bool { return p.ID == id }); at >= 0 {
			before = stored[at]
		}
		return address(name, before, stored), nil
	})
}

func (s service) PreviewOpening(ctx context.Context, text string) (Opening, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return Opening{State: NoOpening}, nil
	}
	now, today := s.k.Now(), s.k.Today()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Opening, error) {
		return opening(r, now, today, trimmed)
	})
}
