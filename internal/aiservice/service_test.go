// SPDX-License-Identifier: MIT

package aiservice

import (
	"cmp"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

const (
	rightKey = "sk-right-key-1234"
	ownPlace = "https://ai.example/v1"
)

// own is a service at another address than that of OpenAI.
var own = device.Access{Mode: settings.AIKey, Address: ownPlace, Key: rightKey, Model: "small"}

// world is a device with the service on it. Every request that would leave it is written down.
type world struct {
	*device.Device
	*Service
	sent    []string
	offline bool
	// fails is why requests fail, and nil while they do not.
	fails *ai.Failure
	hang  bool
}

func newWorld(t *testing.T) *world {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	w := &world{}
	// leave stands for package ai: what is refused by its rules is not sent.
	leave := func(agreed aiprovider.Service, address, relay, what string, ok func(), failed func(ai.Failure)) func() {
		if agreed == "" || agreed != aiprovider.ServiceAt(address, relay != "") {
			failed(ai.Failure{Cause: ai.CauseNotSent, Message: "not agreed"})
			return func() {}
		}
		w.sent = append(w.sent, what)
		switch {
		case w.hang:
		case w.fails != nil:
			failed(*w.fails)
		default:
			ok()
		}
		return func() { w.sent = append(w.sent, "stopped") }
	}
	w.Service = &Service{send: sending{
		server: "https://cashflux.example",
		models: func(agreed aiprovider.Service, address, relay, key string, done func([]string), failed func(ai.Failure)) func() {
			return leave(agreed, address, relay, "models "+cmp.Or(relay, address)+" "+key, func() { done([]string{"small", "large"}) }, failed)
		},
		search: func(agreed aiprovider.Service, key, model, question string, done func(string, ai.Usage), failed func(ai.Failure)) func() {
			return leave(agreed, w.route().Address, w.route().Relay, "search "+key+" "+model+" "+question, func() { done("1.08", ai.Usage{}) }, failed)
		},
		answer: func(agreed aiprovider.Service, key, model string, _ int) Sender {
			return func(_ []ai.Message, _ []ai.Tool, _ func(string), done func(ai.Message, ai.Usage), failed func(ai.Failure)) func() {
				return leave(agreed, w.route().Address, w.route().Relay, "answer "+key+" "+model, func() { done(ai.Message{Content: "Yes."}, ai.Usage{}) }, failed)
			}
		},
		online: func() bool { return !w.offline },
	}}
	w.Device = device.New(app, device.Options{AI: w.Service})
	w.Service.Follow(w.Device)
	t.Cleanup(func() { ai.SetRoute(func() ai.Route { return ai.Route{Off: true} }) })
	return w
}

func (w *world) state(t *testing.T) aidesk.State {
	t.Helper()
	got, err := w.Connection(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return got.State
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// While AI is off, no question and no command of the assistant or of the AI settings makes a request.
func TestNothingLeavesWhileOff(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	ok(t, w.SetKey(ctx, settings.KeyDraft{Key: rightKey, Address: ownPlace}))
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Workflows, workflow.Workflow{ID: "w", Name: "Friday", Actions: []workflow.Action{{Kind: workflow.ActionAgentRun, Prompt: "How are we?"}}})
	area := assistant.NewWith(f.Kernel, assistant.Outside{Talker: w.Service})
	refused := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("%s: %v", what, err)
		}
	}
	_, err := area.Ask(ctx, assistant.Question{ID: "q", AnswerID: "a", ConversationID: "c", Text: "why is the sky blue"})
	ok(t, err)
	p, err := area.Preview(ctx, "a", assistant.Totals)
	ok(t, err)
	_, err = area.Send(ctx, assistant.Sending{MessageID: "a", Share: assistant.Totals, Stamp: p.Stamp}, nil)
	refused("send", err)
	for id, often := range map[string]assistant.Often{string(assistant.HelperWeek): assistant.Weekly, "workflow:w": assistant.WithWorkflow} {
		_, err = area.Allow(ctx, id, assistant.Totals)
		ok(t, err)
		_, err = area.SetHelper(ctx, id, often)
		ok(t, err)
	}
	f.Clock.Set(f.Clock.Now().AddDate(0, 0, 14))
	ok(t, area.RunDue(ctx))
	_, err = area.AskWorkflow(ctx, "w", "And now?")
	ok(t, err)
	_, err = area.Page(ctx, assistant.View{})
	ok(t, err)
	_, err = area.Automations(ctx)
	ok(t, err)
	_, err = w.Device.Ask(ctx, "What is a euro worth?")
	refused("a rate", err)
	_, err = w.Device.Service(ctx)
	ok(t, err)
	ok(t, w.SetAIMode(ctx, settings.AIOff))
	ok(t, w.SetKey(ctx, settings.KeyDraft{Key: "sk-another-key-5678"}))
	ok(t, w.RemoveKey(ctx))
	if len(w.sent) != 0 || w.state(t) != aidesk.Off || !w.route().Off {
		t.Errorf("%q was sent, and AI is %s", w.sent, w.state(t))
	}
}

