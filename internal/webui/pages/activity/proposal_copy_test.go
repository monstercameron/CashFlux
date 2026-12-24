// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package activity_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/activity"
)

type proposalEntries struct{ activity.API }

func (p proposalEntries) Page(ctx context.Context, view activity.View) (activity.Page, error) {
	out, err := p.API.Page(ctx, view)
	if err != nil {
		return out, err
	}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	out.Days = []activity.Day{{
		Date: now,
		Changes: []activity.Change{
			{ID: "p-send", When: now, Command: "assistant.send", Action: activity.Added, Kind: activity.Setting, Group: activity.Household, Records: 1},
			{ID: "p-decline", When: now, Command: "assistant.decline", Action: activity.Changed, Kind: activity.Setting, Group: activity.Household, Records: 1},
			{ID: "p-remove", When: now, Command: "assistant.remove", Action: activity.Removed, Kind: activity.Setting, Group: activity.Household, Records: 1},
			{ID: "p-ask", When: now, Command: "assistant.ask", Action: activity.Removed, Kind: activity.Setting, Group: activity.Household, Records: 1},
			{ID: "p-approve", When: now, Command: "assistant.approve", Action: activity.Added, Kind: activity.Transaction, Group: activity.Transactions, Name: "Coffee", Records: 1},
		},
	}}
	out.Found = len(out.Days[0].Changes)
	return out, nil
}

func TestAssistantProposalEntriesHavePlainNames(t *testing.T) {
	s := open(t, proposalEntries{newExample()}, "/activity?show=100")
	s.WaitFor("assistant entries", has(s, "Suggestion from the assistant declined"))
	for _, want := range []string{
		"Suggestion from the assistant saved",
		"Suggestion from the assistant declined",
		"Suggestion from the assistant removed",
		"Suggestion from the assistant replaced",
		"Transaction added: Coffee",
	} {
		if !has(s, want)() {
			t.Errorf("missing %q on screen:\n%s", want, s.Text())
		}
	}
	for _, bad := range []string{"Setting added", "Setting changed", "Setting removed"} {
		if has(s, bad)() {
			t.Errorf("unexpected generic setting label %q on screen", bad)
		}
	}
}
