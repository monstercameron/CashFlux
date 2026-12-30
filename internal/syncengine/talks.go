// SPDX-License-Identifier: MIT

package syncengine

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/store"
)

// A conversation with the assistant is one record with all its messages. When it went on on two devices, nobody has to
// choose between them: what was said on each of them stays. Conversations are not in Activity, so nothing else would
// tell a person that one of the two was gone.

var conversationTable = kernel.Conversations.Table()

// joinTalk puts a conversation together that changed on two devices since both had base. Nil is one that is not there. What
// both changed in the same way of a message or of the settings of the conversation is as mine has it.
func joinTalk(base, mine, theirs *domain.Conversation) *domain.Conversation {
	if mine == nil {
		return ifItWentOn(base, theirs)
	}
	if theirs == nil {
		return ifItWentOn(base, mine)
	}
	was := domain.Conversation{}
	if base != nil {
		was = *base
	}
	out := *mine
	if mine.Title == was.Title && mine.Named == was.Named {
		out.Title, out.Named = theirs.Title, theirs.Named
	}
	out.Model = changedOne(was.Model, mine.Model, theirs.Model)
	out.TokenBudget = changedOne(was.TokenBudget, mine.TokenBudget, theirs.TokenBudget)
	out.ConversationDetails = changedOne(was.ConversationDetails, mine.ConversationDetails, theirs.ConversationDetails)
	if theirs.UpdatedAt.After(out.UpdatedAt) {
		out.UpdatedAt = theirs.UpdatedAt
	}
	out.Messages = joinMessages(was.Messages, mine.Messages, theirs.Messages)
	return &out
}

// ifItWentOn returns a conversation that another device removed, when somebody said more in it since. Otherwise it is gone.
func ifItWentOn(base, stays *domain.Conversation) *domain.Conversation {
	if base == nil || stays == nil {
		return stays
	}
	known := messagesByKey(base.Messages)
	if slices.ContainsFunc(stays.Messages, func(m domain.ChatMessage) bool { _, old := known[messageKey(m)]; return !old }) {
		return stays
	}
	return nil
}

// changedOne returns the value of the side that changed it, and mine when both did.
func changedOne[T comparable](was, mine, theirs T) T {
	if mine == was {
		return theirs
	}
	return mine
}

// joinMessages keeps what both have in its order, without what one of them took out, and then what each said since.
func joinMessages(was, mine, theirs []domain.ChatMessage) []domain.ChatMessage {
	old, ours, others := messagesByKey(was), messagesByKey(mine), messagesByKey(theirs)
	var out, saidHere, saidThere []domain.ChatMessage
	for _, m := range mine {
		k := messageKey(m)
		before, known := old[k]
		other, both := others[k]
		switch {
		case both && known && reflect.DeepEqual(m, before):
			out = append(out, other)
		case both:
			out = append(out, m)
		case !known:
			saidHere = append(saidHere, m)
		}
	}
	for _, m := range theirs {
		k := messageKey(m)
		_, known := old[k]
		if _, both := ours[k]; !both && !known {
			saidThere = append(saidThere, m)
		}
	}
	// An answer stays next to its question, also when somebody asked on the other device in between.
	turns := append(turnsOf(saidHere), turnsOf(saidThere)...)
	slices.SortStableFunc(turns, func(a, b []domain.ChatMessage) int { return a[0].CreatedAt.Compare(b[0].CreatedAt) })
	return slices.Concat(out, slices.Concat(turns...))
}

// turnsOf cuts messages into questions with what follows each of them.
func turnsOf(messages []domain.ChatMessage) (out [][]domain.ChatMessage) {
	for _, m := range messages {
		if len(out) == 0 || m.Role == "user" {
			out = append(out, nil)
		}
		out[len(out)-1] = append(out[len(out)-1], m)
	}
	return out
}

// messageKey is the id of a message. One of an old version without an id is known by when it was said and what it says.
func messageKey(m domain.ChatMessage) string {
	return cmp.Or(m.ID, m.CreatedAt.UTC().String()+m.Role+m.Text)
}

func messagesByKey(messages []domain.ChatMessage) map[string]domain.ChatMessage {
	out := make(map[string]domain.ChatMessage, len(messages))
	for _, m := range messages {
		out[messageKey(m)] = m
	}
	return out
}

// LostTalks returns the names of the conversations in dropped of which kept does not have every message, when one of the two
// copies was chosen whole. pending are the changes of this device: what it took out of a conversation itself is not lost.
func LostTalks(dropped, kept store.Dataset, pending []store.RecordChange) ([]string, error) {
	lost, err := lostTalks(dropped, kept, pending)
	var out []string
	for _, t := range lost {
		out = append(out, t.talk.Title)
	}
	return out, err
}

type lostTalk struct {
	talk     domain.Conversation
	messages []domain.ChatMessage // those that are lost
}

