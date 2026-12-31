// SPDX-License-Identifier: MIT

package pages

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
	"github.com/monstercameron/CashFlux/internal/pages"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// The longest name and first sentence, in characters.
const (
	longestName    = 60
	longestOpening = 200
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the pages area on k.
func New(k *kernel.Kernel) API { return service{k} }

// do runs a command on what the household has made.
func (s service) do(ctx context.Context, name string, plan func(*kernel.Tx, *made.Household) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		all, err := made.Read(tx)
		if err != nil {
			return err
		}
		return plan(tx, all)
	}})
}

func (s service) Add(ctx context.Context, draft Draft) (kernel.Receipt, error) {
	return s.do(ctx, "pages.add", func(tx *kernel.Tx, all *made.Household) error {
		stored := records(all)
		name := strings.TrimSpace(draft.Name)
		page := domain.CustomPage{
			ID: draft.ID, Name: name, Opening: strings.TrimSpace(draft.Opening), Hidden: draft.Hidden,
			Slug: pages.UniqueSlug(name, stored, draft.ID), Order: pages.NextOrder(stored), CreatedAt: tx.Now(),
		}
		if err := check(tx, page, domain.CustomPage{}, stored); err != nil {
			return err
		}
		calls, err := kernelread.Calls(tx)
		if err != nil {
			return err
		}
		return kernel.Create(tx, kernel.CustomPages, page, func(p *domain.CustomPage) {
			p.Slug, p.Order, p.CreatedAt, p.Opening = "", 0, time.Time{}, tiles.RenameText(p.Opening, calls.Today)
		})
	})
}

func (s service) Edit(ctx context.Context, edit Edit) (kernel.Receipt, error) {
	return s.do(ctx, "pages.edit", func(tx *kernel.Tx, all *made.Household) error {
		before, err := kernel.Require(tx, kernel.CustomPages, edit.ID)
		if err != nil {
			return err
		}
		stamp, err := stampOf(before)
		if err != nil {
			return err
		}
		if stamp != edit.Stamp {
			return fmt.Errorf("pages: page %q: %w", edit.ID, kernel.ErrConflict)
		}
		page, stored := before, records(all)
		calls, err := kernelread.Calls(tx)
		if err != nil {
			return err
		}
		page.Name, page.Hidden = strings.TrimSpace(edit.Name), edit.Hidden
		if typed := strings.TrimSpace(edit.Opening); typed != tiles.RenameText(before.Opening, calls.Today) {
			page.Opening = typed
		}
		if err := check(tx, page, before, stored); err != nil {
			return err
		}
		if page.Slug = address(page.Name, before, stored); page.Slug != before.Slug {
			page.Former = append(slices.DeleteFunc(slices.Clone(before.Former), func(former string) bool {
				return former == before.Slug || former == page.Slug
			}), before.Slug)
		}
		return kernel.Put(tx, kernel.CustomPages, page)
	})
}

