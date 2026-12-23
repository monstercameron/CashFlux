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
	return settings.Service{OldWebKey: !o.gone}, nil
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
	if has(s, "Who answers")() || has(s, "Add key")() {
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
		return has(s, "Saved, ends in 9f1c")() && has(s, "Not tested yet")() && has(s, "Choosing this sends your key to https://ai.example to test it.")()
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

// Whoever enters a key is told when it will be gone, and not told so when it is kept.
func TestKeyThatIsForgotten(t *testing.T) {
	const says = "CashFlux forgets the key"
	s, _ := open(t, "/settings?view=ai&open=key", func(f *fake) { f.API = forgetful{f.API} })
	s.WaitFor("when the key goes", has(s, says))
	s, _ = open(t, "/settings?view=ai&open=key")
	s.WaitFor("the form", has(s, "Address of another service"))
	if has(s, says)() {
		t.Error("the key is kept")
	}
}