// Switching AI on tests the key, at the address it is for. Only then anything else goes there.
func TestSwitchingOn(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	ok(t, w.SetKey(ctx, settings.KeyDraft{Key: rightKey, Address: ownPlace}))
	w.fails = &ai.Failure{Cause: ai.CauseKey, Message: "The key is not accepted."}
	if err := w.SetAIMode(ctx, settings.AIKey); !errors.Is(err, kernel.ErrInvalid) || w.state(t) != aidesk.Off || !w.route().Off {
		t.Errorf("a refused key: %v, and AI is %s", err, w.state(t))
	}
	w.fails = nil
	ok(t, w.SetAIMode(ctx, settings.AIKey))
	if len(w.sent) != 2 || w.sent[1] != "models "+ownPlace+" "+rightKey {
		t.Errorf("%q", w.sent)
	}
	got, err := w.Connection(ctx)
	if err != nil || got != (aidesk.Connection{State: aidesk.Ready, Name: ownPlace, Address: ownPlace, Model: "small"}) {
		t.Errorf("%+v, %v", got, err)
	}
	r := w.route()
	if r.Off || r.Address != ownPlace || !r.KeyFits(rightKey, ownPlace) || r.KeyFits(rightKey, "https://api.openai.com/v1") || r.KeyFits("sk-other", ownPlace) {
		t.Errorf("%+v", r)
	}
	if answer, err := w.Device.Ask(ctx, "What is a euro worth?"); answer != "1.08" || err != nil {
		t.Errorf("%q, %v", answer, err)
	}
	reply, err := w.Service.Ask(ctx, aidesk.Talk{To: aiprovider.ServiceAt(ownPlace, false), Model: "small"}, nil)
	if err != nil || reply.Text != "Yes." || w.sent[len(w.sent)-1] != "answer "+rightKey+" small" {
		t.Errorf("%+v, %v after %q", reply, err, w.sent)
	}
	w.offline = true
	if w.state(t) != aidesk.Offline {
		t.Error("there is no connection")
	}
	w.offline = false
	// A model that is not for this key, and a request that was not made, say nothing about the key.
	for _, cause := range []ai.Cause{ai.CauseOther, ai.CauseNotSent, ai.CauseOff, ai.CauseStopped} {
		w.fails = &ai.Failure{Cause: cause, Message: "Your API key may not use this model."}
		if _, err := w.Service.Ask(ctx, aidesk.Talk{To: aiprovider.ServiceAt(ownPlace, false)}, nil); err == nil || errors.Is(err, aidesk.ErrKey) || w.state(t) != aidesk.Ready {
			t.Errorf("cause %d: %v, and it is %s", cause, err, w.state(t))
		}
	}
	// The service stops accepting the key, and accepts it again.
	w.fails = &ai.Failure{Cause: ai.CauseKey, Message: "The key is not accepted."}
	if _, err := w.Service.Ask(ctx, aidesk.Talk{To: aiprovider.ServiceAt(ownPlace, false)}, nil); !errors.Is(err, aidesk.ErrKey) || w.state(t) != aidesk.KeyRefused {
		t.Errorf("%v, and it is %s", err, w.state(t))
	}
	w.fails = nil
	if _, err := w.Service.Ask(ctx, aidesk.Talk{To: aiprovider.ServiceAt(ownPlace, false)}, nil); err != nil || w.state(t) != aidesk.Ready {
		t.Errorf("%v, and it is %s", err, w.state(t))
	}
	// Testing the key again tells too that it is accepted.
	w.fails = &ai.Failure{Cause: ai.CauseKey, Message: "The key is not accepted."}
	w.Service.Ask(ctx, aidesk.Talk{To: aiprovider.ServiceAt(ownPlace, false)}, nil)
	w.fails = nil
	if _, err := w.Models(ctx, own); err != nil || w.state(t) != aidesk.Ready {
		t.Errorf("%v, and it is %s", err, w.state(t))
	}
	// A request that was agreed for another address is not made.
	before := len(w.sent)
	for _, to := range []aiprovider.Service{"", ownPlace, aiprovider.ServiceAt("https://elsewhere.example/v1", false), aiprovider.ServiceAt(ownPlace, true)} {
		if _, err := w.Service.Ask(ctx, aidesk.Talk{To: to}, nil); !errors.Is(err, aidesk.ErrNotSent) || len(w.sent) != before {
			t.Errorf("%q: %v after %q", to, err, w.sent)
		}
	}
	if _, err := w.Search(ctx, device.Access{Address: "https://elsewhere.example/v1", Key: rightKey, Model: "small"}, "q"); !errors.Is(err, kernel.ErrConflict) || len(w.sent) != before {
		t.Errorf("a search for another address: %v after %q", err, w.sent)
	}
	ok(t, w.SetKey(ctx, settings.KeyDraft{Key: rightKey}))
	if got, err := w.Connection(ctx); err != nil || got.Name != "OpenAI" {
		t.Errorf("%+v, %v", got, err)
	}
}

