// SPDX-License-Identifier: MIT

package connection

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

var cy = Way{Kind: WithNewAccount, Name: "cy", Password: "long enough for it"}

// going is how many sign-ins of an account the server still knows.
func (s *fakeServer) going(account string) (n int) {
	for _, se := range s.sessions {
		if se.account == account && !se.over {
			n++
		}
	}
	return n
}

// tries signs in and says how long the person waited for an answer.
func tries(t *testing.T, s Tab, way Way) (time.Duration, error) {
	t.Helper()
	began := time.Now()
	_, err := s.SignIn(t.Context(), Server{ID: "srv-1", Address: "https://one.example"}, way)
	return time.Since(began), err
}

// Whoever signs in hears after 15 seconds what is known: the server never heard them, or nobody knows. Trying again
// gives one account and one sign-in.
func TestASignInWithoutAnAnswer(t *testing.T) {
	for name, c := range map[string]struct {
		way         Way
		silent      string
		field, code string
	}{
		"nothing answers at the address": {ana, "looking", "address", ProblemUnreachable},
		"the server heard the password":  {ana, "signing in", "", ProblemSilent},
		"the sign-in worked":             {ana, "signed in", "", ProblemSilent},
		"the new account was made":       {cy, "signed in", "", ProblemSilent},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, 1)
				w.slow = map[string]time.Duration{c.silent: time.Hour}
				if took, err := tries(t, w.tabs[0], c.way); !problem(err, c.field, c.code) || took != answerFor {
					t.Errorf("after %s: %v", took, err)
				}
				w.kinds(NoServer)
				w.mu.Lock()
				w.slow = nil
				w.mu.Unlock()
				if _, err := tries(t, w.tabs[0], c.way); err != nil {
					w.fail("trying again: %v", err)
				}
				w.kinds(SignedIn)
				if accounts := len(w.servers["https://one.example"].open); c.way.Kind == WithNewAccount && accounts != 4 {
					t.Errorf("the server has %d accounts", accounts)
				}
				if got, err := ask(t, w.tabs[0], "/x"); err != nil || got != "200 for "+c.way.Name {
					t.Errorf("%q, %v", got, err)
				}
			})
		})
	}
}

// An answer that is only late still counts, and the app hears of it.
func TestALateAnswerCounts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, 1)
		w.slow = map[string]time.Duration{"signed in": 40 * time.Second}
		if took, err := tries(t, w.tabs[0], ana); !problem(err, "", ProblemSilent) || took != answerFor {
			t.Errorf("after %s: %v", took, err)
		}
		time.Sleep(30 * time.Second)
		w.kinds(SignedIn)
		if n := w.servers["https://one.example"].going("ana"); n != 1 {
			t.Errorf("%d sign-ins go on", n)
		}
	})
}

// Whoever chooses another server has given the sign-in up, so its late answer signs nobody in.
func TestAnotherServerEndsTheWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, 1)
		w.serve("https://two.example", "srv-2", Saved)
		w.slow = map[string]time.Duration{"signed in": 40 * time.Second}
		if _, err := tries(t, w.tabs[0], ana); !problem(err, "", ProblemSilent) {
			t.Error(err)
		}
		if _, err := w.tabs[0].Find(t.Context(), "two.example", false); err != nil {
			t.Error(err)
		}
		time.Sleep(time.Hour)
		w.kinds(NoServer)
	})
}

// A person who tries three times on a slow server has one sign-in on this device and one account.
func TestTryingAgainAndAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, 1)
		w.slow = map[string]time.Duration{"signed in": 20 * time.Second}
		for range 3 {
			if _, err := tries(t, w.tabs[0], cy); !problem(err, "", ProblemSilent) {
				t.Fatal(err)
			}
		}
		time.Sleep(time.Minute)
		w.kinds(SignedIn)
		if n := len(w.servers["https://one.example"].open); n != 4 {
			t.Errorf("the server has %d accounts", n)
		}
	})
}

