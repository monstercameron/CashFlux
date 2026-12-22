// SPDX-License-Identifier: MIT

package household

import (
	"context"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/memberrole"
)

// PIN is what is kept of somebody's PIN. The PIN itself is never stored.
type PIN struct {
	Hash string `json:"hash"`
	Salt string `json:"salt"`
	// Wrong is how many tries in a row were not the PIN, and LastWrong when the last of them was.
	Wrong     int       `json:"wrong,omitempty"`
	LastWrong time.Time `json:"lastWrong,omitzero"`
}

// freeTries is how many wrong tries in a row need no waiting, and longestWait the most there is.
const (
	freeTries   = 5
	longestWait = time.Hour
)

// wait returns how long it is until the PIN can be tried again. When the clock was set back since, it
// is not at all: nobody should wait for a day far ahead.
func (p PIN) wait(now time.Time) time.Duration {
	if p.Wrong < freeTries || now.Before(p.LastWrong) {
		return 0
	}
	length := longestWait
	if more := p.Wrong - freeTries; more < 6 {
		length = time.Minute << more
	}
	return max(p.LastWrong.Add(length).Sub(now), 0)
}

// Device is what this device remembers about the people who use the app on it. None of it is part of
// the household's records or leaves the device.
type Device interface {
	// Chosen returns the id of the person who was chosen last, and "" when nobody was.
	Chosen() (string, error)
	Choose(personID string) error
	// PINs returns the PINs by person. It has to fail when they cannot be read: a PIN that is there and
	// not seen would let everybody in.
	PINs() (map[string]PIN, error)
	KeepPINs(pins map[string]PIN) error
}

// acting says who is using the app on this device now. It is the same rule the kernel's identity
// follows.
type acting struct {
	members []domain.Member
	pins    map[string]PIN
	id      string
	role    domain.MemberRole
}

func (s service) acting(ctx context.Context) (acting, error) {
	members, err := kernel.Query(ctx, s.k, func(r kernel.Reader) ([]domain.Member, error) { return kernel.List(r, kernel.Members) })
	if err != nil {
		return acting{}, err
	}
	out := acting{members: memberrole.Ordered(members)}
	if out.pins, err = s.device.PINs(); err != nil {
		return acting{}, fmt.Errorf("household: read PINs: %w", err)
	}
	chosen, err := s.device.Chosen()
	if err != nil {
		return acting{}, fmt.Errorf("household: read who is using the app: %w", err)
	}
	out.id, out.role = memberrole.Acting(members, chosen, func(id string) bool { _, ok := out.pins[id]; return ok })
	return out, nil
}

// asks reports whether changing to somebody needs their PIN. An owner who is known to be one changes
// to anybody without it.
func (a acting) asks(personID string) bool {
	_, has := a.pins[personID]
	return has && personID != a.id && !a.owner()
}

// owner reports whether somebody was chosen who is an owner. Without a choice nobody is known to be one.
func (a acting) owner() bool { return a.id != "" && a.role == domain.RoleOwner }

// asksPresent reports whether setting or clearing a PIN needs the one set now. Only an owner can
// replace a PIN that somebody else forgot.
func (a acting) asksPresent(personID string) bool {
	_, has := a.pins[personID]
	return has && (personID == a.id || !a.owner())
}

// maySet reports whether the PIN of a person is theirs to change.
func (a acting) maySet(personID string) bool { return a.role == domain.RoleOwner || a.id == personID }

func (a acting) has(personID string) bool {
	for _, m := range a.members {
		if m.ID == personID {
			return true
		}
	}
	return false
}

func (s service) Using(ctx context.Context) (Using, error) {
	a, err := s.acting(ctx)
	if err != nil {
		return Using{}, err
	}
	out := Using{PersonID: a.id, Locked: a.id == "" && a.role != domain.RoleOwner}
	roles := memberrole.Roles(a.members)
	for _, m := range a.members {
		out.People = append(out.People, User{ID: m.ID, Name: m.Name, Role: roles[m.ID], AsksPIN: a.asks(m.ID)})
	}
	return out, nil
}

