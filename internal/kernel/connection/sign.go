// SPDX-License-Identifier: MIT

package connection

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
)

// SignIn signs in to a server that Find has found.
func (s *service) SignIn(ctx context.Context, server Server, way Way) (State, error) {
	if !s.has() {
		return State{}, errNoServer
	}
	_, plain, ok := cleanAddress(server.Address)
	way.Name = strings.TrimSpace(way.Name)
	if way.Kind == WithRecovery {
		way.Code = asWritten(way.Code)
	}
	switch {
	case !ok:
		return State{}, refuse("address", ProblemAddress)
	case plain && !server.Plain:
		return State{}, refuse("address", ProblemPlain)
	case way.Kind.named() && !nameOK(way.Name):
		return State{}, refuse("name", ProblemName)
	case (way.Kind == WithNewAccount || way.Kind == WithRecovery) && passwordProblem(way.Password) != "":
		return State{}, refuse("password", passwordProblem(way.Password))
	}
	if way.Kind == WithGoogle || way.Kind == WithGitHub {
		// First of all: a browser lets a window open only at once after the press of a button.
		if way.window = s.open(); way.window == nil {
			return State{}, refuse("", ProblemWindow)
		}
		defer way.window.Close()
		return s.signIn(ctx, server, way, func() {}) // the person takes the time in the window
	}
	var asked atomic.Bool
	state, err := s.within(ctx, func(ctx context.Context) (State, error) {
		return s.signIn(ctx, server, way, func() { asked.Store(true) })
	})
	switch {
	case !errors.Is(err, errSilent):
		return state, err
	case !asked.Load():
		return State{}, refuse("address", ProblemUnreachable)
	}
	return State{}, refuse("", ProblemSilent)
}

// signIn takes a turn, and saves what the server gives. It calls asks before the server hears who it is.
func (s *service) signIn(ctx context.Context, server Server, way Way, asks func()) (State, error) {
	release, err := s.ports.Turn.Take(ctx)
	if err != nil {
		return State{}, err
	}
	defer release()
	before, err := s.ports.Keeper.Read(ctx)
	if err != nil {
		return State{}, err
	}
	if before.SignIn != "" && !before.Refused {
		s.takeOver(before) // also when this tab tried to delete it and could not
		return State{}, refuse("", ProblemSignedIn)
	}
	address, plain, _ := cleanAddress(server.Address)
	found, err := s.look(ctx, address)
	switch {
	case err != nil:
		return State{}, err
	case found.ID != server.ID:
		return State{}, refuse("address", ProblemOtherServer)
	case !slices.Contains(found.Ways, way.Kind):
		return State{}, refuse("", ProblemWay)
	}
	found.Plain = plain
	asks()
	grant, err := s.enterAccount(ctx, found, way)
	s.recoveryCame(found, way, grant.RecoveryCode, err)
	if err != nil {
		return State{}, whyNot(ctx, err, way.Kind)
	}

	// The server knows this sign-in now, so it is saved, or ended again, even when nobody waits.
	ctx = context.WithoutCancel(ctx)
	next := Record{SignIn: s.ports.NewID(), Server: found, Account: grant.Account, Credential: grant.Credential, Secret: grant.Secret, Device: grant.Device}
	for _, e := range before.Ended {
		if grant.Credential != Cookie || e.Server.ID != found.ID { // the new cookie has replaced that one
			next.Ended = append(next.Ended, e)
		}
	}
	saved, err := s.ports.Keeper.Replace(ctx, before.N, next)
	if err != nil {
		moved := errors.Is(err, ErrMoved)
		s.undo(ctx, next, grant.Short, moved)
		if moved { // another tab was faster, and what it did stays
			if err := s.Heard(ctx); err != nil {
				return State{}, err
			}
			return State{}, refuse("", ProblemSignedIn)
		}
		return State{}, refuse("", ProblemNotSaved)
	}
	s.change(func() { s.enter(saved, grant) })
	s.ports.Tell()
	return s.Now(), nil
}

