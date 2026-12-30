// SPDX-License-Identifier: MIT

package connection

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

// SetPassword gives the account a password, or another one.
func (s *service) SetPassword(ctx context.Context, draft PasswordDraft) (State, error) {
	who := s.Who()
	s.mu.Lock()
	draft.Name = cmp.Or(strings.TrimSpace(draft.Name), s.rec.Account.Name)
	typed := s.rec.Credential == Typed
	s.mu.Unlock()
	switch {
	case who == (Who{}):
		return State{}, ErrChanged
	case typed:
		return State{}, refuse("", ProblemWay)
	case !nameOK(draft.Name):
		return State{}, refuse("name", ProblemName)
	case passwordProblem(draft.New) != "":
		return State{}, refuse("new", passwordProblem(draft.New))
	}
	var asked atomic.Bool
	state, err := s.within(ctx, func(ctx context.Context) (State, error) {
		state, err := s.changePassword(ctx, who, draft, func() { asked.Store(true) })
		if errors.Is(err, ErrOld) && draft.Old != draft.New {
			// The new one may count already, from an earlier try whose answer never came.
			draft.Old = draft.New
			state, err = s.changePassword(ctx, who, draft, func() {})
		}
		return state, err
	})
	switch {
	case errors.Is(err, errSilent) && asked.Load():
		return State{}, refuse("", ProblemSilent)
	case errors.Is(err, errSilent):
		return State{}, refuse("", ProblemUnreachable)
	case errors.Is(err, ErrOld):
		return State{}, refuse("old", ProblemRefused)
	case errors.Is(err, ErrPasswordLong):
		return State{}, refuse("new", ProblemPasswordLong)
	case errors.Is(err, ErrTaken):
		return State{}, refuse("name", ProblemTaken)
	case errors.Is(err, ErrBusy):
		return State{}, refuse("", ProblemBusy)
	case errors.Is(err, ErrSuspended):
		return State{}, refuse("", ProblemSuspended)
	}
	return state, err
}

// passwordProblem is what is wrong with a new password, or "". The least is counted in characters, as a person counts,
// and the most in bytes, as the server does: a letter with an accent has two, and an emoji four or more.
func passwordProblem(password string) string {
	switch {
	case utf8.RuneCountInString(password) < leastPassword:
		return ProblemPassword
	case len(password) > longestPassword:
		return ProblemPasswordLong
	}
	return ""
}

// changePassword asks the server once. It calls asks before the server hears the passwords.
func (s *service) changePassword(ctx context.Context, who Who, draft PasswordDraft, asks func()) (State, error) {
	var changed bool
	err := s.use(ctx, who, func(ctx context.Context, _ Server, short Secret) (err error) {
		asks()
		changed, err = s.setPassword(ctx, who, short, draft)
		return err
	})
	if changed { // whatever became of the sign-in
		return s.Now(), nil
	}
	return State{}, err
}

// setPassword takes a turn: another tab that renews meanwhile would do it with a sign-in that the server
// has just ended.
func (s *service) setPassword(ctx context.Context, who Who, short Secret, draft PasswordDraft) (changed bool, err error) {
	if s.ports.Turn != nil {
		release, takeErr := s.ports.Turn.Take(ctx)
		if takeErr != nil {
			return false, takeErr
		}
		defer release()
	}
	rec, first, err := s.present(ctx, who, short)
	if err != nil {
		return false, err
	}
	if !first {
		return false, ErrRefused // there is a newer one, with which use tries again
	}
	grant, err := s.ports.Backend.SetPassword(ctx, rec, short, draft)
	if errors.Is(err, ErrRefused) {
		grant, err = s.passwordAgain(ctx, rec, draft)
	}
	if err != nil {
		return false, err
	}

	s.change(func() { // the code before it counts no more, even when this one was lost
		s.recovery = Recovery{Server: rec.Server.Address, Account: draft.Name, Code: grant.RecoveryCode}
	})

	// The old sign-in is over. What came in its place is saved even when nobody waits any more.
	ctx = context.WithoutCancel(ctx)
	if grant.Short.Empty() {
		_ = s.refused(ctx, who, rec) // Now says that it is over
		return true, nil
	}
	saved, err := s.putNew(ctx, who, rec, grant, draft.Name)
	if errors.Is(err, ErrMoved) { // somebody signed out or in meanwhile, and that stays
		saved.SignIn = s.ports.NewID()
		s.undo(ctx, saved, grant.Short, true)
		_ = s.Heard(ctx)
		return true, nil
	}
	s.change(func() {
		if s.who() == who {
			s.enter(saved, grant)
		}
	})
	s.ports.Tell()
	return true, nil
}

// passwordAgain finishes a change of which only the answer was lost. The server ended the sign-in with it, so the new
// password opens the account, and changing it once more gives a recovery code that the person can save. When the
// sign-in is over for another reason, the new password opens nothing, and this is refused too.
func (s *service) passwordAgain(ctx context.Context, rec Record, draft PasswordDraft) (Grant, error) {
	in, err := s.ports.Backend.SignIn(ctx, rec.Server, Way{Kind: WithPassword, Name: draft.Name, Password: draft.New})
	if err != nil {
		return Grant{}, err
	}
	rec.Credential, rec.Secret, rec.Device = in.Credential, in.Secret, in.Device
	draft.Old = draft.New
	grant, err := Grant{}, ErrRefused
	if in.Account.ID == rec.Account.ID {
		grant, err = s.ports.Backend.SetPassword(ctx, rec, in.Short, draft)
	}
	if err != nil {
		s.undo(context.WithoutCancel(ctx), rec, in.Short, false)
	}
	return grant, err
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
