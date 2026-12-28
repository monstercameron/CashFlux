// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package assistant_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/assistant"
)

// moving is the example with settings that name another service from some moment on.
type moving struct {
	told
	// slow, when there is one, holds back what the drawer shows for payments and shops.
	slow chan struct{}

	at           sync.Mutex
	named, shown string
}

func (m *moving) moveTo(service string) {
	m.at.Lock()
	defer m.at.Unlock()
	m.named = service
}

func (m *moving) Preview(ctx context.Context, id string, share assistant.Share) (assistant.Preview, error) {
	if m.slow != nil && share == assistant.Detail {
		<-m.slow
	}
	out, err := m.told.Preview(ctx, id, share)
	m.at.Lock()
	defer m.at.Unlock()
	out.Service.Name, m.shown = m.named, m.named
	return out, err
}

func (m *moving) Allow(ctx context.Context, id string, share assistant.Share) (kernel.Receipt, error) {
	m.at.Lock()
	seen := m.shown == m.named
	m.at.Unlock()
	if !seen {
		return kernel.Receipt{}, kernel.ErrConflict
	}
	return m.told.Allow(ctx, id, share)
}

func (m *moving) SwitchOn(ctx context.Context, id string, share assistant.Share, often assistant.Often) (kernel.Receipt, error) {
	m.at.Lock()
	seen := m.shown == m.named
	m.at.Unlock()
	if !seen {
		return kernel.Receipt{}, kernel.ErrConflict
	}
	return m.told.SwitchOn(ctx, id, share, often)
}

// What was allowed for another service does not hold for this one. The page says so, and the same choice
// can be agreed to again without changing anything first.
func TestAHelperOfAnotherService(t *testing.T) {
	api := &told{API: page.Example()}
	s := open(t, api, "/assistant?view=automations")
	s.WaitFor("that it sends nothing", has(s, "It was allowed for another AI service. It sends nothing until somebody allows it for OpenAI."))
	if n := strings.Count(s.Text(), "It may send"); n != 1 {
		t.Errorf("%d helpers may send something, not only the one that was allowed for this service", n)
	}
	s.Press("button", "Check and allow: Look for cheaper bills")
	s.WaitFor("what it would send", has(s, "When this runs by itself, it sends this to OpenAI each time."))
	api.was(t)
	s.Press("button", "Allow for OpenAI")
	s.WaitFor("it to be allowed", lacks(s, "It was allowed for another AI service."))
	if n := strings.Count(s.Text(), "It may send totals to OpenAI"); n != 2 {
		t.Errorf("%d helpers may send totals, not 2", n)
	}
	if !isOn(s, "Look for cheaper bills")() {
		t.Error("it is off")
	}
	api.was(t, "allow bills totals")
}

// It can be switched off for good as well, without allowing anything.
func TestAHelperOfAnotherServiceIsSwitchedOff(t *testing.T) {
	api := &told{API: page.Example()}
	s := open(t, api, "/assistant?view=automations")
	s.Press("switch", "Look for cheaper bills")
	s.WaitFor("it to be off", func() bool { return !isOn(s, "Look for cheaper bills")() })
	api.was(t, "set bills never")
}

// Somebody agrees to the service the drawer names. When the settings name another one by then, nothing
// is agreed: the drawer stays and names that one.
func TestTheServiceChangesBeforeThePress(t *testing.T) {
	api := &moving{told: told{API: page.Example()}, named: "OpenAI"}
	s := open(t, api, "/assistant?view=automations&send=week")
	s.WaitFor("the first service", has(s, "it sends this to OpenAI each time"))
	api.moveTo("Example AI")
	s.Press("button", "Allow and switch on")
	s.WaitFor("the other service", has(s, "it sends this to Example AI each time"))
	if !has(s, "The AI service was changed meanwhile. Check who would get this now.")() {
		t.Errorf("it does not say that the service changed: %s", s.Text())
	}
	api.was(t)
	s.Press("button", "Allow and switch on")
	s.WaitFor("it to be on", isOn(s, "Look back at the week"))
	api.was(t, "allow and set week totals monthly")
}

// The drawer names the new service also when it reads it by the way.
func TestTheServiceChangesWhileSomebodyChooses(t *testing.T) {
	api := &moving{told: told{API: page.Example()}, named: "OpenAI"}
	s := open(t, api, "/assistant?view=automations&send=month")
	s.WaitFor("the first service", has(s, "it sends this to OpenAI each time"))
	api.moveTo("Example AI")
	s.Press("radio", "Payments and shops too")
	s.WaitFor("the other service", has(s, "it sends this to Example AI each time"))
	if !has(s, "The AI service was changed meanwhile.")() {
		t.Errorf("it does not say that the service changed: %s", s.Text())
	}
}

