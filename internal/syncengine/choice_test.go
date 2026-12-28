// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

func talkWith(ids ...string) store.Dataset {
	c := domain.Conversation{ID: "talk", Title: "Food in March"}
	for _, id := range ids {
		c.Messages = append(c.Messages, domain.ChatMessage{ID: id, Role: "user", Text: id})
	}
	return store.Dataset{Conversations: []domain.Conversation{c}}
}

func tileAt(place string) store.Dataset {
	return store.Dataset{Placements: []domain.Placement{{Surface: "dashboard", ID: "spent", SourceLibKey: place}}}
}

func rawCopy(t *testing.T, ds store.Dataset) []byte {
	t.Helper()
	raw, err := json.Marshal(ds)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Only a device that had what went is told.
func TestAChoiceTookWhatTheDeviceHad(t *testing.T) {
	talk := keptWhole(rawCopy(t, talkWith("m1", "n1")), rawCopy(t, talkWith("m1", "n0")), nil, nil)
	tile := keptWhole(rawCopy(t, tileAt("top")), rawCopy(t, tileAt("right")), nil, nil)
	if talk == nil || tile == nil || len(talk.Gone) != 1 || len(tile.Gone) != 1 {
		t.Fatalf("the copies say %+v and %+v", talk, tile)
	}
	for _, c := range []struct {
		name          string
		choice        *Choice
		before, after store.Dataset
		talks         int
		tile          bool
	}{
		{"had the message", talk, talkWith("m1", "n0"), talkWith("m1", "n1"), 1, false},
		{"had not heard of it yet", talk, talkWith("m1"), store.Dataset{}, 0, false},
		{"has it still", talk, talkWith("m1", "n0"), talkWith("m1", "n0", "n1"), 0, false},
		{"had the place", tile, tileAt("right"), tileAt("top"), 0, true},
		{"had the place before that", tile, tileAt("left"), tileAt("top"), 0, false},
		{"has the place still", tile, tileAt("right"), tileAt("right"), 0, false},
		{"had no tile", tile, store.Dataset{}, tileAt("top"), 0, false},
	} {
		if got := c.choice.Took(c.before, c.after); len(got.Talks) != c.talks || got.Tile != c.tile {
			t.Errorf("%s: %+v, want %d conversations and tile %v", c.name, got, c.talks, c.tile)
		}
	}
}

// A copy of an older version says nothing, and then nobody knows whether there was a choice.
func TestAChoiceIsKnownOnlyWhenEveryCopySaysSo(t *testing.T) {
	with := ChangeBatch{Kind: BatchKindSnapshot, Choice: &Choice{Gone: []Gone{{RecordKey: talkKey("talk"), Was: []string{"a"}}}}}
	nothing := ChangeBatch{Kind: BatchKindSnapshot, Choice: &Choice{}}
	old, records := ChangeBatch{Kind: BatchKindSnapshot}, ChangeBatch{Kind: BatchKindRecords}
	if got := choiceIn([]ChangeBatch{with, records, nothing, with}); got == nil || len(got.Gone) != 2 {
		t.Errorf("two choices are read as %+v", got)
	}
	if got := choiceIn([]ChangeBatch{nothing}); got == nil {
		t.Error("a choice that took nothing is not known as one")
	}
	for _, batches := range [][]ChangeBatch{{with, old}, {records}, nil} {
		if got := choiceIn(batches); got != nil {
			t.Errorf("%+v is read as the choice %+v", batches, got)
		}
	}
}

// The mark goes with the batch, a version that does not know it reads the rest, and the batch of such a version is read.
func TestAChoiceGoesWithTheCopy(t *testing.T) {
	entry := OutboxEntry{ChangeID: "1", WorkspaceID: "w", DeviceID: "d", Kind: BatchKindSnapshot, SnapshotJSON: json.RawMessage(`{}`), QueuedAt: time.Unix(1, 0), Version: BatchFormatVersion, Choice: &Choice{}}
	raw, err := entry.ToBatch().Encode()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := DecodeChangeBatch(raw); err != nil || got.Choice == nil {
		t.Errorf("read %+v, %v", got, err)
	}
	entry.Choice = nil
	if raw, err = entry.ToBatch().Encode(); err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil || fields["choice"] != nil {
		t.Errorf("a copy that nobody chose says %v, %v", fields["choice"], err)
	}
}
