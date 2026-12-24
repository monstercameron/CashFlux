// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// The words about a photo are for somebody who cannot see it, so they go when the photo does (#328). This form
// has no field for them, but it changes photos that got their words elsewhere.
func TestAGoalsPhotoIsAddedReplacedAndRemovedInItsForm(t *testing.T) {
	const first, second = "data:image/png;base64,Zmlyc3Q=", "data:image/png;base64,c2Vjb25k"
	app := primaryAccountsGoalsApp(t)
	for _, id := range []string{"trip", "roof"} {
		goal := domain.Goal{ID: id, Name: id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, TargetAmount: money.New(50000, "USD"), CurrentAmount: money.New(0, "USD")}
		if err := app.PutGoal(goal); err != nil {
			t.Fatal(err)
		}
	}
	goal := func(id string) domain.Goal {
		all := app.Goals()
		i := slices.IndexFunc(all, func(g domain.Goal) bool { return g.ID == id })
		if i < 0 {
			t.Fatalf("the goal %s is gone", id)
		}
		return all[i]
	}
	say := func(words string) {
		t.Helper()
		g := goal("trip")
		g.GoalImageText = words
		if err := app.PutGoal(g); err != nil {
			t.Fatal(err)
		}
	}
	f := render.New(t)
	defer f.Cleanup()
	f.Render(ui.CreateElement(GoalEditForm, GoalEditFormProps{GoalID: "trip", Mode: uistate.GoalEditModeEdit}))
	f.Stabilize()
	browser := fakeImportFileBrowser(t)
	choose := func(read int, name, data string) string {
		t.Helper()
		before := goal("trip").GoalImageArtifactID
		byTestID(f, "button", "goal-add-photo-trip").Click()
		browser.Call("choose", importTestFile(name, "image/png", 6))
		browser.Call("finish", read, data)
		for range 200 { // It is kept outside the event, because the browser's store may have to be waited for.
			if goal("trip").GoalImageArtifactID != before {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		f.Stabilize()
		g := goal("trip")
		if g.GoalImageArtifactID == before {
			t.Fatalf("%s was not attached", name)
		}
		if g.GoalImageText != "" {
			t.Errorf("%s has the words of another picture: %q", name, g.GoalImageText)
		}
		return g.GoalImageArtifactID
	}
	shows := func(data string) {
		t.Helper()
		frame := byTestID(f, "div", "goal-photo-trip")
		if frame == nil {
			t.Fatal("the form shows no photo")
		}
		pictures := f.AllByTag("img")
		if len(pictures) != 1 || pictures[0].Attr("src") != data || pictures[0].Attr("alt") != "Photo for trip" {
			t.Fatalf("the form shows %d pictures, not the chosen one", len(pictures))
		}
	}

	one := choose(0, "first.png", first)
	shows(first)
	say("The bay from the hotel")
	two := choose(1, "second.png", second)
	shows(second)
	say("The same bay at night")

	byTestID(f, "button", "goal-remove-photo-trip").Click()
	f.Stabilize()
	if g := goal("trip"); g.GoalImageArtifactID != "" || g.GoalImageText != "" {
		t.Errorf("after it was removed the goal still has the photo %q with the words %q", g.GoalImageArtifactID, g.GoalImageText)
	}
	if byTestID(f, "div", "goal-photo-trip") != nil || byTestID(f, "button", "goal-remove-photo-trip") != nil {
		t.Error("the form still shows the removed photo")
	}
	for _, id := range []string{one, two} {
		if !slices.ContainsFunc(app.Artifacts(), func(a domain.Artifact) bool { return a.ID == id }) {
			t.Errorf("the file %s is gone from Files", id)
		}
	}
	if g := goal("roof"); g.GoalImageArtifactID != "" {
		t.Error("the photo went to another goal too")
	}
}