func TestHelperConsentFallsBackWhenServiceNameIsEmpty(t *testing.T) {
	api := &moving{told: told{API: page.Example()}, named: ""}
	s := open(t, api, "/assistant?view=automations&send=week")
	s.WaitFor("fallback service name", has(s, "When this runs by itself, it sends this to the AI service each time."))
}

// The button agrees to what the drawer shows, so it waits until that is what was chosen.
func TestTheButtonWaitsForTheChoice(t *testing.T) {
	api := &moving{told: told{API: page.Example()}, named: "OpenAI", slow: make(chan struct{})}
	s := open(t, api, "/assistant?view=automations&send=month")
	s.Press("radio", "Payments and shops too")
	s.WaitFor("the button to wait", func() bool {
		busy, _ := s.Find("button", "Save changes").Attr("aria-busy")
		return busy == "true"
	})
	close(api.slow)
	s.Press("button", "Save changes")
	s.WaitFor("the new choice", has(s, "It may send payments and shops to OpenAI"))
	api.was(t, "allow month detail")
}

// What a conversation allowed another service does not hold for this one. The page says so, and the next
// question asks before anything is sent.
func TestAConversationOfAnotherService(t *testing.T) {
	api := &watched{API: page.Example()}
	s := open(t, api, "/assistant?open=year")
	s.WaitFor("that it gets nothing", has(s, "Allowed for another AI service. OpenAI gets nothing before you agree"))
	if has(s, "Sends totals")() || !has(s, "From Example AI, which saw totals")() {
		t.Errorf("it names the wrong service: %s", s.Text())
	}
	s.User.Type(box(s), "Write a poem about rain")
	s.Press("button", "Send")
	s.WaitFor("what would be sent", has(s, "This cannot be answered on this device. OpenAI can"))
	if n := len(api.sendings()); n != 0 {
		t.Fatalf("%d requests before anybody agreed", n)
	}
	s.Press("button", "Send to OpenAI")
	s.WaitFor("the new consent", has(s, "Sends totals to OpenAI"))
	if n := len(api.sendings()); n != 1 {
		t.Errorf("%d requests, not 1", n)
	}
}

// It can be allowed for this service without a question, and nothing is sent then.
func TestAllowingAConversationAgain(t *testing.T) {
	api := &watched{API: page.Example()}
	s := open(t, api, "/assistant?open=year&send=year")
	s.WaitFor("whom it is for", has(s, "This holds for this conversation and OpenAI until you change it."))
	s.Press("button", "Allow for OpenAI")
	s.WaitFor("the new consent", has(s, "Sends totals to OpenAI"))
	if n := len(api.sendings()); n != 0 {
		t.Errorf("%d requests", n)
	}
}

// overtaken is the example with a request that is refused once, because something changed after the
// person agreed.
type overtaken struct {
	watched
	once sync.Once
}

func (o *overtaken) Send(ctx context.Context, s assistant.Sending, words func(string)) (out assistant.Message, err error) {
	o.once.Do(func() { err = kernel.ErrConflict })
	if err != nil {
		return out, err
	}
	return o.watched.Send(ctx, s, words)
}

// Then the person is asked again, and nothing is sent before they agree once more.
func TestARequestThatWasOvertaken(t *testing.T) {
	api := &overtaken{watched: watched{API: page.Example()}}
	s := open(t, api, "/assistant?open=failed")
	s.Press("button", "Ask again")
	s.WaitFor("the reason", has(s, "Something changed meanwhile, so nothing was sent. Check it once more."))
	s.Press("button", "Send to OpenAI")
	s.WaitFor("the drawer to close", lacks(s, "Something changed meanwhile"))
	s.WaitFor("the request", func() bool { return len(api.sendings()) == 1 })
	if got := api.sendings()[0]; got.Stamp == "" {
		t.Error("it was sent without what the person looked at")
	}
}

func TestPreviewDrawerHasSingleLiveRegion(t *testing.T) {
	s := open(t, page.Example(), "/assistant?open=year&send=year")
	s.WaitFor("drawer content", has(s, "This holds for this conversation and OpenAI until you change it."))
	if n := len(s.QueryAll(`[role="dialog"] [aria-live="polite"]`)); n != 1 {
		t.Errorf("preview drawer has %d aria-live=polite regions, want 1", n)
	}
}
