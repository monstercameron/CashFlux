// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package activity_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/activity"
)

type fixedActivity struct {
	activity.API
	page    activity.Page
	details map[string]activity.Details
	plans   map[string]activity.Plan
}

func (f fixedActivity) Page(context.Context, activity.View) (activity.Page, error) {
	return f.page, nil
}
func (f fixedActivity) Change(_ context.Context, id string) (activity.Details, error) {
	return f.details[id], nil
}
func (f fixedActivity) Plan(_ context.Context, id string) (activity.Plan, error) {
	return f.plans[id], nil
}

func TestActivityKindsRoleAndPutBackWording(t *testing.T) {
	day := time.Date(2026, time.December, 20, 0, 0, 0, 0, time.UTC)
	changes := []activity.Change{
		{ID: "tile", Action: activity.Added, Kind: activity.Tile, Name: "Savings", Records: 1, Day: day, Source: activity.ByHand},
		{ID: "fig", Action: activity.Added, Kind: activity.Figure, Name: "Spare", Records: 1, Day: day, Source: activity.ByHand},
		{ID: "merch", Action: activity.Added, Kind: activity.Merchant, Name: "Cafe", Records: 1, Day: day, Source: activity.ByHand},
		{
			ID: "role", Action: activity.Changed, Kind: activity.Member, Name: "Sam", Records: 1, Day: day, Source: activity.ByHand,
			Fields: []activity.Field{{Key: activity.FieldRole, Now: "viewer", Before: nil}}, FieldCount: 1,
		},
	}
	removed := activity.Change{ID: "rem", Action: activity.Removed, Kind: activity.Tile, Name: "Old tile", Records: 1, Day: day, Source: activity.ByHand, State: activity.Undone}
	api := fixedActivity{
		page: activity.Page{
			Today: day, CanEdit: true, Matching: len(changes),
			Opening: activity.Opening{Case: activity.Unsigned, Count: len(changes)},
			Days:    []activity.Day{{Day: day, Changes: changes}},
		},
		plans: map[string]activity.Plan{
			"rem": {Change: removed, PutsBack: true, Effect: activity.Removed, Today: day},
		},
	}
	s := open(t, api, "/activity")
	for _, want := range []string{"Tile added: Savings", "Figure added: Spare", "Merchant name added: Cafe", "Role: Can look"} {
		s.WaitFor(want, has(s, want))
	}
	if strings.Contains(s.Text(), "Something added") {
		t.Errorf("page still says Something added:\n%s", s.Text())
	}
	if strings.Contains(s.Text(), "viewer") || strings.Contains(s.Text(), "was empty") {
		t.Errorf("page still shows raw role or was empty:\n%s", s.Text())
	}

	s = open(t, api, "/activity?undo=rem")
	s.WaitFor("put back wording", has(s, "Old tile will be put back."))
	if strings.Contains(s.Text(), "will be removed") {
		t.Errorf("put-back dialog says will be removed:\n%s", s.Text())
	}
}
