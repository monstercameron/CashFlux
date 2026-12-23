// SPDX-License-Identifier: MIT

package aiservice

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

const jevKey = "ts-jev-key-1234"

// passesOn gives the world a server with Jev behind it, which knows only what STARBUCKS is. asked is what
// it got, and status is what it answers when it is not 0.
func (w *world) passesOn(t *testing.T) (asked *[]string, status *int) {
	t.Helper()
	asked, status = new([]string), new(int)
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, in *http.Request) {
		body, _ := io.ReadAll(in.Body)
		*asked = append(*asked, in.Method+" "+in.URL.Path+" "+in.Header.Get("Authorization"))
		if *status != 0 {
			out.WriteHeader(*status)
			return
		}
		var q struct {
			Questions map[string]struct {
				Type         string
				Instructions map[string]string
			}
		}
		_ = json.Unmarshal(body, &q)
		answers := map[string]any{}
		for id, one := range q.Questions {
			sure := 0.4
			if one.Instructions["bank_text"] == "STARBUCKS" {
				sure = 0.99
			}
			answers[id] = map[string]any{"choice": "Dining", "probabilities": map[string]float64{"Dining": sure}, "noul": sure}
		}
		_ = json.NewEncoder(out).Encode(map[string]any{"answers": answers, "usage": map[string]int{"input_tokens": 1000}})
	}))
	t.Cleanup(server.Close)
	w.Service.send.server = server.URL
	return asked, status
}

func texts() aidesk.Job {
	return aidesk.Job{Kind: aidesk.KindCategories, Name: "june.csv", Texts: "[]", Lines: []string{"ZORP", "STARBUCKS"}, Categories: []string{"Dining", "Gas"}}
}

// Jev sorts texts as soon as it is on, whether or not the AI service is, and files still go to that one.
func TestJevSortsTexts(t *testing.T) {
	w := newWorld(t)
	asked, status := w.passesOn(t)
	ctx, r := t.Context(), texts()
	if got := w.terms(t, r); got.Blocked != aidesk.BlockedOff {
		t.Errorf("before: %+v", got)
	}
	ok(t, w.SetJevKey(ctx, jevKey))
	if len(*asked) != 0 || w.terms(t, r).To == jevService {
		t.Errorf("%q was asked before Jev was on", *asked)
	}
	ok(t, w.SetJev(ctx, true))
	if len(*asked) != 1 || (*asked)[0] != "GET /v1/relay/typesafe/models Bearer "+jevKey {
		t.Errorf("the key was tested with %q", *asked)
	}
	terms := w.terms(t, r)
	if terms.To != jevService || terms.Service != jevName || terms.Through != aidesk.Server || !terms.Standing || !terms.Priced || terms.AtMost <= 1000*42 || terms.Cost == nil || terms.Cost.Amount != 1 || terms.Blocked != "" {
		t.Errorf("the terms are %+v", terms)
	}
	r.To = terms.To
	got, err := w.Send(ctx, r)
	if err != nil || !reflect.DeepEqual(got, aidesk.Reply{Picks: map[int]string{1: "Dining"}, Reached: true, Tokens: 1000, Cost: 42_000}) {
		t.Errorf("got %+v, %v", got, err)
	}
	if len(w.sent) != 0 {
		t.Errorf("%q went to the AI service", w.sent)
	}
	if got := w.terms(t, readRequest(t, "image/png", smallPicture(t))); got.Blocked != aidesk.BlockedOff {
		t.Errorf("a file: %+v", got)
	}
	long := texts()
	long.Categories = make([]string, 256)
	if got := w.terms(t, long); got.To == jevService {
		t.Errorf("more categories than it can choose from: %+v", got)
	}
	w.offline = true
	if got := w.terms(t, r); got.Blocked != aidesk.BlockedOffline {
		t.Errorf("offline: %+v", got)
	}
	for code, want := range map[int]error{401: aidesk.ErrKey, 402: aidesk.ErrCredit, 404: aidesk.ErrNotSent, 429: aidesk.ErrBusy, 502: aidesk.ErrOffline} {
		*status = code
		if got, err := w.Send(ctx, r); !errors.Is(err, want) || got.Reached {
			t.Errorf("%d: %+v, %v", code, got, err)
		}
	}
	*status = 0
	ok(t, w.SetJev(ctx, false))
	before := len(*asked)
	if _, err := w.Send(ctx, r); !errors.Is(err, aidesk.ErrNotSent) || len(*asked) != before {
		t.Errorf("after it was switched off: %v", err)
	}
}

func TestWhyJevCannotBeSwitchedOn(t *testing.T) {
	w := newWorld(t)
	_, status := w.passesOn(t)
	for code, want := range map[int]error{401: device.ErrKeyRefused, 404: device.ErrNoRelay, 429: device.ErrUnreachable} {
		*status = code
		if err := w.TryJev(t.Context(), jevKey); !errors.Is(err, want) {
			t.Errorf("%d: %v", code, err)
		}
	}
}

// Through the server the same service gets the same key, and what was agreed to for one way holds only for it.
func TestThroughTheServer(t *testing.T) {
	const relay = "https://cashflux.example/v1/relay/openai"
	w := newWorld(t)
	ctx := t.Context()
	ok(t, w.SetKey(ctx, settings.KeyDraft{Key: rightKey}))
	ok(t, w.SetAIMode(ctx, settings.AIKey))
	if w.route().Relay != "" || !strings.HasPrefix(w.sent[0], "models https://api.openai.com/v1 ") {
		t.Errorf("straight: %q, %+v", w.sent, w.route())
	}
	straight := aidesk.Talk{To: aiprovider.ServiceAt("https://api.openai.com/v1", false)}
	ok(t, w.SetRelay(ctx, true))
	if got := w.sent[len(w.sent)-1]; got != "models "+relay+" "+rightKey || w.route().Relay != relay {
		t.Errorf("the new way was tested with %q, %+v", got, w.route())
	}
	if _, err := w.Service.Ask(ctx, straight, nil); !errors.Is(err, aidesk.ErrNotSent) {
		t.Errorf("agreed to for the other way: %v", err)
	}
	if got := w.terms(t, readRequest(t, "image/png", smallPicture(t))); got.Through != aidesk.Server || got.To != aiprovider.ServiceAt("https://api.openai.com/v1", true) {
		t.Errorf("a file: %+v", got)
	}
	ok(t, w.SetRelay(ctx, false))
	w.fails = &ai.Failure{Cause: ai.CauseOther, Message: "404"}
	if err := w.SetRelay(ctx, true); !errors.Is(err, kernel.ErrInvalid) || !strings.Contains(err.Error(), settings.ProblemNoRelay) || w.route().Relay != "" {
		t.Errorf("without a relay: %v, %+v", err, w.route())
	}
}