// enterAccount asks the server for a sign-in. The name of a new account can be taken because an earlier try has made
// it and its answer never came. Then the password opens it, and there is no second account.
func (s *service) enterAccount(ctx context.Context, server Server, way Way) (Grant, error) {
	grant, err := s.ports.Backend.SignIn(ctx, server, way)
	if way.Kind != WithNewAccount || !errors.Is(err, ErrTaken) {
		return grant, err
	}
	way.Kind = WithPassword
	own, refused := s.ports.Backend.SignIn(ctx, server, way)
	if errors.Is(refused, ErrRefused) {
		return grant, err // it is somebody else's
	}
	return own, refused
}

// whyNot says what became of a sign-in that failed.
func whyNot(ctx context.Context, err error, kind WayKind) error {
	field := "code"
	if kind == WithPassword || kind == WithNewAccount {
		field = "password"
	}
	switch {
	case errors.Is(err, ErrRefused):
		return refuse(field, ProblemRefused)
	case errors.Is(err, ErrPasswordLong):
		return refuse("password", ProblemPasswordLong)
	case errors.Is(err, ErrTaken):
		return refuse("name", ProblemTaken)
	case errors.Is(err, ErrBusy):
		return refuse("", ProblemBusy)
	case errors.Is(err, ErrSuspended):
		return refuse("", ProblemSuspended)
	case errors.Is(err, ErrLate):
		return refuse("", ProblemLate)
	case ctx.Err() != nil:
		return ctx.Err()
	}
	return refuse("address", ProblemUnreachable)
}

// open opens an empty window, or returns nil.
func (s *service) open() Opened {
	if s.ports.Window == nil {
		return nil
	}
	window, err := s.ports.Window.Open()
	if err != nil {
		return nil
	}
	return window
}

// asWritten is a recovery code as the server has written it, in capital letters without any space, for somebody who
// copies it from paper.
func asWritten(code string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "\t", "", "\n", "", "\r", "", "-", "").Replace(code))
}

// named reports whether somebody signs in with a name.
func (k WayKind) named() bool {
	return k == WithPassword || k == WithNewAccount || k == WithRecovery
}

func nameOK(name string) bool {
	name = strings.TrimSpace(name)
	return name != "" && len(name) <= longestName
}

// undo ends a sign-in that was never saved. Its cookie is there all the same.
func (s *service) undo(ctx context.Context, rec Record, short Secret, noted bool) {
	if noted && rec.Credential == Cookie {
		s.note(ctx, func(r *Record) {
			if r.Credential != Cookie || r.Server.ID != rec.Server.ID {
				r.Ended = append(slices.Clone(r.Ended), Ended{SignIn: rec.SignIn, Server: rec.Server})
			}
		})
	}
	ctx, cancel := context.WithTimeout(ctx, tellFor)
	defer cancel()
	if err := s.ports.Backend.End(ctx, rec, short); err == nil || errors.Is(err, ErrRefused) {
		s.told(ctx, rec.SignIn)
	}
}