// The old password is gone when the first answer is lost. The same form sent again keeps the new one and this device.
func TestANewPasswordWithoutAnAnswer(t *testing.T) {
	for name, c := range map[string]struct {
		silent, code string
	}{
		"the server never heard it": {"renewing", ProblemUnreachable},
		"the password was changed":  {"the password", ProblemSilent},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, 1)
				s := w.tabs[0]
				w.signedIn(s, "one.example", ana)
				w.mu.Lock()
				if c.silent == "renewing" {
					w.now = w.now.Add(time.Hour)
				}
				w.slow = map[string]time.Duration{c.silent: time.Hour}
				w.mu.Unlock()
				began := time.Now()
				if _, err := s.SetPassword(t.Context(), newPassword); !problem(err, "", c.code) || time.Since(began) != answerFor {
					t.Errorf("after %s: %v", time.Since(began), err)
				}
				w.mu.Lock()
				w.slow = nil
				w.mu.Unlock()
				if c.silent == "renewing" { // until then nobody asks anew, because the answer can still come
					time.Sleep(renewFor)
				}
				if _, err := s.SetPassword(t.Context(), newPassword); err != nil {
					t.Errorf("trying again: %v", err)
				}
				server := w.servers["https://one.example"]
				if got := server.password("ana"); got != newPassword.New {
					t.Errorf("the password is %q", got)
				}
				if n := server.going("ana"); n != 1 {
					t.Errorf("%d sign-ins go on", n)
				}
				// The change has ended this device too, and the code from before with it. The new password lets it in
				// again, and there is a code to save.
				if w.kinds(SignedIn); s.Recovery().Code.Open() != "new recovery" {
					t.Errorf("the recovery code is %q", s.Recovery().Code.Open())
				}
			})
		})
	}
}

// The server has replaced the credential, and only its answer is late. Whoever asked does not wait for it, and it
// counts: the old credential would be refused by now, and this device signed out.
func TestARenewalOutlivesWhoeverAsked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, 1)
		w.signedIn(w.tabs[0], "one.example", ana)
		w.now = w.now.Add(time.Hour)
		w.slow = map[string]time.Duration{"renewed": 40 * time.Second}
		waits, enough := context.WithTimeout(t.Context(), answerFor-time.Second)
		defer enough()
		if _, err := w.tabs[0].Devices(waits); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("without an answer: %v", err)
		}
		time.Sleep(30 * time.Second)
		if got, err := ask(t, w.tabs[0], "/x"); err != nil || got != "200 for ana" {
			t.Errorf("after the late answer: %q, %v", got, err)
		}
		w.kinds(SignedIn)
	})
}

// A renewal that hangs holds nobody up. While the short credential still counts nobody waits at all, and after that
// for 15 seconds. The renewal goes on, and its late answer counts.
func TestNobodyWaitsForAHangingRenewal(t *testing.T) {
	for what, c := range map[string]struct {
		later, waits time.Duration
		kind         Kind
	}{
		"the credential still counts": {13 * time.Minute, 0, SignedIn},
		"the credential ran out":      {time.Hour, answerFor, Unreachable},
	} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t, 1)
			s := w.tabs[0]
			w.signedIn(s, "one.example", ana)
			w.now = w.now.Add(c.later)
			w.slow = map[string]time.Duration{"renewing": 50 * time.Second}
			for range 2 { // the second one finds the renewal on its way
				began := time.Now()
				_, err := s.Devices(t.Context())
				if took := time.Since(began); took != c.waits || (err != nil) != (c.waits > 0) || err != nil && !problem(err, "", ProblemUnreachable) {
					t.Errorf("%s: after %s: %v", what, took, err)
				}
			}
			w.kinds(c.kind)
			time.Sleep(time.Minute)
			began := time.Now()
			if _, err := s.Devices(t.Context()); err != nil || time.Since(began) != 0 {
				t.Errorf("%s: after the late answer: after %s: %v", what, time.Since(began), err)
			}
			w.kinds(SignedIn)
		})
	}
}

// queue is a Turn as browsers have it: whoever comes later waits.
type queue chan struct{}

