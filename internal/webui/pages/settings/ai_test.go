// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"context"
	"sync"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// oldKey is a device without an AI service that still holds the key of an earlier version.
type oldKey struct {
	settings.API
	mu    sync.Mutex
	stuck bool
	gone  bool
}

func (o *oldKey) Service(context.Context) (settings.Service, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return settings.Service{OldWebKey: !o.gone, CanEdit: true}, nil
}

func (o *oldKey) RemoveOldWebKey(context.Context) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stuck {
		o.stuck = false
		return &kernel.InvalidError{Problems: []kernel.Problem{{Code: settings.ProblemDamaged}}}
	}
	o.gone = true
	return nil
}

// The key that nothing uses any more can be removed, also while AI is not there yet.
func TestOldWebKey(t *testing.T) {
	s, _ := open(t, "/settings?view=ai", func(f *fake) { f.API = &oldKey{API: f.API, stuck: true} })
	s.WaitFor("the line", has(s, "Your key for searching the web is no longer used."))
	if has(s, "Answer questions and read files")() || has(s, "Add key")() {
		t.Errorf("something is offered that cannot work:\n%s", s.Text())
	}
	s.Press("button", "Remove it")
	s.WaitFor("what happens", has(s, "Files you saved with the old app may still hold it"))
	s.Press("button", "Remove key")
	s.WaitFor("the damaged copy", has(s, "A copy kept on this device is damaged"))
	s.Press("button", "Remove key")
	s.WaitFor("the key to be gone", func() bool {
		return has(s, "The key is gone from this device.")() && gone(s, "is no longer used")()
	})
}

