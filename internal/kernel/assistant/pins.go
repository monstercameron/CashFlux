// SPDX-License-Identifier: MIT

package assistant

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

// keptID is the id of the read-only conversation that holds answers pinned in earlier versions.
// kernel.NewID never produces it; when a household file already has a conversation with this id,
// keptIDFrom picks a numbered variant so no two lines share an id.
const keptID = "kept-answers"

// keptIDFrom returns the id used for Kept answers without colliding with any stored conversation.
func keptIDFrom(all []domain.Conversation) string {
	taken := func(id string) bool {
		return slices.ContainsFunc(all, func(c domain.Conversation) bool { return c.ID == id })
	}
	if !taken(keptID) {
		return keptID
	}
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s-%d", keptID, n)
		if !taken(candidate) {
			return candidate
		}
	}
}

func keptIDFor(r kernel.Reader) (string, error) {
	all, err := kernel.List(r, kernel.Conversations)
	if err != nil {
		return "", err
	}
	return keptIDFrom(all), nil
}

// atIn moves a recorded timestamp into the household's time zone while keeping a zero time zero.
func atIn(at time.Time, zone *time.Location) time.Time {
	if at.IsZero() {
		return time.Time{}
	}
	return at.In(zone) // moment: when it was written or kept
}

// refuseKept refuses any id that names the Kept answers conversation or one of its pins.
func refuseKept(r kernel.Reader, ids ...string) error {
	kid, err := keptIDFor(r)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if id == "" {
			continue
		}
		if id == kid {
			return kernel.ErrInvalid
		}
		if _, found, err := kernel.Get(r, kernel.SavedInsights, id); err != nil {
			return err
		} else if found {
			return kernel.ErrInvalid
		}
	}
	return nil
}

func (s service) refuseKept(ctx context.Context, ids ...string) error {
	_, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (struct{}, error) {
		return struct{}{}, refuseKept(r, ids...)
	})
	return err
}

func sortedPins(r kernel.Reader) ([]domain.SavedInsight, error) {
	pins, err := kernel.List(r, kernel.SavedInsights)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(pins, func(a, b domain.SavedInsight) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	return pins, nil
}

// keptLine returns the list line for Kept answers when any saved insights exist.
func keptLine(r kernel.Reader, all []domain.Conversation, words string, zone *time.Location) (line Line, hasPins, matched bool, err error) {
	pins, err := sortedPins(r)
	if err != nil || len(pins) == 0 {
		return Line{}, false, false, err
	}
	line = Line{ID: keptIDFrom(all), Kept: true, At: atIn(pins[len(pins)-1].CreatedAt, zone)}
	if filled(words) {
		for _, pin := range pins {
			if part := around(pin.Text, words); part != "" {
				line.Found = part
				break
			}
		}
		if line.Found == "" {
			return line, true, false, nil
		}
	}
	return line, true, true, nil
}

// keptConversation builds the read-only conversation of saved insights.
func (s service) keptConversation(b *books, c aidesk.Connection, id string) (Conversation, error) {
	pins, err := sortedPins(b.r)
	if err != nil {
		return Conversation{}, err
	}
	if len(pins) == 0 {
		return Conversation{}, notFound(kernel.SavedInsights, id)
	}
	zone := b.now.Location()
	out := Conversation{
		ID:      id,
		Kept:    true,
		Today:   b.Today,
		Share:   Nothing,
		CanEdit: s.k.Allows(kernel.EditRecords),
	}
	if out.Service, err = b.service(c); err != nil {
		return out, err
	}
	out.Messages = make([]Message, 0, len(pins))
	for _, pin := range pins {
		out.Messages = append(out.Messages, Message{
			ID:    pin.ID,
			By:    ByKept,
			Text:  pin.Text,
			State: Done,
			Share: Nothing,
			Needs: Nothing,
			At:    atIn(pin.CreatedAt, zone),
		})
	}
	return out, nil
}

// isKeptTarget reports whether id names the Kept answers conversation rather than a stored one.
func (s service) isKeptTarget(ctx context.Context, id string) (bool, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (bool, error) {
		if _, found, err := kernel.Get(r, kernel.Conversations, id); err != nil || found {
			return false, err
		}
		kid, err := keptIDFor(r)
		return id == kid, err
	})
}

// removeKept deletes all saved insights in one undoable command.
func (s service) removeKept(ctx context.Context, id string) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "assistant.remove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		pins, err := kernel.List(tx, kernel.SavedInsights)
		if err != nil {
			return err
		}
		if len(pins) == 0 {
			return notFound(kernel.SavedInsights, id)
		}
		for _, pin := range pins {
			if _, err := kernel.Delete(tx, kernel.SavedInsights, pin.ID); err != nil {
				return err
			}
		}
		return nil
	}})
}