func (q queue) Take(ctx context.Context) (func(), error) {
	select {
	case q <- struct{}{}:
		return func() { <-q }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// While a tab renews, another one waits for its turn, and nobody hears of that. Whoever waits hears after 15 seconds
// that the server is silent, however long the renewal has been going on before.
func TestWaitingForTheTurnOfARenewal(t *testing.T) {
	asks := map[string]func(context.Context, Tab) error{
		"a question": func(ctx context.Context, s Tab) error { _, err := s.Devices(ctx); return err },
		"a check":    func(ctx context.Context, s Tab) error { _, err := s.Check(ctx); return err },
	}
	for name, c := range map[string]struct {
		takes, later, waits time.Duration
		same, silent        bool
	}{
		"another tab is soon done":                    {takes: 5 * time.Second, later: time.Second, waits: 9 * time.Second},
		"another tab hangs":                           {takes: time.Hour, later: time.Second, waits: answerFor, silent: true},
		"this tab hangs":                              {takes: time.Hour, later: time.Second, waits: answerFor, same: true, silent: true},
		"this tab hangs and gives up in the meantime": {takes: time.Hour, later: 50 * time.Second, waits: 10 * time.Second, same: true, silent: true},
	} {
		for what, asked := range asks {
			t.Run(name+", "+what, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w := newWorld(t, 0)
					w.turns = make(queue, 1)
					renewing := w.tab()
					w.signedIn(renewing, "one.example", ana)
					asking := renewing
					if !c.same {
						asking = w.tab()
					}
					w.mu.Lock()
					w.now = w.now.Add(time.Hour)
					w.slow = map[string]time.Duration{"renewing": c.takes}
					w.mu.Unlock()
					go func() { _, _ = renewing.Devices(t.Context()) }()
					time.Sleep(c.later)
					began := time.Now()
					err := asked(t.Context(), asking)
					if took := time.Since(began); took != c.waits || c.silent != problem(err, "", ProblemUnreachable) || !c.silent && err != nil {
						t.Errorf("after %s: %v", took, err)
					}
					want := SignedIn
					if c.silent {
						want = Unreachable
					}
					if got := asking.Now().Kind; got != want {
						t.Errorf("it says %s, not %s", got, want)
					}
					time.Sleep(2 * time.Hour) // all is over
				})
			})
		}
	}
}

// Signing out does not wait for a renewal without an answer longer than for the server to hear of it.
func TestSigningOutEndsARenewal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, 1)
		s := w.tabs[0]
		w.signedIn(s, "one.example", ana)
		w.now = w.now.Add(time.Hour)
		w.slow = map[string]time.Duration{"renewing": time.Hour}
		go func() { _, _ = s.Devices(t.Context()) }()
		synctest.Wait()
		began := time.Now()
		if _, err := s.SignOut(t.Context()); err != nil || time.Since(began) != tellFor {
			t.Errorf("after %s: %v", time.Since(began), err)
		}
		w.kinds(SignedOut)
	})
}

// A person who leaves while a new password waits does not wait for it.
func TestSigningOutEndsTheWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, 1)
		s := w.tabs[0]
		w.signedIn(s, "one.example", ana)
		w.mu.Lock()
		w.slow = map[string]time.Duration{"the password": time.Hour}
		w.mu.Unlock()
		go func() { _, _ = s.SetPassword(context.WithoutCancel(t.Context()), newPassword) }()
		time.Sleep(time.Second)
		began := time.Now()
		if _, err := s.SignOut(t.Context()); err != nil {
			t.Error(err)
		}
		if took := time.Since(began); took > answerFor {
			t.Errorf("signing out took %s", took)
		}
		w.kinds(SignedOut)
	})
}

// The answer to a renewal is lost, the app is closed, and it asks again with what it still has. Nobody is signed out.
func TestALostRenewalSignsNobodyOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, 1)
		w.signedIn(w.tabs[0], "one.example", ana)
		for _, lost := range []struct {
			what string
			slow time.Duration
		}{{"renewed", 70 * time.Second}, {"renewed", 24 * time.Hour}} {
			w.mu.Lock()
			w.slow = map[string]time.Duration{lost.what: lost.slow}
			w.mu.Unlock()
			if _, err := w.tab().Check(t.Context()); err == nil {
				t.Fatalf("an answer after %s was waited for", lost.slow)
			}
			time.Sleep(renewFor) // the renewal is over too
		}
		w.mu.Lock()
		w.slow = nil
		w.mu.Unlock()
		if got, err := ask(t, w.tab(), "/x"); err != nil || got != "200 for ana" {
			w.fail("%q, %v", got, err)
		}
	})
}

// The server gives the old credential up when it hears from the new one, so that one has to be saved by then. Else an
// app that is closed in between comes back with nothing.
func TestANewCredentialIsSavedBeforeTheServerHearsOfIt(t *testing.T) {
	w := newWorld(t, 1)
	w.signedIn(w.tabs[0], "one.example", ana)
	reopened := w.tab()
	w.between = func(what string) error {
		if what != "the subscription" {
			return nil
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		id, saved, _ := strings.Cut(w.rec.Secret.Open(), " ")
		if now := w.servers["https://one.example"].sessions[id].renew; saved != now {
			t.Errorf("the record has %s, and the server hears from %s", saved, now)
		}
		return nil
	}
	if state, err := reopened.Check(t.Context()); err != nil || !state.Subscription.Active {
		t.Errorf("%+v, %v", state, err)
	}
}
