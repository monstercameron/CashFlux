// SPDX-License-Identifier: MIT

package assistant

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/smart"
)

// talk is the conversation "c" as it stands.
func (h *home) talk(t *testing.T) Conversation {
	t.Helper()
	return must(h.Conversation(t.Context(), "c"))(t)
}

// What was agreed in a conversation holds for the service it was agreed for. Another one gets nothing until
// somebody has seen that it is another one, and the first may be used again when it is back.
func TestAConversationKeepsToItsService(t *testing.T) {
	for name, move := range map[string]func(c *aidesk.Connection){
		"another address":        func(c *aidesk.Connection) { c.Address = elsewhere },
		"the household's server": func(c *aidesk.Connection) { c.ByServer = true },
	} {
		t.Run(name, func(t *testing.T) {
			h := household(t)
			first := h.service.connection
			h.put(t, "c", "q", unknownQuestion)
			h.send(t, "q-a", Totals)
			if h.talk(t).Moved {
				t.Fatal("it was agreed for this service")
			}

			move(&h.service.connection)
			if got := h.talk(t); !got.Moved || got.Share != Totals {
				t.Errorf("moved: %v, share %s", got.Moved, got.Share)
			}
			if _, asked := h.put(t, "c", "q2", unknownQuestion); asked.Agreed || asked.Needs != Totals {
				t.Errorf("%+v", asked)
			}
			_, err := h.Send(t.Context(), Sending{MessageID: "q2-a", Share: Totals}, nil)
			isError(t, err, kernel.ErrConflict)
			if len(h.service.asked) != 1 {
				t.Fatalf("asked %d times", len(h.service.asked))
			}

			h.service.connection = first
			if h.talk(t).Moved {
				t.Error("the first service is back")
			}
			must(h.Send(t.Context(), Sending{MessageID: "q2-a", Share: Totals}, nil))(t)

			move(&h.service.connection)
			h.put(t, "c", "q3", unknownQuestion)
			h.send(t, "q3-a", Totals) // somebody looked at it
			if _, asked := h.put(t, "c", "q4", unknownQuestion); !asked.Agreed || h.talk(t).Moved {
				t.Errorf("%+v, agreed for the new one", asked)
			}
			must(h.Send(t.Context(), Sending{MessageID: "q4-a", Share: Totals}, nil))(t)
			if len(h.service.asked) != 4 {
				t.Errorf("asked %d times", len(h.service.asked))
			}
		})
	}
}

// Another model or key at the same address is the same service.
func TestAConversationStaysWithItsService(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", unknownQuestion)
	h.send(t, "q-a", Totals)
	h.service.connection.Model, h.service.connection.Name = "large", "Mine"
	if _, asked := h.put(t, "c", "q2", unknownQuestion); !asked.Agreed || h.talk(t).Moved {
		t.Errorf("%+v", asked)
	}
	h.service.connection = aidesk.Connection{State: Off}
	if h.talk(t).Moved {
		t.Error("nobody else is asked while AI is off")
	}
}

// A conversation from before this was kept is asked about once.
func TestAnOlderConversation(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", unknownQuestion)
	h.do(t, func(tx *kernel.Tx) error {
		c, err := kernel.Require(tx, kernel.Conversations, "c")
		c.Share = string(Detail)
		if err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Conversations, c)
	})
	if !h.talk(t).Moved {
		t.Error("it does not say for which service it was allowed")
	}
	_, err := h.Send(t.Context(), Sending{MessageID: "q-a", Share: Detail}, nil)
	isError(t, err, kernel.ErrConflict)
	h.send(t, "q-a", Detail)
	if _, asked := h.put(t, "c", "q2", unknownQuestion); !asked.Agreed {
		t.Errorf("%+v", asked)
	}
}

// Allow agrees to the service that the preview of the conversation named, and to no other. Less is always
// possible, and agrees to nothing new.
func TestAllowingAConversation(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", unknownQuestion)
	here := h.service.connection.Address
	must(h.Preview(t.Context(), "c", Detail))(t)
	h.service.connection.Address = elsewhere
	_, err := h.Allow(t.Context(), "c", Detail)
	isError(t, err, kernel.ErrConflict)
	must(h.Preview(t.Context(), "c", Detail))(t)
	must(h.Allow(t.Context(), "c", Detail))(t)
	if h.talk(t).Moved {
		t.Error("this service was shown")
	}
	h.service.connection.Address = here
	_, err = h.Allow(t.Context(), "c", Detail)
	isError(t, err, kernel.ErrConflict)
	must(h.Allow(t.Context(), "c", Totals))(t)
	if got := h.talk(t); got.Share != Totals || !got.Moved {
		t.Errorf("%s, %v", got.Share, got.Moved)
	}
	must(h.Allow(t.Context(), "c", Nothing))(t)
	if got := h.talk(t); got.Share != Nothing || got.Moved || len(h.service.asked) != 0 {
		t.Errorf("%s, %v, asked %d times", got.Share, got.Moved, len(h.service.asked))
	}
}

// On another device somebody allows a conversation or a helper for another service, while a request to the first
// one is on its way. Its answer has no effect any more.
func TestAllowedForAnotherServiceDuringTheAnswer(t *testing.T) {
	other := string(aidesk.Connection{State: Ready, Address: elsewhere}.To())
	t.Run("a conversation", func(t *testing.T) {
		h := household(t)
		h.put(t, "c", "q", unknownQuestion)
		h.overtaken(func() {
			h.do(t, func(tx *kernel.Tx) error {
				c, err := kernel.Require(tx, kernel.Conversations, "c")
				if err != nil {
					return err
				}
				c.Service = other
				return kernel.Put(tx, kernel.Conversations, c)
			})
		})
		h.send(t, "q-a", Totals)
		h.unused(t, "c", "q-a")
	})
	t.Run("a helper", func(t *testing.T) {
		h := household(t)
		week := string(HelperWeek)
		must(h.Allow(t.Context(), week, Totals))(t)
		must(h.SetHelper(t.Context(), week, Weekly))(t)
		h.overtaken(func() {
			h.do(t, func(tx *kernel.Tx) error {
				return setHelper(tx, week, func(agreed *smart.Helper) { agreed.Service = other })
			})
		})
		h.weekLater(t)
		left := must(h.Page(t.Context(), View{}))(t).Conversations
		if len(left) != 1 {
			t.Fatalf("%+v", left)
		}
		h.unused(t, left[0].ID, must(h.Conversation(t.Context(), left[0].ID))(t).Messages[1].ID)
	})
}

// The address of the service is not in what is kept, because it is exported.
func TestAConversationDoesNotKeepTheAddress(t *testing.T) {
	h := household(t)
	h.service.connection.Address = elsewhere
	h.put(t, "c", "q", unknownQuestion)
	h.send(t, "q-a", Totals)
	kept := kerneltest.All(t, h.Fixture, kernel.Conversations)
	if want := string(h.service.connection.To()); len(kept) != 1 || kept[0].Service != want {
		t.Errorf("%+v instead of %q", kept, want)
	}
	var none domain.Conversation
	if allowed(none, "") != Nothing || allowed(domain.Conversation{ConversationDetails: domain.ConversationDetails{Share: string(Detail)}}, "") != Nothing {
		t.Error("no service is not a service")
	}
}
