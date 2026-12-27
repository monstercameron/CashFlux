// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package goals_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// jpeg is what the first bytes of a photo say. Nothing draws it off the browser.
const jpeg = "\xff\xd8\xff\xe0 a beach"

// photographed gives Japan trip a photo, and the household files to read it from.
func photographed(f *fake) {
	withFiles(f)
	f.edit = func(p *goals.Page) {
		for i := range p.Groups {
			for j := range p.Groups[i].Rows {
				if row := &p.Groups[i].Rows[j]; row.ID == "japan" {
					row.PhotoID = "beach"
				}
			}
		}
	}
	f.editGoal = func(g *goals.Goal) { g.PhotoID = "beach" }
}

func withFiles(f *fake) {
	f.photos = func(context.Context, string) (design.PickedFile, error) {
		return design.PickedFile{}, errors.New("missing")
	}
}

func TestAPhotoKeepsItsPlaceWhileItLoads(t *testing.T) {
	arrives := make(chan struct{})
	s := open(t, "/goals", photographed, func(f *fake) {
		f.photos = func(_ context.Context, id string) (design.PickedFile, error) {
			<-arrives
			return design.PickedFile{}, errors.New("damaged " + id)
		}
	})
	place := func() int { return len(s.QueryAll(`[data-way="japan"] [data-photo="beach"]`)) }
	s.WaitFor("a place for the photo", func() bool { return place() == 1 })
	if all := len(s.QueryAll("[data-photo]")); all != 1 {
		t.Errorf("%d places for one photo", all)
	}
	close(arrives)
	s.WaitFor("the goal without a photo", func() bool { return place() == 0 })
	if len(s.QueryAll(`[data-way="japan"]`)) != 1 || len(s.QueryAll("[data-way] img")) != 0 {
		t.Error("a photo that cannot be read left more than the goal")
	}
}

func TestAPhotoThatIsGoneSaysSo(t *testing.T) {
	s := open(t, "/goals?open=japan", photographed)
	s.drawerSays("The photo of this goal can't be shown here.", "See its file")
	for _, link := range s.QueryAll(`[role="dialog"] a`) {
		if href, _ := link.Attr("href"); link.Text() == "See its file" && href != "/artifacts?open=beach" {
			t.Errorf("the file is at %s", href)
		}
	}
}

func (s screen) picks(name, data string) {
	const field = `[role="dialog"] input[type="file"]`
	s.WaitFor("a place for a photo", func() bool { return len(s.QueryAll(field)) > 0 })
	s.QueryAll(field)[0].SelectFiles(device.NewMemoryFile(name, "image/heic", []byte(data)))
}

func TestAddPhoto(t *testing.T) {
	s := open(t, "/goals?open=japan", withFiles)
	s.more("Add a photo")
	s.drawerSays("Photo for Japan trip", "the place where it was taken is removed")
	s.picks("notes.txt", "no picture")
	s.WaitFor("a second try", func() bool { return strings.Contains(s.drawer(), "Try again") })
	if s.api.called("photo japan")() {
		t.Error("something that is no picture was kept")
	}
	s.picks("IMG 7.heic", jpeg)
	s.saves("photo japan", "Photo saved")
	if got := given[goals.Photo](t, s.api); got.FileID == "" || got.Name != "IMG 7.jpg" || got.MIME != "image/jpeg" || string(got.Data) != jpeg {
		t.Errorf("kept %+v", got)
	}
	if len(s.QueryAll("#photo-done svg")) == 0 {
		t.Error("Done button in photo drawer is missing its leading sign")
	}
	s.inDrawer("Done")
	s.drawerSays("Japan trip has $3,200 of $5,000.")
}

func TestWordsForAPhoto(t *testing.T) {
	s := open(t, "/goals?open=japan", photographed)
	s.more("Change photo")
	s.drawerSays("What does it show?")
	s.enter("What does it show?", " A temple in the snow ")
	s.inDrawer("Save the words")
	s.saves("words japan", "Words saved")
	if got := given[string](t, s.api); got != "A temple in the snow" {
		t.Errorf("the words are %q", got)
	}
}

func TestRemovePhoto(t *testing.T) {
	s := open(t, "/goals?open=japan", photographed)
	s.more("Remove photo")
	s.saves("show japan", "Photo removed. The file stays in Files.")
	if got := given[string](t, s.api); got != "" {
		t.Errorf("another photo took its place: %q", got)
	}
}

func TestNoPhotosWithoutFiles(t *testing.T) {
	s := open(t, "/goals?photo=japan", photographed, func(f *fake) { f.photos = nil })
	s.drawerSays("Japan trip has $3,200 of $5,000.")
	s.inDrawer("More")
	s.sees("Remove goal")
	if len(s.QueryAll("[data-photo]")) != 0 || strings.Contains(s.Text(), "Change photo") {
		t.Error("a photo is offered that nobody can read")
	}
}

func TestOnlyLookingAtAPhoto(t *testing.T) {
	s := open(t, "/goals?photo=japan", photographed, func(f *fake) {
		f.editGoal = func(g *goals.Goal) { g.CanEdit, g.PhotoID = false, "beach" }
	})
	s.drawerSays("Japan trip has $3,200 of $5,000.")
	if len(s.QueryAll(`[role="dialog"] input[type="file"]`)) != 0 {
		t.Error("somebody who may only look can add a photo")
	}
}