func lostTalks(dropped, kept store.Dataset, pending []store.RecordChange) ([]lostTalk, error) {
	left := talksByID(kept.Conversations)
	changes := lastChanges(pending)
	var out []lostTalk
	for _, c := range dropped.Conversations {
		base, err := talkOf(changes[talkKey(c.ID)].Before)
		if err != nil {
			return nil, err
		}
		old, there := map[string]domain.ChatMessage{}, map[string]domain.ChatMessage{}
		if base != nil {
			old = messagesByKey(base.Messages)
		}
		if k := left[c.ID]; k != nil {
			there = messagesByKey(k.Messages)
		}
		var lost []domain.ChatMessage
		for _, m := range c.Messages {
			_, stays := there[messageKey(m)]
			_, known := old[messageKey(m)]
			if !stays && !known {
				lost = append(lost, m)
			}
		}
		if len(lost) > 0 {
			out = append(out, lostTalk{talk: c, messages: lost})
		}
	}
	return out, nil
}

func talkKey(id string) RecordKey { return RecordKey{Table: conversationTable, ID: id} }

func talkOf(raw json.RawMessage) (*domain.Conversation, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var c domain.Conversation
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("syncengine: read a conversation: %w", err)
	}
	return &c, nil
}

func rawTalk(c *domain.Conversation) (json.RawMessage, error) {
	if c == nil {
		return nil, nil
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, fmt.Errorf("syncengine: write a conversation: %w", err)
	}
	return raw, nil
}

func talksByID(all []domain.Conversation) map[string]*domain.Conversation {
	out := make(map[string]*domain.Conversation, len(all))
	for i := range all {
		out[all[i].ID] = &all[i]
	}
	return out
}

// keepTalks puts into merged what both devices said in the same conversation, and returns what that changes. pending are
// the changes of this device since both had the same; without any, nobody knows what was taken out, and all of it stays.
func keepTalks(merged *store.Dataset, pending []store.RecordChange, local, server store.Dataset, prefer MergePreference) ([]store.RecordChange, error) {
	mine, theirs := talksByID(local.Conversations), talksByID(server.Conversations)
	changes := lastChanges(pending)
	var ids []string
	for _, id := range slices.Sorted(maps.Keys(mine)) {
		if _, both := theirs[id]; len(pending) == 0 && both {
			ids = append(ids, id)
		}
	}
	for _, key := range slices.SortedFunc(maps.Keys(changes), func(a, b RecordKey) int { return cmp.Compare(a.ID, b.ID) }) {
		if key.Table == conversationTable {
			ids = append(ids, key.ID)
		}
	}
	var out []store.RecordChange
	for _, id := range ids {
		base, err := talkOf(changes[talkKey(id)].Before)
		if err != nil {
			return nil, err
		}
		first, second := mine[id], theirs[id]
		if prefer == PreferServer {
			first, second = second, first
		}
		change, err := putTalk(merged, id, joinTalk(base, first, second))
		if err != nil {
			return nil, err
		}
		if change != nil {
			out = append(out, *change)
		}
	}
	return out, nil
}

// putTalk makes a conversation in ds what it should be, and returns the change. It is nil when it was that already.
func putTalk(ds *store.Dataset, id string, want *domain.Conversation) (*store.RecordChange, error) {
	now := talksByID(ds.Conversations)[id]
	if now == nil && want == nil || now != nil && want != nil && reflect.DeepEqual(*now, *want) {
		return nil, nil
	}
	change := store.RecordChange{Table: conversationTable, ID: id}
	var err error
	if change.Before, err = rawTalk(now); err != nil {
		return nil, err
	}
	if change.After, err = rawTalk(want); err != nil {
		return nil, err
	}
	at := slices.IndexFunc(ds.Conversations, func(c domain.Conversation) bool { return c.ID == id })
	all := slices.Clone(ds.Conversations)
	switch {
	case want == nil:
		all = slices.Delete(all, at, at+1)
	case at < 0:
		all = append(all, *want)
	default:
		all[at] = *want
	}
	ds.Conversations = all
	return &change, nil
}

// reconcileTalk joins a conversation that waits here with what came from the server, so that nobody is asked.
func reconcileTalk(key RecordKey, local, remote store.RecordChange, handled map[RecordKey]bool, apply *[]store.RecordChange, rewrite map[RecordKey]*store.RecordChange) error {
	before := local.Before
	if before == nil {
		before = remote.Before
	}
	base, err := talkOf(before)
	if err != nil {
		return err
	}
	mine, err := talkOf(local.After)
	if err != nil {
		return err
	}
	theirs, err := talkOf(remote.After)
	if err != nil {
		return err
	}
	after, err := rawTalk(joinTalk(base, mine, theirs))
	if err != nil {
		return err
	}
	handled[key] = true
	if !sameOptionalJSON(after, local.After) {
		*apply = append(*apply, store.RecordChange{Table: key.Table, ID: key.ID, Before: local.After, After: after})
	}
	if rewrite[key] = nil; !sameOptionalJSON(after, remote.After) {
		rewrite[key] = &store.RecordChange{Table: key.Table, ID: key.ID, Before: remote.After, After: after}
	}
	return nil
}
