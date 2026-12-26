// SPDX-License-Identifier: MIT

package settings_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

func TestChoiceFieldDeduplicatesCaseInsensitively(t *testing.T) {
	_, api, _ := household(t)
	if _, err := api.AddField(t.Context(), settings.FieldDraft{
		ID:      "mood",
		For:     "account",
		Name:    "Mood",
		Kind:    settings.FieldChoice,
		Choices: []string{"Happy", "happy", "  HAPPY  ", "Calm"},
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := fieldOf(t, api, "mood").Choices
	want := []string{"Happy", "Calm"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("choices = %v, want %v", got, want)
	}
	if _, err := api.AddField(t.Context(), settings.FieldDraft{
		ID:      "mood2",
		For:     "account",
		Name:    "Mood 2",
		Kind:    settings.FieldChoice,
		Choices: []string{"Happy", "happy"},
	}); err == nil {
		t.Errorf("expected error when fewer than 2 unique case-insensitive choices remain")
	}
}