func (s service) Use(ctx context.Context, personID, pin string) error {
	s.pins.Lock()
	defer s.pins.Unlock()
	a, err := s.acting(ctx)
	if err != nil {
		return err
	}
	if !a.has(personID) {
		return kernel.ErrNotFound
	}
	if a.asks(personID) {
		if err := s.verify(a, personID, pin, "pin"); err != nil {
			return err
		}
	}
	if err := s.device.Choose(personID); err != nil {
		return fmt.Errorf("household: remember who is using the app: %w", err)
	}
	s.changed(ctx, "household.use")
	return nil
}

func (s service) SetPIN(ctx context.Context, personID, present, pin string) error {
	return s.changePIN(ctx, "household.setPIN", personID, present, func(pins map[string]PIN) error {
		var problems kernel.Problems
		switch {
		case len([]rune(pin)) < applock.MinPasscodeLength:
			problems.Add("pin", ProblemPINShort, applock.MinPasscodeLength)
		case applock.IsTrivial(pin):
			problems.Add("pin", ProblemPINSimple)
		}
		if err := problems.Err(); err != nil {
			return err
		}
		salt := id.New()
		pins[personID] = PIN{Hash: applock.HashPasscodeArgon2id(pin, salt), Salt: salt}
		return nil
	})
}

func (s service) ClearPIN(ctx context.Context, personID, present string) error {
	return s.changePIN(ctx, "household.clearPIN", personID, present, func(pins map[string]PIN) error {
		delete(pins, personID)
		return nil
	})
}

func (s service) changePIN(ctx context.Context, command, personID, present string, change func(map[string]PIN) error) error {
	s.pins.Lock()
	defer s.pins.Unlock()
	a, err := s.acting(ctx)
	if err != nil {
		return err
	}
	if !a.has(personID) {
		return kernel.ErrNotFound
	}
	if !a.maySet(personID) {
		return fmt.Errorf("%w (%s)", kernel.ErrForbidden, command)
	}
	if a.asksPresent(personID) {
		if err := s.verify(a, personID, present, "present"); err != nil {
			return err
		}
	}
	if err := change(a.pins); err != nil {
		return err
	}
	if err := s.device.KeepPINs(a.pins); err != nil {
		return fmt.Errorf("household: keep PINs: %w", err)
	}
	s.changed(ctx, command)
	return nil
}

// verify compares a PIN with the one that is kept, and counts wrong tries. After the right one, a PIN
// from an older version is kept the way it is done today.
func (s service) verify(a acting, personID, pin, field string) error {
	kept, now := a.pins[personID], s.k.Now()
	refuse := func(code string, args ...any) error {
		var problems kernel.Problems
		problems.Add(field, code, args...)
		return problems.Err()
	}
	if pin == "" {
		return refuse(ProblemPINWrong) // No try: the form was sent before anything was typed.
	}
	if wait := kept.wait(now); wait > 0 {
		return refuse(ProblemPINWait, int((wait+time.Minute-1)/time.Minute))
	}
	ok, old, err := applock.VerifyPasscode(pin, kept.Salt, kept.Hash)
	if err != nil {
		return fmt.Errorf("household: check a PIN: %w", err)
	}
	before := kept
	switch {
	case !ok:
		kept.Wrong, kept.LastWrong = kept.Wrong+1, now
	case old:
		kept = PIN{Hash: applock.HashPasscodeArgon2id(pin, kept.Salt), Salt: kept.Salt}
	default:
		kept = PIN{Hash: kept.Hash, Salt: kept.Salt}
	}
	if kept != before {
		a.pins[personID] = kept
		if err := s.device.KeepPINs(a.pins); err != nil {
			return fmt.Errorf("household: keep PINs: %w", err)
		}
	}
	if !ok {
		return refuse(ProblemPINWrong)
	}
	return nil
}
