// SPDX-License-Identifier: MIT

package studio

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
)

// WallOpen holds Page, Tiles (without Values), and Shown for every saved and unread tile,
// evaluated once inside a single kernel query moment so opening /studio reads the records and
// works out each tile once instead of twice.
type WallOpen struct {
	Page  Page
	Tiles TileList
	Shown map[string]Shown
}

// OpenWall returns Page, Tiles(q) with Values cleared, and Shown for every tile from one query
// moment. It keeps studio.API unchanged; internal/webui/pages/studio type-asserts to it.
func (s service) OpenWall(ctx context.Context, q TilesQuery) (WallOpen, error) {
	now := s.k.Now()
	out, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (WallOpen, error) {
		res, m, err := cachedPageWithShown(r, now)
		if err != nil {
			return WallOpen{}, err
		}
		if m == nil {
			all, err := made.Read(r)
			if err != nil {
				return WallOpen{}, err
			}
			m = &moment{r: r, now: now, today: dateutil.CalendarDayUTC(now), made: all}
		}
		q.Values = false
		list, err := m.wall(q)
		if err != nil {
			return WallOpen{}, err
		}
		return WallOpen{Page: res.page, Tiles: list, Shown: res.shown}, nil
	})
	if err != nil {
		return WallOpen{}, err
	}
	canEdit := s.k.Allows(kernel.EditRecords)
	out.Page.CanEdit, out.Tiles.CanEdit = canEdit, canEdit
	return out, nil
}
