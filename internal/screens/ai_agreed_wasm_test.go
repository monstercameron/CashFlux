// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// The quote of the day comes by itself only from the service that was set at the last press.
func TestTheQuoteAsksOnlyTheAgreedService(t *testing.T) {
	calls := fakeImportFetch(t)
	app := newR3EEditApp(t)
	browserstore.SetMemory("cashflux:ai-agreed", "")
	settings := app.Settings()
	settings.OpenAIKey = "fake-test-key"
	settings.OpenAIBaseURL = "http://localhost:11434/v1"
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	uistate.AIKeyEntered(settings.OpenAIKey)
	uistate.SetSmartFeatureEnabled(quoteCode, true) // from before anybody was asked for which service
	f := render.New(t)
	t.Cleanup(f.Cleanup)
	f.Render(ui.CreateElement(heroQuote, struct{}{}))
	f.Stabilize()
	if calls.Length() != 0 || !strings.Contains(f.Text(), settings.OpenAIBaseURL) {
		t.Fatalf("%d requests, and it says %q", calls.Length(), f.Text())
	}
	for _, button := range f.AllByTag("button") {
		if button.Attr("aria-label") == uistate.T("home.quoteNew") {
			button.Click()
			break
		}
	}
	f.Stabilize()
	if calls.Length() != 1 || !strings.HasPrefix(calls.Index(0).Get("url").String(), settings.OpenAIBaseURL) {
		t.Fatalf("%d requests after the press, and it says %q", calls.Length(), f.Text())
	}
}

// The person agrees in the import dialog to the service that it names. When another one is set, it asks again.
func TestTheImportAsksForEachService(t *testing.T) {
	_, current, dialog := mountImportController(t)
	c := current()
	settings := c.app.Settings()
	var sent []aiprovider.Service
	send := func(agreed aiprovider.Service, _ func(string, ai.Usage), _ func(string)) func() {
		sent = append(sent, agreed)
		return func() {}
	}
	set := func(address string) aiprovider.Service {
		t.Helper()
		settings.OpenAIBaseURL = address
		if err := c.app.PutSettings(settings); err != nil {
			t.Fatal(err)
		}
		return aiprovider.ServiceAt(address, false)
	}
	first := set("http://localhost:11434/v1")
	c.startAI(send, func(string) {})
	question := dialog()
	if question == nil || !strings.Contains(question.Message, "http://localhost:11434/v1") || len(sent) != 0 {
		t.Fatalf("%d requests before the answer to %+v", len(sent), question)
	}
	second := set("https://other.example/v1") // while the question is open
	question.OnResult(true, "")
	if len(sent) != 1 || sent[0] != first {
		t.Fatalf("%q", sent)
	}
	c.cancelAI()
	c.startAI(send, func(string) {})
	if next := dialog(); len(sent) != 1 || next == nil || next == question {
		t.Fatalf("it does not ask for the other service: %q", sent)
	}
	dialog().OnResult(true, "")
	c.cancelAI()
	c.startAI(send, func(string) {})
	if len(sent) != 3 || sent[1] != second || sent[2] != second {
		t.Fatalf("%q", sent)
	}
	c.cancelAI()
}
