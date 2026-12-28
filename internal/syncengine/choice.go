// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"log/slog"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Activity has no entry for a conversation with the assistant, nor for the place of a tile. When somebody chose between two
// copies, the other devices could not know which of these went by the choice and which a person had removed or moved
// before. So the copy says what went. It is encrypted with the copy, and older versions leave it out.

var placementTable = kernel.Placements.Table()

// Choice goes with a whole copy that somebody chose. Without one, a copy comes from an older version or nobody chose.
type Choice struct {
	Gone []Gone `json:"gone,omitempty"`
}

// Gone is a conversation or the place of a tile that went by a choice. Was has a fingerprint of each message that went, or
// of the place: a device that had something else lost nothing by the choice.
type Gone struct {
	RecordKey
	Was []string `json:"was"`
}

// Lost is what a choice took from a device.
type Lost struct {
	Talks []string // the names of the conversations
	Tile  bool
}

// Took returns what of the choice a device lost that had before and now has after.
func (c Choice) Took(before, after store.Dataset) Lost {
	var out Lost
	talks, left, tiles := talksByID(before.Conversations), talksByID(after.Conversations), tilesByKey(after.Placements)
	for _, g := range c.Gone {
		went := func(print string) bool { return slices.Contains(g.Was, print) }
		switch g.Table {
		case conversationTable:
			had := talks[g.ID]
			if had == nil {
				continue
			}
			var stays map[string]domain.ChatMessage
			if t := left[g.ID]; t != nil {
				stays = messagesByKey(t.Messages)
			}
			if slices.ContainsFunc(had.Messages, func(m domain.ChatMessage) bool {
				_, there := stays[messageKey(m)]
				return !there && went(printOf(messageKey(m)))
			}) {
				out.Talks = append(out.Talks, had.Title)
			}
		case placementTable:
			at := slices.IndexFunc(before.Placements, func(p domain.Placement) bool { return TileKey(p) == g.ID })
			if at >= 0 && went(placePrint(before.Placements[at])) && placePrint(tiles[g.ID]) != placePrint(before.Placements[at]) {
				out.Tile = true
			}
		}
	}
	return out
}

// TileKey is the id under which the place of a tile is stored: two pages can have the same tile.
func TileKey(p domain.Placement) string { return p.Surface + "/" + p.ID }

// GoneTiles returns the places in dropped of the tiles that moved asks for and that are elsewhere in kept, or not there.
func GoneTiles(dropped, kept store.Dataset, moved func(id string) bool) []domain.Placement {
	stays := tilesByKey(kept.Placements)
	var out []domain.Placement
	for _, p := range dropped.Placements {
		if moved(TileKey(p)) && placePrint(p) != placePrint(stays[TileKey(p)]) {
			out = append(out, p)
		}
	}
	return out
}

func tilesByKey(all []domain.Placement) map[string]domain.Placement {
	out := make(map[string]domain.Placement, len(all))
	for _, p := range all {
		out[TileKey(p)] = p
	}
	return out
}

// keptWhole says what of the server goes when this device keeps its own copy. pending are the changes of this device since both
// had the same.
func keptWhole(kept, server []byte, colliding []RecordKey, pending []store.RecordChange) *Choice {
	here := map[RecordKey]bool{}
	for _, c := range pending {
		here[RecordKey{Table: c.Table, ID: c.ID}] = true
	}
	return choiceOf(kept, server, pending, true, func(id string, _ store.Dataset) bool {
		key := RecordKey{Table: placementTable, ID: id}
		return !here[key] || slices.Contains(colliding, key)
	})
}

// combined says which places of tiles of the server go when both copies are combined and the one of this device counts.
// Conversations keep every message then.
func combined(merged, server []byte, colliding []RecordKey, pending []store.RecordChange) *Choice {
	return choiceOf(merged, server, pending, false, func(id string, kept store.Dataset) bool {
		if len(colliding) == 0 && len(pending) == 0 {
			_, both := tilesByKey(kept.Placements)[id]
			return both
		}
		return slices.Contains(colliding, RecordKey{Table: placementTable, ID: id})
	})
}

// choiceOf returns nil when a copy cannot be read. The other devices then judge as they do without a word about it.
func choiceOf(keptJSON, droppedJSON []byte, pending []store.RecordChange, talks bool, moved func(id string, kept store.Dataset) bool) *Choice {
	kept, err := store.Import(keptJSON)
	if err != nil {
		slog.Warn("the other devices do not hear what went with a choice", "error", err)
		return nil
	}
	dropped, err := store.Import(droppedJSON)
	if err != nil {
		slog.Warn("the other devices do not hear what went with a choice", "error", err)
		return nil
	}
	out := &Choice{}
	for _, p := range GoneTiles(dropped, kept, func(id string) bool { return moved(id, kept) }) {
		out.Gone = append(out.Gone, Gone{RecordKey: RecordKey{Table: placementTable, ID: TileKey(p)}, Was: []string{placePrint(p)}})
	}
	if !talks {
		return out
	}
	lost, err := lostTalks(dropped, kept, pending)
	if err != nil {
		slog.Warn("the other devices do not hear what went with a choice", "error", err)
		return nil
	}
	for _, t := range lost {
		g := Gone{RecordKey: talkKey(t.talk.ID)}
		for _, m := range t.messages {
			g.Was = append(g.Was, printOf(messageKey(m)))
		}
		out.Gone = append(out.Gone, g)
	}
	return out
}

// choiceIn puts together what the whole copies among batches say of the choices that made them. It is nil when one of them
// says nothing.
func choiceIn(batches []ChangeBatch) *Choice {
	var out *Choice
	for _, b := range batches {
		if b.Kind != BatchKindSnapshot {
			continue
		}
		if b.Choice == nil {
			return nil
		}
		if out == nil {
			out = &Choice{}
		}
		out.Gone = append(out.Gone, b.Choice.Gone...)
	}
	return out
}

// printOf is a short fingerprint: long enough to tell what one household has apart.
func printOf(s string) string { return HashBytes([]byte(s))[:16] }

func placePrint(p domain.Placement) string {
	raw, err := json.Marshal(p)
	if err != nil {
		return ""
	}
	return printOf(string(raw))
}
