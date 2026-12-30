// SPDX-License-Identifier: MIT

package connection

import (
	"context"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Check asks the server whether the sign-in still counts.
func (s *service) Check(ctx context.Context) (State, error) {
	who := s.Who()
	if who == (Who{}) {
		return s.Now(), nil
	}
	s.mu.Lock()
	used := s.short
	s.mu.Unlock()
	err := s.again(ctx, who, used)
	if errors.Is(err, ErrChanged) || errors.Is(err, ErrExpired) {
		err = nil // Now says so
	}
	return s.Now(), err
}

// renew gets a new short credential for who in the place of used, unless there is another one already. A server
// that has renewed a sign-in soon refuses its old credential, so the renewal goes on when nobody waits any more:
// stopping it could sign this device out. Only signing out ends it.
func (s *service) renew(ctx context.Context, who Who, used Secret) error {
	call, err := s.renewal(ctx, who, used)
	if err != nil || call == nil {
		return err
	}
	select {
	case <-call.done:
		return call.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// renewal returns the renewal of the same (who, used) that is on its way, or begins one, so that one tab never sends
// a credential that the server replaces twice at once. No renewal and no error mean that used is not the present
// credential any more.
func (s *service) renewal(ctx context.Context, who Who, used Secret) (*renewal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for s.inflight != nil {
		call := s.inflight
		if call.who == who && call.used == used {
			return call, nil
		}
		s.mu.Unlock()
		select {
		case <-call.done:
		case <-ctx.Done():
		}
		s.mu.Lock()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if s.who() != who {
		return nil, ErrChanged
	}
	if s.short != used {
		return nil, nil
	}
	work, stop := context.WithTimeout(context.WithoutCancel(ctx), renewFor)
	call := &renewal{who: who, used: used, done: make(chan struct{}), stop: stop}
	s.inflight = call
	go func() {
		defer stop()
		s.finishRenew(call, s.renewNow(work, who, used))
	}()
	return call, nil
}

func (s *service) finishRenew(call *renewal, err error) {
	s.mu.Lock()
	call.err = err
	s.inflight = nil
	close(call.done)
	s.mu.Unlock()
}

// endRenewal returns when no renewal is on its way. One that takes longer than tellFor is stopped.
func (s *service) endRenewal() {
	s.mu.Lock()
	call := s.inflight
	s.mu.Unlock()
	if call == nil {
		return
	}
	enough := time.AfterFunc(tellFor, call.stop)
	defer enough.Stop()
	<-call.done
}

// renewNow does what renew promises.
func (s *service) renewNow(ctx context.Context, who Who, used Secret) error {
	if s.ports.Turn != nil {
		release, takeErr := s.ports.Turn.Take(ctx)
		if takeErr != nil {
			return takeErr
		}
		defer release()
	}
	rec, first, err := s.present(ctx, who, used)
	if err != nil || !first {
		return err
	}

	// Another server at the same address must not get the credential.
	server, err := s.ports.Backend.Look(ctx, rec.Server.Address)
	if err != nil {
		return s.silent(ctx, who, err)
	}
	if server.ID != rec.Server.ID {
		return s.refused(ctx, who, rec)
	}
	grant, err := s.ports.Backend.Renew(ctx, rec)
	switch {
	case errors.Is(err, ErrRefused):
		return s.refused(ctx, who, rec)
	case err != nil:
		return s.silent(ctx, who, err)
	case grant.Account.ID != rec.Account.ID:
		// The browser sends the cookie it has, and another tab has signed somebody else in since.
		return s.refused(ctx, who, rec)
	}
	next := rec
	if rec.Credential == Saved {
		next.Secret = grant.Secret
	}
	// The server has replaced the credential, so this is saved even when nobody waits any more.
	saved := next
	if next.Secret != rec.Secret {
		saved, err = s.ports.Keeper.Replace(context.WithoutCancel(ctx), rec.N, next)
	}
	if errors.Is(err, ErrMoved) {
		if err := s.Heard(ctx); err != nil {
			return err
		}
		if s.Who() != who {
			return ErrChanged
		}
		s.mu.Lock()
		saved = s.rec
		s.mu.Unlock()
	} else if err != nil {
		saved = next // it counts in this tab, and the next renewal tries to save again
	}
	if rec.Credential != Typed {
		rest, enough := context.WithTimeout(ctx, restFor)
		defer enough()
		grant.Subscription, _ = s.ports.Backend.Subscription(rest, rec.Server, grant.Short)
	}
	s.change(func() {
		if s.who() != who {
			return
		}
		s.enter(saved, grant)
	})
	if s.Who() != who {
		return ErrChanged
	}
	s.ports.Tell()
	return nil
}

// present reads the record of who. first is false when another request of this tab has renewed used.
func (s *service) present(ctx context.Context, who Who, used Secret) (rec Record, first bool, err error) {
	s.mu.Lock()
	now, short := s.who(), s.short
	s.mu.Unlock()
	if now != who {
		return Record{}, false, ErrChanged
	}
	if short != used {
		return Record{}, false, nil
	}
	rec, err = s.ports.Keeper.Read(ctx)
	if err != nil {
		return Record{}, false, err
	}
	if rec.SignIn != who.SignIn {
		s.adopt(rec)
		return Record{}, false, ErrChanged
	}
	s.mu.Lock()
	if rec.N == s.rec.N { // the same, or what this tab has could not be saved
		rec = s.rec
	}
	s.mu.Unlock()
	if rec.Refused {
		s.adopt(rec)
		return Record{}, false, ErrExpired
	}
	return rec, true, nil
}

// silent notes that there was no answer. That ends nothing.
func (s *service) silent(ctx context.Context, who Who, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.change(func() {
		if s.who() == who {
			s.state.Kind = Unreachable
		}
	})
	return err
}

// refused ends a sign-in that the server does not accept. When another tab has renewed it meanwhile,
// only the credential of this tab was old.
func (s *service) refused(ctx context.Context, who Who, rec Record) error {
	next := Record{Server: rec.Server, Ended: rec.Ended}
	if rec.Credential == Typed {
		next = rec
		next.Refused = true
	}
	saved, err := s.ports.Keeper.Replace(context.WithoutCancel(ctx), rec.N, next)
	if errors.Is(err, ErrMoved) {
		if err := s.Heard(ctx); err != nil {
			return err
		}
		if s.Who() == who {
			return errOld
		}
		return ErrChanged
	}
	if err != nil {
		saved = rec // it is refused again after the next start
	}
	s.change(func() {
		if s.who() != who {
			return
		}
		s.leave(Expired)
		s.rec = saved
	})
	s.ports.Tell()
	return ErrExpired
}

// errOld: another tab has a newer credential, and the next try uses it.
var errOld = errors.New("connection: the sign-in was renewed in another tab")

// use calls f with a short credential for who, and once more with a new one when it is refused. The
// server has done nothing for a request that it refused, so this is safe for writes too.
func (s *service) use(ctx context.Context, who Who, f func(ctx context.Context, server Server, short Secret) error) error {
	if who == (Who{}) {
		return ErrChanged
	}
	renewed := false
	for {
		s.mu.Lock()
		now, server, short, ends := s.who(), s.rec.Server, s.short, s.ends
		s.mu.Unlock()
		if now != who {
			return ErrChanged
		}
		left := ends.Sub(s.ports.Clock())
		if short.Empty() || !renewed && !ends.IsZero() && left <= 0 {
			if err := s.again(ctx, who, short); err != nil {
				return err
			}
			renewed = true
			continue
		}
		if !renewed && !ends.IsZero() && left < early {
			// It still counts, so nobody waits for the new one.
			if _, err := s.renewal(ctx, who, short); err != nil {
				return err
			}
		}
		err := f(ctx, server, short)
		if s.Who() != who {
			return ErrChanged
		}
		if !errors.Is(err, ErrRefused) {
			return s.heardFrom(ctx, who, err)
		}
		if renewed {
			return ErrRefused
		}
		if err := s.again(ctx, who, short); err != nil {
			return err
		}
		renewed = true
	}
}

// answers are the errors that a server has to be there for.
var answers = []error{ErrOld, ErrPasswordLong, ErrTaken, ErrBusy, ErrSuspended, kernel.ErrNotFound}

// heardFrom notes whether the server answered at all.
func (s *service) heardFrom(ctx context.Context, who Who, err error) error {
	if err != nil && !slices.ContainsFunc(answers, func(a error) bool { return errors.Is(err, a) }) {
		return s.silent(ctx, who, err)
	}
	s.change(func() {
		if s.who() == who {
			s.state.Kind = SignedIn
		}
	})
	return err
}

// again renews used for somebody who waits for it, which is not for longer than answerFor. The renewal then goes on.
func (s *service) again(ctx context.Context, who Who, used Secret) error {
	waits, enough := context.WithTimeout(ctx, answerFor)
	defer enough()
	err := s.renew(waits, who, used)
	if errors.Is(err, errOld) {
		err = s.renew(waits, who, used)
	}
	// The renewal can also have begun long before, or waited for another tab, until its own time was over.
	if err != nil && ctx.Err() == nil && (waits.Err() != nil || errors.Is(err, context.DeadlineExceeded)) {
		return s.silent(ctx, who, refuse("", ProblemUnreachable))
	}
	return err
}

// Send asks the server of who.
func (s *service) Send(ctx context.Context, who Who, request Request) (Answer, error) {
	if err := request.check(); err != nil {
		return Answer{}, err
	}
	s.mu.Lock()
	over := s.over
	s.mu.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(over, cancel)
	done := func() { stop(); cancel() }
	var answer Answer
	err := s.use(ctx, who, func(ctx context.Context, server Server, short Secret) error {
		var err error
		if answer, err = s.ports.Backend.Send(ctx, server, short, request); err != nil {
			return err
		}
		if answer.Status == 401 {
			return ErrRefused
		}
		return nil
	})
	if err != nil && !(errors.Is(err, ErrRefused) && answer.Body != nil) {
		if answer.Body != nil {
			_ = answer.Body.Close()
		}
		done()
		if over.Err() != nil {
			err = ErrChanged
		}
		return Answer{}, err
	}
	// A server that refuses even a new credential says so in its answer, which is for the caller.
	if answer.Body == nil {
		answer.Body = io.NopCloser(eof{})
	}
	answer.Body = &body{answer.Body, done}
	return answer, nil
}

type eof struct{}

func (eof) Read([]byte) (int, error) { return 0, io.EOF }

type body struct {
	io.ReadCloser
	done func()
}

func (b *body) Close() error {
	defer b.done()
	return b.ReadCloser.Close()
}

// Devices are those that are signed in to the account.
func (s *service) Devices(ctx context.Context) (list []Device, err error) {
	err = s.use(ctx, s.Who(), func(ctx context.Context, server Server, short Secret) error {
		list, err = s.ports.Backend.Devices(ctx, server, short)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	mine := s.rec.Device
	s.mu.Unlock()
	for i := range list {
		list[i].This = list[i].This || mine != "" && list[i].ID == mine
	}
	return list, nil
}

// SignOutDevice makes another device sign in again.
func (s *service) SignOutDevice(ctx context.Context, id string) error {
	if id == "" {
		return kernel.ErrNotFound
	}
	return s.use(ctx, s.Who(), func(ctx context.Context, server Server, short Secret) error {
		return s.ports.Backend.SignOutDevice(ctx, server, short, id)
	})
}
