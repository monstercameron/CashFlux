// SPDX-License-Identifier: MIT

package websync

import (
	"log/slog"
	"reflect"
	"slices"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

// Activity has no entry for a conversation with the assistant, nor for the place of a tile on a page. So what a choice
// drops of them is found by comparing the copies, and is named here.

var placementTable = kernel.Placements.Table()

// unrecordedDrops names the conversations and the places of tiles that go when one of the two copies is kept whole.
func unrecordedDrops(how settings.Resolution, kept, dropped store.Dataset, conflict syncengine.StoredConflict) ([]settings.DroppedChange, error) {
	var pending []store.RecordChange
	if how == settings.ResolveServer || how == settings.ResolveHere {
		pending = conflict.PendingChanges
	}
	out, err := lostTalks(dropped, kept, pending)
	if err != nil {
		return nil, err
	}
	waits := map[string]bool{} // the tiles that this device moved
	for _, c := range pending {
		if c.Table == placementTable {
			waits[c.ID] = true
		}
	}
	if tilesDiffer(dropped, kept, func(id string) bool {
		both := slices.Contains(conflict.CollidingKeys, syncengine.RecordKey{Table: placementTable, ID: id})
		return both || waits[id] == (how == settings.ResolveServer)
	}) {
		out = append(out, settings.DroppedChange{Kind: "layout"})
	}
	return out, nil
}

func lostTalks(dropped, kept store.Dataset, pending []store.RecordChange) ([]settings.DroppedChange, error) {
	titles, err := syncengine.LostTalks(dropped, kept, pending)
	if err != nil {
		return nil, err
	}
	var out []settings.DroppedChange
	for _, title := range titles {
		out = append(out, settings.DroppedChange{Kind: "conversation", Name: title})
	}
	return out, nil
}

// talksThatWentToo names the conversations of which a whole copy from another device does not have every message, when
// commands that were here went with it. Then somebody chose there. With no command gone, a conversation that is not in
// the copy was removed by a person, and nobody has to be told.
func talksThatWentToo(before, after store.Dataset, commands []auditlog.Entry) []settings.DroppedChange {
	if len(commands) == 0 {
		return nil
	}
	talks, err := lostTalks(before, after, nil)
	if err != nil {
		slog.Warn("the conversations that went with a choice could not be named", "error", err)
	}
	return talks
}

// tilesDiffer reports whether a tile of dropped that moved asks for is in another place in kept, or not there.
func tilesDiffer(dropped, kept store.Dataset, moved func(id string) bool) bool {
	stays := make(map[string]domain.Placement, len(kept.Placements))
	for _, p := range kept.Placements {
		stays[tileKey(p)] = p
	}
	return slices.ContainsFunc(dropped.Placements, func(p domain.Placement) bool {
		return moved(tileKey(p)) && !reflect.DeepEqual(p, stays[tileKey(p)])
	})
}

// tileKey is the id under which the place of a tile is stored: two pages can have the same tile.
func tileKey(p domain.Placement) string { return p.Surface + "/" + p.ID }

// movedTileDrops tells of tiles that both devices moved when both copies are combined, for the place on this device stays.
func movedTileDrops(conflict []syncengine.RecordKey, pending []store.RecordChange, local, server store.Dataset) []settings.DroppedChange {
	whole := len(conflict) == 0 && len(pending) == 0
	if tilesDiffer(server, local, func(id string) bool {
		if whole {
			return slices.ContainsFunc(local.Placements, func(p domain.Placement) bool { return tileKey(p) == id })
		}
		return slices.Contains(conflict, syncengine.RecordKey{Table: placementTable, ID: id})
	}) {
		return []settings.DroppedChange{{Kind: "layout"}}
	}
	return nil
}
