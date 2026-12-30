// SPDX-License-Identifier: MIT

package syncengine

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

// said makes a conversation of messages such as "q1@10" or "a1@11": a question or an answer, its id and its minute.
func said(title string, messages ...string) *domain.Conversation {
	c := &domain.Conversation{ID: "talk", Title: title}
	for _, m := range messages {
		id, at, _ := strings.Cut(m, "@")
		minute, _ := time.ParseDuration(at + "m")
		role := "user"
		if id[0] == 'a' {
			role = "assistant"
		}
		c.Messages = append(c.Messages, domain.ChatMessage{ID: id, Role: role, Text: id, CreatedAt: marchDay(1).Add(minute)})
	}
	return c
}

func talkText(c *domain.Conversation) string {
	if c == nil {
		return "gone"
	}
	var out []string
	for _, m := range c.Messages {
		out = append(out, m.ID)
	}
	return c.Title + ": " + strings.Join(out, " ")
}

type talkCase struct {
	name               string
	base, mine, theirs *domain.Conversation
	want               string
}

func TestATalkThatWentOnOnBothIsJoined(t *testing.T) {
	was := said("Food", "q1@1", "a1@2")
	for _, c := range []talkCase{
		{"both went on", was, said("Food", "q1@1", "a1@2", "q2@5", "a2@6"), said("Food", "q1@1", "a1@2", "q3@3", "a3@4"), "Food: q1 a1 q3 a3 q2 a2"},
		{"an answer stays with its question", was, said("Food", "q1@1", "a1@2", "q2@5", "a2@9"), said("Food", "q1@1", "a1@2", "q3@7", "a3@8"), "Food: q1 a1 q2 a2 q3 a3"},
		{"a clock that is behind", was, said("Food", "q1@1", "a1@2", "q2@5"), said("Food", "q1@1", "a1@2", "q3@0"), "Food: q1 a1 q3 q2"},
		{"one took a message out", was, said("Food", "q1@1"), said("Food", "q1@1", "a1@2", "q3@3"), "Food: q1 q3"},
		{"the other took it out", was, said("Food", "q1@1", "a1@2", "q3@3"), said("Food", "q1@1"), "Food: q1 q3"},
		{"they renamed it", was, said("Food", "q1@1", "a1@2", "q2@5"), said("Meals", "q1@1", "a1@2"), "Meals: q1 a1 q2"},
		{"both renamed it", was, said("Eating", "q1@1", "a1@2"), said("Meals", "q1@1", "a1@2"), "Eating: q1 a1"},
		{"removed here, and it went on", was, nil, said("Food", "q1@1", "a1@2", "q3@3"), "Food: q1 a1 q3"},
		{"removed there, and it went on", was, said("Food", "q1@1", "a1@2", "q3@3"), nil, "Food: q1 a1 q3"},
		{"removed here, and only renamed there", was, nil, said("Meals", "q1@1", "a1@2"), "gone"},
		{"removed on both", was, nil, nil, "gone"},
		{"nobody knows what it was", nil, said("Food", "q1@1", "q2@5"), said("Food", "q1@1", "q3@3"), "Food: q1 q3 q2"},
	} {
		if got := talkText(joinTalk(c.base, c.mine, c.theirs)); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// What one device changed in a message, such as the mark that an answer was good, stays when the other did not touch it.
func TestAMessageIsAsTheOneWhoChangedIt(t *testing.T) {
	was, plain, rated := said("Food", "q1@1", "a1@2"), said("Food", "q1@1", "a1@2"), said("Food", "q1@1", "a1@2")
	rated.Messages[1].Feedback = "up"
	for _, both := range [][2]*domain.Conversation{{plain, rated}, {rated, plain}} {
		if got := joinTalk(was, both[0], both[1]); got.Messages[1].Feedback != "up" {
			t.Error("the mark is gone")
		}
	}
}

// Two whole copies without a word about what changed keep every message.
func TestWholeCopiesKeepEveryMessage(t *testing.T) {
	home := func(c *domain.Conversation) []byte {
		ds := household()
		ds.Conversations = []domain.Conversation{*c}
		raw, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	for _, prefer := range []MergePreference{PreferLocal, PreferServer} {
		raw, _, err := MergeDatasets(home(said("Food", "q1@1", "q2@5")), home(said("Food", "q1@1", "q3@3")), nil, nil, prefer)
		if err != nil {
			t.Fatal(err)
		}
		merged, err := store.Import(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := talkText(&merged.Conversations[0]); got != "Food: q1 q3 q2" {
			t.Errorf("%s: %s", prefer, got)
		}
	}
}
