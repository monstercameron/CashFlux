// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package assistant_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/assistant"
)

// failing is the example with a service that never answers.
type failing struct {
	assistant.API
	with  error
	asked atomic.Bool
}

func (f *failing) Send(context.Context, assistant.Sending, func(string)) (assistant.Message, error) {
	f.asked.Store(true)
	return assistant.Message{}, f.with
}

// When the conversation was removed while the answer was on its way, nothing is said about that answer.
// Every other failure is explained.
func TestAnAnswerNobodyWaitsFor(t *testing.T) {
	for name, c := range map[string]struct {
		with error
		says int
	}{
		"removed": {kernel.ErrNotFound, 0},
		"disk":    {errors.New("disk"), 1},
	} {
		t.Run(name, func(t *testing.T) {
			api := &failing{API: page.Example(), with: c.with}
			s := open(t, api, "/assistant?open=failed")
			s.Press("button", "Ask again")
			s.WaitFor("the attempt to end", func() bool {
				busy, _ := s.Find("button", "Send").Attr("aria-busy")
				return api.asked.Load() && busy != "true" && len(s.QueryAll(`[role="alert"]`)) >= c.says
			})
			s.Flush()
			if got := len(s.QueryAll(`[role="alert"]`)); got != c.says {
				t.Errorf("%d messages, not %d", got, c.says)
			}
		})
	}
}

type failingStarter struct {
	assistant.API
	err error
}

func (f failingStarter) Starter(context.Context, string, string) (assistant.Fact, error) {
	return assistant.Fact{}, f.err
}

func TestStarterErrorIsShown(t *testing.T) {
	api := failingStarter{API: page.Example(), err: kernel.ErrInternal}
	s := open(t, api, "/assistant?about=unknown")
	s.WaitFor("the starter error", func() bool {
		return len(s.QueryAll(`[role="alert"]`)) > 0
	})
}

// An old or mistyped link is no failure: nothing was to be saved, and trying again changes nothing.
func TestALinkAboutWhatIsNotHereLeavesThePageAsItIs(t *testing.T) {
	for _, err := range []error{kernel.ErrInvalid, kernel.ErrNotFound} {
		s := open(t, failingStarter{API: page.Example(), err: err}, "/assistant?about=unknown")
		s.WaitFor("the quiet line", func() bool { return strings.Contains(s.Text(), "What this link asks about is not here") })
		if text := s.Text(); strings.Contains(text, "nothing was saved") || strings.Contains(text, "could not be loaded") {
			t.Errorf("%v: the page says %q", err, text)
		}
	}
}