// While AI is off a key is only saved. The page names the address before anything sends the key.
func TestKeyIsTestedOnlyWhenAIIsOn(t *testing.T) {
	off := func(f *fake) {
		if err := f.API.RemoveKey(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	s, api := open(t, "/settings?view=ai&open=key", off)
	s.WaitFor("nothing is sent", has(s, "AI is off, so nothing is sent"))
	s.Fill("Key for the AI service", "sk-example-9f1c")
	s.Fill("Address of another service", "https://ai.example")
	s.Press("button", "Save key")
	s.WaitFor("the key", func() bool {
		return has(s, "Saved, ends in 9f1c")() && has(s, "Not tested yet")() && has(s, "Turning this on sends your key to https://ai.example to test it.")()
	})
	if now, err := api.Service(t.Context()); err != nil || now.Mode != settings.AIOff {
		t.Errorf("got %+v, %v", now, err)
	}
	s, _ = open(t, "/settings?view=ai&open=key")
	s.WaitFor("where it goes", has(s, "Testing sends the key to OpenAI (api.openai.com)."))
	s.Find("button", "Test and save key")
}

// forgetful is a device without a place to keep a key.
type forgetful struct{ settings.API }

func (f forgetful) Service(ctx context.Context) (settings.Service, error) {
	now, err := f.API.Service(ctx)
	now.Forgets = true
	return now, err
}

// Whoever enters a key is told that it will be gone, and whether the rest goes with it.
func TestKeyThatIsForgotten(t *testing.T) {
	const all, key = "CashFlux forgets the key, the model and the limit", "CashFlux forgets the key when you close it"
	s, _ := open(t, "/settings?view=ai&open=key", func(f *fake) { f.API = forgetful{f.API} })
	s.WaitFor("that all goes", has(s, all))
	s, _ = open(t, "/settings?view=ai&open=key")
	s.WaitFor("that the key goes", has(s, key))
	if has(s, all)() {
		t.Error("the model and the limit are kept")
	}
}

// Remembering the key is off by default; turning it on remembers the key and
// switching it off removes the saved key at once while keeping it for this session.
func TestRememberKeyChoice(t *testing.T) {
	const label = "Remember my key on this device"
	off := func(f *fake) {
		if err := f.API.RemoveKey(t.Context()); err != nil {
			t.Fatal(err)
		}
	}

	// Default (off): saving without flipping the switch leaves Remembered false.
	s, api := open(t, "/settings?view=ai&open=key", off)
	s.WaitFor("remember choice", has(s, label))
	s.Fill("Key for the AI service", "sk-session-only-4321")
	s.Press("button", "Save key")
	s.WaitFor("session-only detail", has(s, "Only for this session. Nothing is saved on this device."))
	if now, err := api.Service(t.Context()); err != nil || now.Remembered || now.KeyEnd != "4321" {
		t.Fatalf("after default save: %+v, %v", now, err)
	}

	// Turning the switch on remembers the key; turning it off removes the saved key at once.
	s.Press("switch", label)
	s.WaitFor("remembered detail", has(s, "Kept on this device until you turn this off or remove the key."))
	if now, err := api.Service(t.Context()); err != nil || !now.Remembered {
		t.Fatalf("after switching on: %+v, %v", now, err)
	}
	s.Press("switch", label)
	s.WaitFor("forgotten again", has(s, "Only for this session. Nothing is saved on this device."))
	if now, err := api.Service(t.Context()); err != nil || now.Remembered || now.KeyEnd != "4321" {
		t.Fatalf("after switching off: %+v, %v", now, err)
	}

	// Opting in directly inside the Add key form updates its explanatory copy and passes Remember=true.
	s, api = open(t, "/settings?view=ai&open=key", off)
	s.WaitFor("remember choice in form", has(s, label))
	if !has(s, "CashFlux forgets the key when you close it.")() || !has(s, "Off by default. Leave this off to keep the key for this session only; nothing is saved on this device.")() {
		t.Fatalf("expected session-only copy when switch is off:\n%s", s.Text())
	}
	s.Fill("Key for the AI service", "sk-remembered-8765")
	s.Press("switch", label)
	s.WaitFor("dialog copy updates when remember is on", func() bool {
		return has(s, "CashFlux keeps the key on this device until you turn this off or remove it.")() &&
			has(s, "Kept on this device until you turn this off or remove the key.")() &&
			gone(s, "CashFlux forgets the key when you close it.")() &&
			gone(s, "Off by default. Leave this off")()
	})
	s.Press("switch", label)
	s.WaitFor("dialog copy reverts when remember is off", func() bool {
		return has(s, "CashFlux forgets the key when you close it.")() &&
			has(s, "Off by default. Leave this off to keep the key for this session only; nothing is saved on this device.")()
	})
	s.Press("switch", label)
	s.Press("button", "Save key")
	s.WaitFor("kept after form opt-in", has(s, "Kept on this device until you turn this off or remove the key."))
	if now, err := api.Service(t.Context()); err != nil || !now.Remembered || now.KeyEnd != "8765" {
		t.Fatalf("after form opt-in: %+v, %v", now, err)
	}

	// On a device that cannot keep keys, the choice is not offered.
	s, _ = open(t, "/settings?view=ai&open=key", func(f *fake) { f.API = forgetful{f.API} })
	s.WaitFor("forgets text", has(s, "CashFlux forgets the key, the model and the limit"))
	if has(s, label)() {
		t.Error("offered to remember the key on a device that forgets everything")
	}
}

// noKeys is a device without any key.
func noKeys(t *testing.T) func(*fake) {
	return func(f *fake) {
		if err := f.API.RemoveKey(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

// Two keys can be missing. In a list of the buttons alone, as a screen reader gives it, each says which it adds.
func TestEachMissingKeyHasAButtonOfItsOwn(t *testing.T) {
	s, _ := open(t, "/settings?view=ai", noKeys(t))
	s.WaitFor("the keys", has(s, "Key for Jev"))
	for _, name := range []string{"Add key: Key for the AI service", "Add key: Key for Jev"} {
		if len(s.QueryAll(`button[aria-label="`+name+`"]`)) != 1 {
			t.Errorf("no button is called %q", name)
		}
	}
}

// Turning a service on without a key asks for the key first, and is done in one go.
func TestSwitchesAskForAKey(t *testing.T) {
	s, api := open(t, "/settings?view=ai", noKeys(t))
	s.WaitFor("the switches", has(s, "Answer questions and read files"))
	s.Press("switch", "Answer questions and read files")
	s.WaitFor("the form", has(s, "Testing sends the key to OpenAI (api.openai.com)."))
	s.Fill("Key for the AI service", "sk-example-9f1c")
	s.Press("button", "Test key and turn on")
	s.WaitFor("AI on", has(s, "The key works, and AI is on"))
	s.Press("switch", "Suggest categories")
	s.WaitFor("the form for Jev", has(s, "You get one at typesafe.ai."))
	s.Fill("Key for Jev", "ts-example-7d2e")
	s.Press("button", "Test key and turn on")
	s.WaitFor("Jev on", has(s, "The key works, and Jev is on"))
	now, err := api.Service(t.Context())
	if err != nil || now.Mode != settings.AIKey || !now.Jev.On || now.Jev.KeyEnd != "7d2e" || now.KeyEnd != "9f1c" {
		t.Errorf("got %+v, %v", now, err)
	}
}

// The way to OpenAI is a switch, and there is none for a service of one's own.
func TestRelaySwitch(t *testing.T) {
	s, api := open(t, "/settings?view=ai")
	s.WaitFor("the switch", has(s, "Send through the CashFlux server"))
	s.Press("switch", "Send through the CashFlux server")
	s.WaitFor("the change", func() bool { now, err := api.Service(t.Context()); return err == nil && now.Relay })
	if err := api.SetKey(t.Context(), settings.KeyDraft{Key: "sk-example-9f1c", Address: "https://ai.example"}); err != nil {
		t.Fatal(err)
	}
	s, _ = open(t, "/settings?view=ai", func(f *fake) {
		if err := f.API.SetKey(t.Context(), settings.KeyDraft{Key: "sk-example-9f1c", Address: "https://ai.example"}); err != nil {
			t.Fatal(err)
		}
	})
	s.WaitFor("the own service", has(s, "https://ai.example"))
	if has(s, "Send through the CashFlux server")() {
		t.Error("the server passes nothing on to an own service")
	}
}