// SignOut deletes the sign-in here, and then tells the server. Telling it first would leave one here
// that no longer works when the app is closed in between.
func (s *service) SignOut(ctx context.Context) (Exit, error) {
	if !s.has() {
		return Exit{Deleted: true, Told: true}, nil
	}
	s.mu.Lock()
	mine, short := s.rec, s.short
	s.mu.Unlock()
	s.RecoverySaved(s.Recovery()) // whoever is at this device next must not find it
	if mine.SignIn == "" {
		s.change(func() { s.leave(SignedOut) }) // it may have Expired
		return Exit{Deleted: true, Told: true}, nil
	}
	s.change(func() { s.leave(SignedOut) }) // nothing is sent from here on
	if waits := s.giveUp(); waits != nil {
		<-waits.over // it has the turn
	}
	s.endRenewal() // so has this

	ctx = context.WithoutCancel(ctx) // half of it is worse than waiting
	release, err := s.ports.Turn.Take(ctx)
	if err != nil {
		s.takeOver(mine)
		return Exit{}, err
	}
	defer release()
	var out Exit
	rec, err := s.ports.Keeper.Read(ctx)
	for ; err == nil; rec, err = s.ports.Keeper.Read(ctx) {
		if rec.SignIn != mine.SignIn { // another tab signed out, and perhaps somebody in
			s.adopt(rec)
			return Exit{Deleted: true, Told: !ended(rec, mine.SignIn)}, nil
		}
		next := Record{Server: rec.Server, Ended: slices.Clone(rec.Ended)}
		if rec.Credential == Cookie {
			// It stays in the browser, and must not sign anybody in until the server has ended it.
			next.Ended = append(next.Ended, Ended{SignIn: rec.SignIn, Server: rec.Server})
		}
		mine = rec // another tab may have renewed it
		next, err = s.ports.Keeper.Replace(ctx, rec.N, next)
		if err == nil {
			out.Deleted = true
			s.change(func() { s.rec = next; s.leave(SignedOut) })
			s.ports.Tell()
		}
		if !errors.Is(err, ErrMoved) {
			break
		}
	}
	// Also when it could not be deleted: then what is left here is worth nothing.
	tell, cancel := context.WithTimeout(ctx, tellFor)
	defer cancel()
	if err := s.ports.Backend.End(tell, mine, short); err == nil || errors.Is(err, ErrRefused) {
		out.Told = true
		s.told(ctx, mine.SignIn)
	}
	return out, nil
}

func ended(rec Record, signIn string) bool {
	return slices.ContainsFunc(rec.Ended, func(e Ended) bool { return e.SignIn == signIn })
}

// told forgets that a server has to be told of a sign-in.
func (s *service) told(ctx context.Context, signIn string) {
	s.note(ctx, func(r *Record) {
		r.Ended = slices.DeleteFunc(slices.Clone(r.Ended), func(e Ended) bool { return e.SignIn == signIn })
	})
}

// note changes the list of ended sign-ins, whatever else the record says. When it cannot be written,
// the server is told once more after the next start, which changes nothing there.
func (s *service) note(ctx context.Context, f func(*Record)) {
	for range 5 {
		rec, err := s.ports.Keeper.Read(ctx)
		if err != nil {
			return
		}
		next := rec
		f(&next)
		if slices.EqualFunc(rec.Ended, next.Ended, func(a, b Ended) bool { return a.SignIn == b.SignIn }) {
			return
		}
		saved, err := s.ports.Keeper.Replace(ctx, rec.N, next)
		if err == nil {
			s.mu.Lock()
			if s.rec.SignIn == saved.SignIn && s.rec.N == rec.N {
				s.rec.N, s.rec.Ended = saved.N, saved.Ended
			}
			s.mu.Unlock()
			s.ports.Tell()
			return
		}
		if !errors.Is(err, ErrMoved) {
			return
		}
	}
}

// tellEnded tells each server of the sign-ins that ended while it could not be reached. A server that
// this device is signed in to with a cookie again has forgotten the old one.
func (s *service) tellEnded(ctx context.Context) error {
	s.mu.Lock()
	list := slices.Clone(s.rec.Ended)
	s.mu.Unlock()
	if len(list) == 0 {
		return nil
	}
	release, err := s.ports.Turn.Take(ctx)
	if err != nil {
		return err
	}
	defer release()
	for _, e := range list {
		rec, err := s.ports.Keeper.Read(ctx)
		if err != nil {
			return err
		}
		if !ended(rec, e.SignIn) || rec.SignIn != "" && rec.Credential == Cookie && rec.Server.ID == e.Server.ID {
			continue
		}
		tell, cancel := context.WithTimeout(ctx, tellFor)
		err = s.ports.Backend.End(tell, Record{SignIn: e.SignIn, Server: e.Server, Credential: Cookie}, Secret{})
		cancel()
		if err == nil || errors.Is(err, ErrRefused) {
			s.told(ctx, e.SignIn)
		}
	}
	return ctx.Err()
}