func (s service) Move(ctx context.Context, id, neighbourID string) (kernel.Receipt, error) {
	return s.do(ctx, "pages.move", func(tx *kernel.Tx, all *made.Household) error {
		for _, one := range []string{id, neighbourID} {
			if _, err := kernel.Require(tx, kernel.CustomPages, one); err != nil {
				return err
			}
		}
		stored := records(all)
		to := slices.IndexFunc(stored, func(p domain.CustomPage) bool { return p.ID == neighbourID })
		if stored[to].ID == id {
			return nil
		}
		reordered := pages.Reorder(stored, id, to)
		for i, page := range reordered {
			if page.ID == stored[i].ID && page.Order == stored[i].Order {
				continue
			}
			if err := kernel.Put(tx, kernel.CustomPages, page); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s service) Remove(ctx context.Context, id string) (kernel.Receipt, error) {
	return s.do(ctx, "pages.remove", func(tx *kernel.Tx, all *made.Household) error { return all.RemovePage(tx, id) })
}

func (s service) PutTile(ctx context.Context, pageID, tileID string) (kernel.Receipt, error) {
	return s.do(ctx, "pages.putTile", func(tx *kernel.Tx, all *made.Household) error {
		page, err := find(all, pageID)
		if err != nil {
			return err
		}
		if _, ok := all.Tile(tileID); !ok {
			return missingTile(tileID)
		}
		if standing(page, tileID) >= 0 {
			return nil
		}
		page.Tiles = append(slices.Clone(page.Tiles), all.Stand(tileID))
		return all.SavePage(tx, page)
	})
}

func (s service) TakeOff(ctx context.Context, pageID, tileID string) (kernel.Receipt, error) {
	return s.arrange(ctx, "pages.takeOff", pageID, tileID, func(_ *made.Household, page *made.Page, at int) error {
		page.Tiles = slices.Delete(page.Tiles, at, at+1)
		return nil
	})
}

func (s service) PlaceTile(ctx context.Context, pageID, tileID, neighbourID string) (kernel.Receipt, error) {
	return s.arrange(ctx, "pages.placeTile", pageID, tileID, func(_ *made.Household, page *made.Page, at int) error {
		to := standing(*page, neighbourID)
		if to < 0 {
			return missingTile(neighbourID)
		}
		tile := page.Tiles[at]
		page.Tiles = slices.Insert(slices.Delete(page.Tiles, at, at+1), to, tile)
		return nil
	})
}

func (s service) ResizeTile(ctx context.Context, pageID, tileID string, width Width) (kernel.Receipt, error) {
	return s.arrange(ctx, "pages.resizeTile", pageID, tileID, func(all *made.Household, page *made.Page, at int) error {
		var problems kernel.Problems
		if !slices.Contains(tile(all, pageID, page.Tiles[at]).Widths, width) {
			problems.Add("width", ProblemWidth)
		}
		page.Tiles[at].Width = int(width)
		return problems.Err()
	})
}

func (s service) RemoveLeft(ctx context.Context, pageID string) (kernel.Receipt, error) {
	return s.do(ctx, "pages.removeLeft", func(tx *kernel.Tx, all *made.Household) error { return all.RemoveOthers(tx, pageID) })
}

// arrange changes the tiles of a page. The tile has to stand on it, at the place change gets. A page
// whose tiles stay as they were is not written.
func (s service) arrange(ctx context.Context, name, pageID, tileID string, change func(*made.Household, *made.Page, int) error) (kernel.Receipt, error) {
	return s.do(ctx, name, func(tx *kernel.Tx, all *made.Household) error {
		page, err := find(all, pageID)
		if err != nil {
			return err
		}
		at := standing(page, tileID)
		if at < 0 {
			return missingTile(tileID)
		}
		before := page.Tiles
		page.Tiles = slices.Clone(before)
		if err := change(all, &page, at); err != nil || slices.Equal(before, page.Tiles) {
			return err
		}
		return all.SavePage(tx, page)
	})
}

func find(all *made.Household, id string) (made.Page, error) {
	page, ok := all.Page(id)
	if !ok {
		return page, fmt.Errorf("pages: page %q: %w", id, kernel.ErrNotFound)
	}
	return page, nil
}

func missingTile(id string) error { return fmt.Errorf("pages: tile %q: %w", id, kernel.ErrNotFound) }

// standing returns the place of a tile on a page, or -1.
func standing(page made.Page, tileID string) int {
	return slices.IndexFunc(page.Tiles, func(s made.Stand) bool { return s.TileID == tileID })
}

// records returns the pages as they are stored, in their order.
func records(all *made.Household) []domain.CustomPage {
	out := make([]domain.CustomPage, len(all.Pages))
	for i, page := range all.Pages {
		out[i] = page.CustomPage
	}
	return out
}

// address returns the slug of a page with a name. One that keeps its name keeps its slug.
func address(name string, before domain.CustomPage, stored []domain.CustomPage) string {
	if before.Slug != "" && name == strings.TrimSpace(before.Name) {
		return before.Slug
	}
	return pages.UniqueSlug(name, stored, before.ID)
}

// check reports what is wrong with a page. before is the page as it is stored, or empty for a new one:
// what somebody leaves as it was is not refused.
func check(tx *kernel.Tx, page, before domain.CustomPage, stored []domain.CustomPage) error {
	var problems kernel.Problems
	if before.ID == "" && strings.EqualFold(strings.TrimSpace(page.ID), made.HomeID) {
		problems.Add("id", ProblemNameTaken)
	}
	switch {
	case page.Name == "":
		problems.Add("name", ProblemName)
	case page.Name == strings.TrimSpace(before.Name):
	case utf8.RuneCountInString(page.Name) > longestName:
		problems.Add("name", ProblemNameLong)
	default:
		if _, taken := kernel.Twin(kernel.CustomPages, before, page, stored, sameName); taken {
			problems.Add("name", ProblemNameTaken)
		}
	}
	switch {
	case page.Opening == before.Opening:
	case utf8.RuneCountInString(page.Opening) > longestOpening:
		problems.Add("opening", ProblemOpeningLong)
	default:
		wrong, err := unreadable(tx, tx.Now(), tx.Today(), page.Opening)
		if err != nil {
			return err
		}
		for _, formula := range wrong {
			problems.Add("opening", ProblemOpening, figures.Rename(formula, figures.Plain))
		}
	}
	return problems.Err()
}

// stampOf covers what the form of a page changes, and not its tiles or its place in the order.
func stampOf(page domain.CustomPage) (kernel.Stamp, error) {
	return made.StampOf([]any{page.Name, page.Opening, page.Hidden})
}
