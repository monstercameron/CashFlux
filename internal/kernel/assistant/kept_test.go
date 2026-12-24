// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/smart"
)

var errFull = errors.New("the device is full")

// due is a household with helpers that are due.
func due(t *testing.T, helpers ...HelperKind) *home {
	t.Helper()
	h := household(t)
	for _, id := range helpers {
		must(h.Allow(t.Context(), string(id), Totals))(t)
		must(h.SetHelper(t.Context(), string(id), Daily))(t)
	}
	h.Clock.Set(h.Clock.Now().AddDate(0, 0, 1))
	return h
}

// noted lets something happen when a helper has noted that it asks, and before that is on the device.
func (h *home) noted(t *testing.T, during func() error) {
	h.keep = func() error {
		if len(must(h.Page(t.Context(), View{}))(t).Conversations) == 0 {
			return nil
		}
		h.keep = nil
		return during()
	}
}

// waits checks that nobody was asked, that nothing of it is left and that the helper is due as before.
func (h *home) waits(t *testing.T) {
	t.Helper()
	if len(h.service.asked) != 0 {
		t.Errorf("asked %d times", len(h.service.asked))
	}
	if left := must(h.Page(t.Context(), View{}))(t).Conversations; len(left) != 0 {
		t.Errorf("it left %+v", left)
	}
	if got := h.helper(t, string(HelperWeek)); got.Last != nil {
		t.Errorf("it counts as run: %+v", got.Last)
	}
	if spent := h.spending(t); spent.Open != 0 || spent.Booked != 0 {
		t.Errorf("%+v", spent)
	}
}

// A helper asks nobody before its note is on the device. When that does not work, it stays due.
func TestNothingIsSentBeforeItIsKept(t *testing.T) {
	h := due(t, HelperWeek)
	h.noted(t, func() error {
		if len(h.service.asked) != 0 {
			t.Error("it asked before it was kept")
		}
		return errFull
	})
	isError(t, h.RunDue(t.Context()), errFull)
	h.waits(t)
	if err := h.RunDue(t.Context()); err != nil || len(h.service.asked) != 1 || h.helper(t, string(HelperWeek)).Last == nil {
		t.Errorf("%v, asked %d times", err, len(h.service.asked))
	}
	if err := h.RunDue(t.Context()); err != nil || len(h.service.asked) != 1 {
		t.Errorf("%v, asked %d times", err, len(h.service.asked))
	}
}

// Once the note is kept, the helper looks again whether it may ask.
func TestWhatChangedUntilItWasKept(t *testing.T) {
	stored := func(t *testing.T, h *home, change func(*smart.Helper)) {
		h.do(t, func(tx *kernel.Tx) error { return setHelper(tx, string(HelperWeek), change) })
	}
	for name, during := range map[string]func(t *testing.T, h *home){
		// As when another window saved something in between.
		"the note was given up": func(t *testing.T, h *home) {
			h.do(t, func(tx *kernel.Tx) error {
				all, err := kernel.List(tx, kernel.Conversations)
				if err != nil {
					return err
				}
				for _, c := range all {
					if _, err := kernel.Delete(tx, kernel.Conversations, c.ID); err != nil {
						return err
					}
				}
				return setHelper(tx, string(HelperWeek), func(agreed *smart.Helper) { agreed.LastRun, agreed.LastAnswer = 0, "" })
			})
		},
		"the consent was taken back here": func(t *testing.T, h *home) { must(h.Allow(t.Context(), string(HelperWeek), Nothing))(t) },
		"it was taken back elsewhere": func(t *testing.T, h *home) {
			stored(t, h, func(agreed *smart.Helper) { agreed.Share = string(Nothing) })
		},
		"it was switched off elsewhere": func(t *testing.T, h *home) {
			stored(t, h, func(agreed *smart.Helper) { agreed.Often = string(Never) })
		},
		"it was allowed for another service elsewhere": func(t *testing.T, h *home) {
			stored(t, h, func(agreed *smart.Helper) {
				agreed.Service = string(aidesk.Connection{State: Ready, Address: elsewhere}.To())
			})
		},
		"AI is off":       func(_ *testing.T, h *home) { h.service.connection.State = Off },
		"another service": func(_ *testing.T, h *home) { h.service.connection.Address = elsewhere },
	} {
		t.Run(name, func(t *testing.T) {
			h := due(t, HelperWeek)
			h.noted(t, func() error { during(t, h); return nil })
			if err := h.RunDue(t.Context()); err != nil {
				t.Fatal(err)
			}
			h.waits(t)
		})
	}
}

// A request that reached nobody is made again the next time, and leaves nothing behind.
func TestAHelperThatReachedNobody(t *testing.T) {
	for _, why := range []error{aidesk.ErrOffline, aidesk.ErrNotSent} {
		t.Run(why.Error(), func(t *testing.T) {
			h := due(t, HelperWeek)
			answers := h.service.answer
			h.service.answer = func(context.Context, aidesk.Talk, func(string)) (aidesk.Answer, error) { return aidesk.Answer{}, why }
			if err := h.RunDue(t.Context()); err != nil {
				t.Fatal(err)
			}
			h.service.asked, h.service.answer = nil, answers
			h.waits(t)
			if err := h.RunDue(t.Context()); err != nil || len(h.service.asked) != 1 || h.helper(t, string(HelperWeek)).Last == nil {
				t.Errorf("%v, asked %d times", err, len(h.service.asked))
			}
		})
	}
}

// When the app may not go on after the first helper, the second one waits and notes nothing.
func TestTheNextHelperWaits(t *testing.T) {
	h := due(t, HelperWeek, HelperMonth)
	refused := 0
	h.keep = func() error {
		if len(h.service.asked) > 0 {
			refused++
			return errFull
		}
		return nil
	}
	isError(t, h.RunDue(t.Context()), errFull)
	if left := must(h.Page(t.Context(), View{}))(t).Conversations; len(h.service.asked) != 1 || len(left) != 1 || refused != 1 {
		t.Errorf("asked %d times, tried to keep it %d times, left %+v", len(h.service.asked), refused, left)
	}
	h.keep = nil
	if err := h.RunDue(t.Context()); err != nil || len(h.service.asked) != 2 {
		t.Errorf("%v, asked %d times", err, len(h.service.asked))
	}
}

// A conversation in which somebody has written meanwhile is not taken away.
func TestWhatAPersonWroteStays(t *testing.T) {
	h := due(t, HelperWeek)
	h.noted(t, func() error {
		h.do(t, func(tx *kernel.Tx) error {
			all, err := kernel.List(tx, kernel.Conversations)
			if err != nil {
				return err
			}
			all[0].Messages = append(all[0].Messages, domain.ChatMessage{ID: "mine", Role: roleUser, Text: "And rent?", By: string(ByPerson)})
			return kernel.Put(tx, kernel.Conversations, all[0])
		})
		return errFull
	})
	isError(t, h.RunDue(t.Context()), errFull)
	left := must(h.Page(t.Context(), View{}))(t).Conversations
	if len(left) != 1 {
		t.Fatalf("%+v", left)
	}
	messages := must(h.Conversation(t.Context(), left[0].ID))(t).Messages
	if len(messages) != 3 || messages[1].State != Failed || messages[1].Problem == nil || messages[1].Problem.Code != ProblemSetup {
		t.Errorf("%+v", messages)
	}
	if spent := h.spending(t); len(h.service.asked) != 0 || spent.Open != 0 || spent.Booked != 0 || h.helper(t, string(HelperWeek)).Last != nil {
		t.Errorf("asked %d times, %+v", len(h.service.asked), spent)
	}
}
