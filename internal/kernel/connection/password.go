// SPDX-License-Identifier: MIT

package connection

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"sync/atomic"
)

// SetPassword gives the account a password, or another one.
func (s *service) SetPassword(ctx context.Context, draft PasswordDraft) (Entry, error) {
	who := s.Who()
	s.mu.Lock()
	draft.Name = cmp.Or(strings.TrimSpace(draft.Name), s.rec.Account.Name)
	typed := s.rec.Credential == Typed
	s.mu.Unlock()
	switch {
	case who == (Who{}):
		return Entry{}, ErrChanged
	case typed:
		return Entry{}, refuse("", ProblemWay)
	case !nameOK(draft.Name):
		return Entry{}, refuse("name", ProblemName)
	case len([]rune(draft.New)) < leastPassword:
		return Entry{}, refuse("new", ProblemPassword)
	}
	var asked atomic.Bool
	entry, err := s.within(ctx, func(ctx context.Context) (Entry, error) {
		entry, err := s.changePassword(ctx, who, draft, func() { asked.Store(true) })
		if errors.Is(err, ErrOld) && draft.Old != draft.New {
			// The new one may count already, from an earlier try whose answer never came.
			draft.Old = draft.New
			entry, err = s.changePassword(ctx, who, draft, func() {})
		}
		return entry, err
	})
	switch {
	case errors.Is(err, errSilent) && asked.Load():
		return Entry{}, refuse("", ProblemSilent)
	case errors.Is(err, errSilent):
		return Entry{}, refuse("", ProblemUnreachable)
	case errors.Is(err, ErrOld):
		return Entry{}, refuse("old", ProblemRefused)
	case errors.Is(err, ErrTaken):
		return Entry{}, refuse("name", ProblemTaken)
	case errors.Is(err, ErrBusy):
		return Entry{}, refuse("", ProblemBusy)
	case errors.Is(err, ErrSuspended):
		return Entry{}, refuse("", ProblemSuspended)
	}
	return entry, err
}

// changePassword asks the server once. It calls asks before the server hears the passwords.
func (s *service) changePassword(ctx context.Context, who Who, draft PasswordDraft, asks func()) (Entry, error) {
	var code string
	var changed bool
	err := s.use(ctx, who, func(ctx context.Context, _ Server, short Secret) (err error) {
		asks()
		code, changed, err = s.setPassword(ctx, who, short, draft)
		return err
	})
	if changed { // whatever became of the sign-in
		return Entry{State: s.Now(), RecoveryCode: code}, nil
	}
	return Entry{}, err
}

// setPassword takes a turn: another tab that renews meanwhile would do it with a sign-in that the server
// has just ended.
func (s *service) setPassword(ctx context.Context, who Who, short Secret, draft PasswordDraft) (code string, changed bool, err error) {
	if s.ports.Turn != nil {
		release, takeErr := s.ports.Turn.Take(ctx)
		if takeErr != nil {
			return "", false, takeErr
		}
		defer release()
	}
	rec, first, err := s.present(ctx, who, short)
	if err != nil {
		return "", false, err
	}
	if !first {
		return "", false, ErrRefused // there is a newer one, with which use tries again
	}
	grant, err := s.ports.Backend.SetPassword(ctx, rec, short, draft)
	if err != nil {
		return "", false, err
	}

	// The old sign-in is over. What came in its place is saved even when nobody waits any more.
	ctx = context.WithoutCancel(ctx)
	if grant.Short.Empty() {
		_ = s.refused(ctx, who, rec) // Now says that it is over
		return grant.RecoveryCode, true, nil
	}
	saved, err := s.putNew(ctx, who, rec, grant, draft.Name)
	if errors.Is(err, ErrMoved) { // somebody signed out or in meanwhile, and that stays
		saved.SignIn = s.ports.NewID()
		s.undo(ctx, saved, grant.Short, true)
		_ = s.Heard(ctx)
		return grant.RecoveryCode, true, nil
	}
	s.change(func() {
		if s.who() == who {
			s.enter(saved, grant)
		}
	})
	s.ports.Tell()
	return grant.RecoveryCode, true, nil
}

// putNew saves what the server gave for a new password in the place of rec. It fails with ErrMoved when
// the saved sign-in is not that of who any more.
func (s *service) putNew(ctx context.Context, who Who, rec Record, grant Grant, name string) (Record, error) {
	for {
		next := rec
		next.Account.Name, next.Credential, next.Secret, next.Device = name, grant.Credential, grant.Secret, grant.Device
		saved, err := s.ports.Keeper.Replace(ctx, rec.N, next)
		if err == nil {
			return saved, nil
		}
		if !errors.Is(err, ErrMoved) {
			return next, nil // it counts in this tab, and the next renewal tries to save again
		}
		// Without turns another tab may just have renewed. The server gave that before this one.
		now, err := s.ports.Keeper.Read(ctx)
		if err != nil {
			return next, nil
		}
		if now.SignIn != who.SignIn {
			return next, ErrMoved
		}
		rec = now
	}
}
