// SPDX-License-Identifier: MIT

package appstate

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

func carrying(id, contents string) domain.Artifact {
	return domain.Artifact{ID: id, Name: "Roof", Kind: "image", File: "roof.png", MIME: "image/png", Size: len(contents), Bytes: []byte(contents)}
}

func raw(t *testing.T, value any) json.RawMessage {
	t.Helper()
	out, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func blank(t *testing.T) *App {
	t.Helper()
	a, err := New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// Contents that a restore put into a record stay on the device. That they leave the record is nothing to
// tell others, and a new name is.
func TestContentsOfFilesAreNotSent(t *testing.T) {
	full := carrying("photo", "picture")
	light, renamed := artifacts.Light(full), full
	renamed.Name = "New roof"
	change := func(before, after any) store.RecordChange {
		c := store.RecordChange{Table: "artifacts", ID: "photo"}
		if before != nil {
			c.Before = raw(t, before)
		}
		if after != nil {
			c.After = raw(t, after)
		}
		return c
	}
	for name, c := range map[string]struct {
		change store.RecordChange
		sent   int
	}{
		"moved": {change(full, light), 0}, "put back": {change(light, full), 0}, "restored": {change(nil, full), 1},
		"renamed": {change(full, renamed), 1}, "removed": {change(full, nil), 1},
	} {
		got := ChangesForOthers([]store.RecordChange{c.change})
		if len(got) != c.sent || bytes.Contains(raw(t, got), []byte(`"bytes"`)) {
			t.Errorf("%s: %s", name, raw(t, got))
		}
	}
	broken := store.RecordChange{Table: "artifacts", ID: "photo", After: json.RawMessage(`{"bytes":1}`)}
	if got := ChangesForOthers([]store.RecordChange{broken}); len(got) != 0 {
		t.Errorf("a record that cannot be read is sent: %s", raw(t, got))
	}

	a := blank(t)
	if err := a.Store().PutArtifact(full); err != nil {
		t.Fatal(err)
	}
	out, err := a.ExportJSONForOthers()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte(`"bytes"`)) || !bytes.Contains(out, []byte("roof.png")) {
		t.Errorf("the household for others is %s", out)
	}
	if got := a.Artifacts(); string(got[0].Bytes) != "picture" {
		t.Error("the record here has lost its contents")
	}
}

// A file that is new here and comes from another device is noted as one whose contents are there, in the same
// step as its record. A file that was here already is not, and a file from a person's own backup is not.
func TestFilesFromOthersAreNoted(t *testing.T) {
	photo := artifacts.Light(carrying("photo", "picture"))
	change := []store.RecordChange{{Table: "artifacts", ID: "photo", After: raw(t, photo)}}
	whole := store.EmptyDataset()
	whole.Artifacts = []domain.Artifact{photo}
	text, err := store.Export(whole)
	if err != nil {
		t.Fatal(err)
	}
	byChange := func(a *App) error { return a.SaveChangesOfOthers(change, nil) }
	byWhole := func(a *App) error { _, err := a.ImportJSONWithBlobsNow(text); return err }
	for name, c := range map[string]struct {
		here  []domain.Artifact
		noted artifacts.Place
		come  func(*App) error
		want  artifacts.Place
	}{
		"a change":                    {nil, "", byChange, artifacts.CameAlone},
		"a household":                 {nil, "", byWhole, artifacts.CameAlone},
		"a change to a file here":     {[]domain.Artifact{photo}, artifacts.WasHere, byChange, artifacts.WasHere},
		"a household with one here":   {[]domain.Artifact{photo}, artifacts.WasHere, byWhole, artifacts.WasHere},
		"a change nobody noted":       {[]domain.Artifact{photo}, "", byChange, artifacts.Unsure},
		"one that was deleted here":   {nil, artifacts.WasHere, byChange, artifacts.CameAlone},
		"one deleted, in a household": {nil, artifacts.WasHere, byWhole, artifacts.CameAlone},
		"a file of a person":          {nil, "", func(a *App) error { return a.ImportJSON(text) }, artifacts.Unsure},
	} {
		a := blank(t)
		for _, file := range c.here {
			if err := a.Store().PutArtifact(file); err != nil {
				t.Fatal(err)
			}
		}
		if c.noted != "" {
			places := artifacts.Places{}
			places.Note("photo", c.noted)
			if err := a.SetKV(artifacts.PlacesKey, places.Text()); err != nil {
				t.Fatal(err)
			}
		}
		if err := c.come(a); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		saved, _ := a.GetKV(artifacts.PlacesKey)
		if got := artifacts.ReadPlaces(saved).Of("photo"); got != c.want || len(a.Artifacts()) != 1 {
			t.Errorf("%s: it is noted as %q, want %q", name, got, c.want)
		}
	}
}

// What another device says of a file does not take the contents out of the record here.
func TestContentsHereSurviveTheChangesOfOthers(t *testing.T) {
	own := carrying("photo", "picture")
	theirs := artifacts.Light(own)
	theirs.Name = "New roof"
	another := theirs
	another.Digest = "sha256-of-another"
	mine := own
	mine.Digest = "sha256-of-mine"
	for name, c := range map[string]struct {
		here, theirs domain.Artifact
		want         string
	}{
		"a new name":     {own, theirs, "picture"},
		"another file":   {mine, another, ""},
		"with contents":  {own, carrying("photo", "theirs"), "theirs"},
		"not a kept one": {artifacts.Light(own), theirs, ""},
	} {
		a := blank(t)
		if err := a.Store().PutArtifact(c.here); err != nil {
			t.Fatal(err)
		}
		changes, err := a.ChangesForHere([]store.RecordChange{{Table: "artifacts", ID: "photo", After: raw(t, c.theirs)}})
		if err != nil {
			t.Fatal(err)
		}
		var got domain.Artifact
		if err := json.Unmarshal(changes[0].After, &got); err != nil || string(got.Bytes) != c.want || got.Name != c.theirs.Name {
			t.Errorf("%s: a change makes it %q with %q, %v", name, got.Name, got.Bytes, err)
		}
		here, err := a.Store().Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		whole := store.EmptyDataset()
		whole.Artifacts = []domain.Artifact{c.theirs}
		KeepOwn(&whole, here)
		if string(whole.Artifacts[0].Bytes) != c.want {
			t.Errorf("%s: a whole household makes it %q", name, whole.Artifacts[0].Bytes)
		}
	}
	a := blank(t)
	if err := a.Store().PutArtifact(own); err != nil {
		t.Fatal(err)
	}
	for name, after := range map[string]json.RawMessage{"removed": nil, "unreadable": json.RawMessage("1")} {
		got, err := a.ChangesForHere([]store.RecordChange{{Table: "artifacts", ID: "photo", After: after}})
		if err != nil || !bytes.Equal(got[0].After, after) {
			t.Errorf("%s: %s, %v", name, got[0].After, err)
		}
	}
}