// A service in the home network is reached without the internet.
func TestNearWithoutInternet(t *testing.T) {
	const near = "http://192.168.1.20:11434/v1"
	w := newWorld(t)
	w.offline = true
	ok(t, w.SetKey(t.Context(), settings.KeyDraft{Key: rightKey, Address: near}))
	ok(t, w.SetAIMode(t.Context(), settings.AIKey))
	if got := w.state(t); got != aidesk.Ready {
		t.Errorf("it is %s", got)
	}
}

func TestWhyRequestsFail(t *testing.T) {
	w := newWorld(t)
	for cause, want := range map[ai.Cause]error{
		ai.CauseKey: device.ErrKeyRefused, ai.CauseOff: device.ErrOff, ai.CauseStopped: kernel.ErrConflict, ai.CauseNotSent: kernel.ErrConflict,
		ai.CauseNotReached: device.ErrUnreachable, ai.CauseOther: device.ErrUnreachable,
	} {
		// The words are the service's and decide nothing, and a failure without any is one too.
		for _, words := range []string{"Your API key is wrong. Couldn't reach it.", ""} {
			w.fails = &ai.Failure{Cause: cause, Message: words}
			if got, err := w.Models(t.Context(), own); !errors.Is(err, want) {
				t.Errorf("cause %d, %q: %v, %v", cause, words, got, err)
			}
		}
	}
	w.fails = nil
	ok(t, w.SetKey(t.Context(), settings.KeyDraft{Key: rightKey, Address: ownPlace}))
	ok(t, w.SetAIMode(t.Context(), settings.AIKey))
	w.hang = true
	ctx, stop := context.WithCancel(t.Context())
	go stop()
	if _, err := w.Search(ctx, own, "q"); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	before := len(w.sent)
	if _, err := w.Models(ctx, own); !errors.Is(err, context.Canceled) || len(w.sent) != before {
		t.Errorf("%v after %q", err, w.sent)
	}
}

// Before it knows the device it sends nothing.
func TestWithoutADevice(t *testing.T) {
	s := &Service{}
	if got, err := s.Connection(t.Context()); err != nil || got.State != aidesk.NoService {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := s.Ask(t.Context(), aidesk.Talk{}, nil); !errors.Is(err, aidesk.ErrNotSent) {
		t.Error(err)
	}
}
