// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/browserstore"
)

// What a person let the app ask by itself holds for the service that was set then, on this device only.
func TestAgreeingToAIByAPress(t *testing.T) {
	app := txFilterInitialApp(t)
	before := browserstore.GetString(aiAgreedKey)
	browserstore.SetMemory(aiAgreedKey, "")
	t.Cleanup(func() { browserstore.SetMemory(aiAgreedKey, before) })
	set := func(address string) {
		t.Helper()
		s := app.Settings()
		s.OpenAIBaseURL = address
		if err := app.PutSettings(s); err != nil {
			t.Fatal(err)
		}
	}
	agreed := func(feature string, want bool) {
		t.Helper()
		if _, now := AgreedAI(feature, false); now != want {
			t.Errorf("%s at %q: %v", feature, app.Settings().OpenAIBaseURL, now)
		}
	}
	const own, other = "http://localhost:11434/v1", "https://other.example/v1"
	set(own)
	agreed("quote", false)
	AgreeToAI("quote", false)
	agreed("quote", true)
	agreed(AIQuestions, false)
	set(other)
	agreed("quote", false)
	set(own)
	agreed("quote", true)
	if _, now := AgreedAI("quote", true); now {
		t.Error("it holds for the household's server too")
	}
	set(other)
	AgreeToAI("quote", false)
	agreed("quote", true)
	set(own)
	agreed("quote", false)
	set("not an address")
	AgreeToAI("quote", false)
	agreed("quote", false)
	set(other)
	agreed("quote", true) // the press while there was no service changed nothing
	file, err := app.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(file), aiAgreedKey) {
		t.Error("it is in the file of the household")
	}
	browserstore.SetMemory(aiAgreedKey, "{")
	agreed("quote", false)
}
