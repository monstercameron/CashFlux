// SPDX-License-Identifier: MIT

package connection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

var ana = Way{Kind: WithPassword, Name: "ana", Password: "right"}

func (w *world) signIn(s Tab, address string, way Way) error {
	server, err := s.Find(w.t.Context(), address, false)
	if err != nil {
		return err
	}
	_, err = s.SignIn(w.t.Context(), server, way)
	return err
}

func (w *world) signedIn(s Tab, address string, way Way) {
	w.t.Helper()
	if err := w.signIn(s, address, way); err != nil {
		w.t.Fatal(err)
	}
}

// news tells all tabs of the last change, as the browser does.
func (w *world) news() {
	for _, s := range w.tabs {
		if err := s.Heard(w.t.Context()); err != nil {
			w.t.Fatal(err)
		}
	}
}

func (w *world) kinds(want ...Kind) {
	w.t.Helper()
	for i, s := range w.tabs {
		if got := s.Now().Kind; got != want[i] {
			w.t.Errorf("tab %d says %s, want %s", i, got, want[i])
		}
	}
}

func problem(err error, field, code string) bool {
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		return false
	}
	return slices.ContainsFunc(invalid.Problems, func(p kernel.Problem) bool { return p.Field == field && p.Code == code })
}

func ask(t *testing.T, s Tab, path string) (string, error) {
	t.Helper()
	answer, err := s.Send(t.Context(), s.Who(), Request{Method: "GET", Path: path})
	if err != nil {
		return "", err
	}
	defer answer.Body.Close()
	raw, err := io.ReadAll(answer.Body)
	return strconv.Itoa(answer.Status) + " " + string(raw), err
}

func TestSigningInAndOut(t *testing.T) {
	w := newWorld(t, 2)
	w.kinds(NoServer, NoServer)
	if err := w.signIn(w.tabs[0], "one.example", Way{Kind: WithPassword, Name: "ana", Password: "wrong"}); !problem(err, "password", ProblemRefused) {
		t.Errorf("a wrong password: %v", err)
	}
	w.signedIn(w.tabs[0], "one.example/", ana)
	w.news()
	w.kinds(SignedIn, SignedIn)
	for i, s := range w.tabs {
		if got, err := ask(t, s, "/v1/files?after=3"); got != "200 for ana" || err != nil {
			t.Errorf("tab %d: %q, %v", i, got, err)
		}
	}
	if err := w.signIn(w.tabs[1], "one.example", ana); !problem(err, "", ProblemSignedIn) {
		t.Errorf("a second sign-in: %v", err)
	}
	out, err := w.tabs[1].SignOut(t.Context())
	if err != nil || !out.Deleted || !out.Told {
		t.Errorf("signed out: %+v, %v", out, err)
	}
	w.news()
	w.kinds(SignedOut, SignedOut)
	if w.rec.SignIn != "" || !w.rec.Secret.Empty() || w.rec.Account != (Account{}) {
		t.Errorf("something of the sign-in stayed: %+v", w.rec)
	}
	if _, err := ask(t, w.tabs[0], "/v1/files"); !errors.Is(err, ErrChanged) {
		t.Errorf("a request after it: %v", err)
	}
}

func TestSigningOutWithoutTheServer(t *testing.T) {
	for _, kind := range []Credential{Saved, Cookie} {
		w := newWorld(t, 1)
		server := w.serve("https://one.example", "srv-1", kind)
		w.signedIn(w.tabs[0], "one.example", ana)
		delete(w.servers, "https://one.example")
		if out, err := w.tabs[0].SignOut(t.Context()); err != nil || !out.Deleted || out.Told {
			t.Errorf("%s: %+v, %v", kind, out, err)
		}
		if got := len(w.rec.Ended); kind == Cookie && got != 1 || kind == Saved && got != 0 {
			t.Errorf("%s: %d ended sign-ins are noted", kind, got)
		}
		w.servers["https://one.example"] = server
		w.tab() // the app starts again
		w.news()
		w.kinds(SignedOut, SignedOut)
		for id, se := range server.sessions {
			if kind == Cookie && !se.over {
				t.Errorf("%s was not told of %s", server.id, id)
			}
		}
		if len(w.rec.Ended) != 0 {
			t.Errorf("%s: still noted", kind)
		}
	}
}

func TestSigningOutThatCannotBeDeletedStillEndsIt(t *testing.T) {
	w := newWorld(t, 1)
	w.signedIn(w.tabs[0], "one.example", ana)
	w.unsaved = true
	if out, err := w.tabs[0].SignOut(t.Context()); err != nil || out.Deleted || !out.Told {
		t.Errorf("%+v, %v", out, err)
	}
	w.news()
	w.kinds(SignedOut)
	w.unsaved = false
	s := w.tab() // what is left on the disk is worth nothing
	if state, err := s.Check(t.Context()); err != nil || state.Kind != Expired {
		t.Errorf("after the next start: %+v, %v", state, err)
	}
}

func TestATypedCodeStaysWhenItIsRefused(t *testing.T) {
	w := newWorld(t, 2)
	w.signedIn(w.tabs[0], "one.example", Way{Kind: WithAccessCode, Code: "typed-code"})
	w.news()
	server := w.servers["https://one.example"]
	server.open = []Way{{Code: "new-code"}}
	state, err := w.tabs[1].Check(t.Context())
	if err != nil || state.Kind != Expired || !state.Typed || w.rec.Secret.Open() != "typed-code" {
		t.Fatalf("%+v, %v", state, err)
	}
	w.news()
	w.kinds(Expired, Expired)
	if err := w.signIn(w.tabs[0], "one.example", Way{Kind: WithAccessCode, Code: "new-code"}); err != nil {
		t.Fatal(err)
	}
	w.news()
	w.kinds(SignedIn, SignedIn)
}

func TestNoAnswerEndsNothing(t *testing.T) {
	w := newWorld(t, 1)
	s := w.tabs[0]
	w.signedIn(s, "one.example", ana)
	server := w.servers["https://one.example"]
	delete(w.servers, "https://one.example")
	if _, err := ask(t, s, "/v1/files"); !errors.Is(err, errLost) {
		t.Errorf("no answer: %v", err)
	}
	w.kinds(Unreachable)
	w.now = w.now.Add(time.Hour)
	if state, err := s.Check(t.Context()); err == nil || state.Kind != Unreachable || state.Account.ID != "ana" {
		t.Errorf("%+v, %v", state, err)
	}
	w.servers["https://one.example"] = server
	if _, err := ask(t, s, "/v1/files"); err != nil {
		t.Error(err)
	}
	w.kinds(SignedIn)
}

// Another server at the address gets nothing secret (world.mine looks), and the sign-in is over.
func TestAnotherServerAtTheAddress(t *testing.T) {
	w := newWorld(t, 1)
	s := w.tabs[0]
	found, err := s.Find(t.Context(), "one.example", false)
	if err != nil {
		t.Fatal(err)
	}
	w.signedIn(s, "one.example", ana)
	other := w.serve("https://one.example", "srv-2", Saved)
	if state, err := s.Check(t.Context()); err != nil || state.Kind != Expired {
		t.Errorf("%+v, %v", state, err)
	}
	if _, err := s.SignIn(t.Context(), found, ana); !problem(err, "address", ProblemOtherServer) {
		t.Errorf("signing in to what was found before: %v", err)
	}
	if len(other.sent)+len(other.sessions) != 0 {
		t.Error("the other server heard of it")
	}
}

// The credential that the server replaced counts, though the disk was full, and another tab's news
// with the old one does not undo it.
func TestARenewalThatCannotBeSaved(t *testing.T) {
	w := newWorld(t, 1)
	s := w.tabs[0]
	w.signedIn(s, "one.example", ana)
	w.unsaved = true
	for range 2 {
		if state, err := s.Check(t.Context()); err != nil || state.Kind != SignedIn {
			t.Fatalf("%+v, %v", state, err)
		}
		w.news()
	}
	w.unsaved = false
	if _, err := s.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if state, err := w.tab().Check(t.Context()); err != nil || state.Kind != SignedIn {
		t.Errorf("the next start: %+v, %v", state, err)
	}
}

func TestASignInThatCannotBeSavedIsEnded(t *testing.T) {
	w := newWorld(t, 1)
	w.unsaved = true
	if err := w.signIn(w.tabs[0], "one.example", ana); !problem(err, "", ProblemNotSaved) {
		t.Error(err)
	}
	for id, se := range w.servers["https://one.example"].sessions {
		if !se.over {
			t.Errorf("%s goes on", id)
		}
	}
	w.kinds(NoServer)
}

func TestWithoutAServer(t *testing.T) {
	api := New(Ports{})
	if kind := api.Now().Kind; kind != NoServer {
		t.Errorf("it says %s", kind)
	}
	if _, err := api.Find(t.Context(), "one.example", false); err == nil {
		t.Error("it found a server")
	}
	if out, err := api.SignOut(t.Context()); err != nil || !out.Deleted {
		t.Errorf("%+v, %v", out, err)
	}
}

func TestAPasswordNeedsTwelveCharacters(t *testing.T) {
	w := newWorld(t, 1)
	s := w.tabs[0]
	if err := w.signIn(s, "one.example", Way{Kind: WithNewAccount, Name: "cy", Password: "short"}); !problem(err, "password", ProblemPassword) {
		t.Error(err)
	}
	if err := w.signIn(s, "one.example", Way{Kind: WithNewAccount, Name: "ana", Password: "long enough for it"}); !problem(err, "name", ProblemTaken) {
		t.Error(err)
	}
	w.signedIn(s, "one.example", Way{Kind: WithNewAccount, Name: "cy", Password: "long enough for it"})
	if err := s.SignOutDevice(t.Context(), "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Error(err)
	}
	w.kinds(SignedIn)
}

func TestAddresses(t *testing.T) {
	for address, want := range map[string]string{
		"one.example": "https://one.example", " https://One.Example/ ": "https://one.example", "http://localhost:8080": "http://localhost:8080",
		"http://127.0.0.1:9": "http://127.0.0.1:9", "http://[::1]:9": "http://[::1]:9",
		"http://one.example": "plain", "http://localhost.one.example": "plain", "http://192.168.0.4": "plain",
		"": "", "https://": "", "https://ana:x@one.example": "", "https://one.example/x": "", "https://one.example?x": "", "https://one.example#x": "", "https://one.example#": "", "ftp://one.example": "", "javascript://one.example": "", "one example": "",
	} {
		clean, plain, ok := cleanAddress(address)
		if got := clean; plain && want != "plain" || !plain && got != want || ok != (want != "") {
			t.Errorf("%q: %q, plain %v, ok %v", address, clean, plain, ok)
		}
	}
	w := newWorld(t, 1)
	w.serve("http://one.example", "srv-9", Saved)
	if err := w.signIn(w.tabs[0], "http://one.example", ana); !problem(err, "address", ProblemPlain) {
		t.Errorf("without consent: %v", err)
	}
	if _, err := w.tabs[0].SignIn(t.Context(), Server{ID: "srv-9", Address: "http://one.example"}, ana); !problem(err, "address", ProblemPlain) {
		t.Errorf("without consent, past Find: %v", err)
	}
	if server, err := w.tabs[0].Find(t.Context(), "http://one.example", true); err != nil || !server.Plain {
		t.Errorf("with consent: %+v, %v", server, err)
	}
}

func TestPaths(t *testing.T) {
	for path, want := range map[string]bool{
		"/v1/files": true, "/v1/files?after=3&name=a%20b": true, "/v1/authors": true, "/cashflux.v2.BlobSync/ListChanges": true,
		// The answers to these have credentials.
		"/v1/auth/refresh": false, "/v1/auth": false, "/v1/%61uth/session/code": false, "/v1/%2561uth/refresh": false, "/V1/Auth/refresh": false, "/v1/auth/refresh?a=b": false, "/v1/admin/session/login": false,
		"/cashflux.v1.AuthService/SetPassword": false, "/cashflux.v1.%41uthService/RefreshToken": false,
		"/": true, "/a%20b": true,
		"": false, "v1": false, "//one.example/v1": false, "https://one.example/v1": false, "/v1//x": false, "/v1/../x": false, "/v1/./x": false, "/v1/..": false,
		"/v1\\x": false, "/v1/%2e%2e/x": false, "/v1/%2E%2e%2fx": false, "/%2fone.example": false, "/v1%5cx": false, "/v1/%252e%252e/x": false, "/%25252f": false,
		"/v1\nx": false, "/v1%0d%0ax": false, "/v1?x\r\ny": false, "/v1#x": false, "/v1 x": false, "/v1%zz": false,
	} {
		if got := (Request{Method: "GET", Path: path}).check() == nil; got != want {
			t.Errorf("%q: %v, want %v", path, got, want)
		}
	}
	for _, r := range []Request{
		{Method: "GET", Path: "/x", Header: map[string]string{"Authorization": "x"}}, {Method: "GET", Path: "/x", Header: map[string]string{" cookie": "x"}},
		{Method: "GET", Path: "/x", Header: map[string]string{"X-A": "x\r\nHost: y"}}, {Method: "GET /", Path: "/x"}, {Path: "/x"},
	} {
		if r.check() == nil {
			t.Errorf("%+v is let through", r)
		}
	}
}

// Whatever prints a credential prints "(hidden)".
func TestACredentialIsNeverText(t *testing.T) {
	const value = "very-secret"
	record := Record{SignIn: "s", Secret: NewSecret(value)}
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	way := Way{Kind: WithRecovery, Password: value, Code: value}
	text := string(raw)
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		text += fmt.Sprintf(verb, record) + fmt.Sprintf(verb, &record) + fmt.Sprintf(verb, record.Secret) + fmt.Sprintf(verb, Grant{Secret: NewSecret(value), Short: NewSecret(value)})
	}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
		text += fmt.Sprintf(verb, way) + fmt.Sprintf(verb, PasswordDraft{Old: value, New: value})
	}
	if strings.Contains(text, value) || strings.Contains(text, fmt.Sprintf("%x", value)) {
		t.Errorf("it can be read in %s", text)
	}
}

// A long answer stops when the sign-in ends, and a request under way never becomes somebody else's.
func TestAnAnswerForSomebodyElse(t *testing.T) {
	w := newWorld(t, 1)
	s := w.tabs[0]
	w.signedIn(s, "one.example", ana)
	who := s.Who()
	w.between = func(what string) error {
		if what == "the answer" {
			w.between = nil
			if _, err := s.SignOut(t.Context()); err != nil {
				t.Error(err)
			}
			w.signedIn(s, "one.example", Way{Kind: WithPassword, Name: "bo", Password: "right"})
		}
		return nil
	}
	if _, err := s.Send(t.Context(), who, Request{Method: "GET", Path: "/x"}); !errors.Is(err, ErrChanged) {
		t.Errorf("the answer for ana came to bo: %v", err)
	}
	if _, err := s.Send(t.Context(), who, Request{Method: "GET", Path: "/y"}); !errors.Is(err, ErrChanged) {
		t.Errorf("a request of ana's goes out as bo's: %v", err)
	}
	if sent := w.servers["https://one.example"].sent; !slices.Equal(sent, []string{"ana /x"}) {
		t.Errorf("sent %v", sent)
	}
}

// Without turns, somebody else can sign in while a tab renews with the cookie. The cookie is theirs by
// then, and the tab must not go on with it as who it was.
func TestTheCookieIsSomebodyElsesByNow(t *testing.T) {
	w := newWorld(t, 2)
	w.locks = false
	w.serve("https://one.example", "srv-1", Cookie)
	w.signedIn(w.tabs[0], "one.example", ana)
	w.news()
	w.between = func(what string) error {
		if what == "renewing" {
			w.between = nil
			if _, err := w.tabs[1].SignOut(t.Context()); err != nil {
				t.Error(err)
			}
			w.signedIn(w.tabs[1], "one.example", Way{Kind: WithPassword, Name: "bo", Password: "right"})
		}
		return nil
	}
	who := w.tabs[0].Who()
	if state, err := w.tabs[0].Check(t.Context()); err != nil || state.Account.ID != "bo" || w.tabs[0].Who() == who {
		t.Errorf("%+v, %v", state, err)
	}
	if _, err := w.tabs[0].Send(t.Context(), who, Request{Method: "GET", Path: "/x"}); !errors.Is(err, ErrChanged) {
		t.Errorf("as ana: %v", err)
	}
	if got, err := ask(t, w.tabs[0], "/x"); err != nil || got != "200 for bo" {
		t.Errorf("%q, %v", got, err)
	}
	if w.rec.Account.ID != "bo" {
		t.Errorf("the record is of %q", w.rec.Account.ID)
	}
}

// Tabs do things in any order and in the middle of what others do, with turns and without them, and
// answers get lost. Nothing secret goes to another server, nobody is asked for as somebody else, and
// in the end all tabs say the same. While every answer comes, nobody is signed out by a renewal.
func TestTabsInAnyOrder(t *testing.T) {
	for seed := range 4000 {
		t.Run(strconv.Itoa(seed), func(t *testing.T) {
			rnd := &dice{uint64(seed)}
			w := newWorld(t, 3)
			w.locks = seed%2 == 0
			if seed%16 == 0 {
				w.late = 100 * time.Microsecond
			}
			lossy := seed%4 > 1
			w.serve("https://one.example", "srv-1", []Credential{Saved, Cookie}[seed/4%2])
			w.serve("https://two.example", "srv-2", Cookie)
			depth, calm, ended := 0, false, false
			var busy [3]bool
			var act func()
			w.between = func(what string) error {
				if calm {
					return nil
				}
				if depth < 3 && rnd.roll(5) == 0 {
					act()
				}
				if lossy && what != "saving" && what != "reading" && rnd.roll(12) == 0 {
					w.note("no answer to %s", what)
					return errLost
				}
				return nil
			}
			act = func() {
				depth++
				defer func() { depth-- }()
				var idle []int
				for idx := range w.tabs {
					if !busy[idx] {
						idle = append(idle, idx)
					}
				}
				i := idle[rnd.roll(len(idle))]
				busy[i] = true
				defer func() { busy[i] = false }()
				s := w.tabs[i]
				defer rested(s)
				var err error
				what := ""
				sides := 9
				if seed%3 == 0 {
					sides = 10
				}
				switch rnd.roll(sides) {
				case 0:
					what = "signs out"
					_, err = s.SignOut(t.Context())
				case 1, 2:
					what = "signs in"
					way := ana
					way.Name = []string{"ana", "bo"}[rnd.roll(2)]
					err = w.signIn(s, []string{"one.example", "two.example"}[rnd.roll(2)], way)
				case 3:
					what = "hears the news"
					err = s.Heard(t.Context())
				case 4:
					w.now = w.now.Add(20 * time.Minute)
				case 9:
					what = "has a new password"
					ended = ended || !w.locks // another tab may renew before it hears of the new sign-in
					_, err = s.SetPassword(t.Context(), PasswordDraft{Old: "right", New: "long enough for it"})
				default:
					who := s.Who()
					what = "asks as " + who.Account
					var answer Answer
					if answer, err = s.Send(t.Context(), who, Request{Method: "GET", Path: "/x"}); err == nil {
						raw, _ := io.ReadAll(answer.Body)
						answer.Body.Close()
						if answer.Status == 200 && string(raw) != "for "+who.Account {
							w.fail("tab %d asked as %s and got %s", i, who.Account, raw)
						}
					}
				}
				if what != "" {
					w.note("tab %d %s: %v; it says %s %s", i, what, err, s.Now().Kind, s.Now().Account.ID)
				}
				if errors.Is(err, ErrExpired) && !lossy && !ended {
					w.fail("tab %d was signed out though every answer came", i)
				}
			}
			for range 25 {
				act()
			}
			calm = true
			w.news()
			for i, s := range w.tabs {
				state, err := s.Check(t.Context())
				w.note("tab %d in the end: %s %s, %v", i, state.Kind, state.Account.ID, err)
				if err != nil {
					w.fail("tab %d cannot check: %v", i, err)
				}
			}
			w.news()
			for i, s := range w.tabs {
				if s.Who().SignIn != w.rec.SignIn {
					w.fail("tab %d has %+v, and the record %s", i, s.Who(), w.rec.SignIn)
				}
				if s.Who() == (Who{}) {
					continue
				}
				if got, err := ask(t, s, "/end"); err != nil || got != "200 for "+w.rec.Account.ID {
					w.fail("tab %d: %q, %v", i, got, err)
				}
			}
		})
	}
}

// The server is there in each of these, so nobody is told that it cannot be reached.
func TestWhatTheServerSaysIsNotUnreachable(t *testing.T) {
	for says, code := range map[error]string{ErrBusy: ProblemBusy, ErrSuspended: ProblemSuspended} {
		w := newWorld(t, 1)
		s := w.tabs[0]
		at := "signing in"
		w.between = func(what string) error {
			if what == at {
				return says
			}
			return nil
		}
		if err := w.signIn(s, "one.example", ana); !problem(err, "", code) {
			t.Errorf("signing in: %v, want %s", err, code)
		}
		at = "asking"
		w.signedIn(s, "one.example", ana)
		if _, err := s.SetPassword(t.Context(), newPassword); !problem(err, "", code) || s.Now().Kind != SignedIn {
			t.Errorf("a new password: %v, want %s; %s", err, code, s.Now().Kind)
		}
	}
}

func TestANameIsNeeded(t *testing.T) {
	for _, kind := range []WayKind{WithPassword, WithNewAccount, WithRecovery} {
		for _, name := range []string{"", "  ", strings.Repeat("a", 129)} {
			w := newWorld(t, 1)
			if err := w.signIn(w.tabs[0], "one.example", Way{Kind: kind, Name: name, Password: "long enough for it", Code: "x"}); !problem(err, "name", ProblemName) {
				t.Errorf("%s with %d characters: %v", kind, len(name), err)
			}
		}
	}
}

type noopTurn struct{}

func (noopTurn) Take(context.Context) (func(), error) { return func() {}, nil }

type blockingRenewBackend struct {
	Backend
	started  chan struct{}
	release  chan struct{}
	renews   int
	renewsMu sync.Mutex
}

func (b *blockingRenewBackend) Renew(ctx context.Context, rec Record) (Grant, error) {
	b.renewsMu.Lock()
	b.renews++
	n := b.renews
	b.renewsMu.Unlock()
	if n == 1 {
		close(b.started)
		select {
		case <-b.release:
		case <-ctx.Done():
			return Grant{}, ctx.Err()
		}
	}
	return b.Backend.Renew(ctx, rec)
}

func (b *blockingRenewBackend) count() int {
	b.renewsMu.Lock()
	defer b.renewsMu.Unlock()
	return b.renews
}

// TestConcurrentRenewSerializesWithinTab verifies that concurrent callers on one Tab
// (Send, Devices, Check) share a single Backend.Renew round-trip even when Turn is nil
// or a no-op, so a rotating refresh token is never presented twice at once.
func TestConcurrentRenewSerializesWithinTab(t *testing.T) {
	for _, tc := range []struct {
		name string
		turn Turn
	}{
		{name: "nil turn", turn: nil},
		{name: "noop turn", turn: noopTurn{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t, 1)
			w.serve("https://one.example", "srv-1", Saved)
			w.signedIn(w.tabs[0], "one.example", ana)

			// Fresh Tab reopened on the same saved record (no short credential yet).
			backend := &blockingRenewBackend{
				Backend: w,
				started: make(chan struct{}),
				release: make(chan struct{}),
			}
			reopened := NewTab(Ports{
				Keeper:  w,
				Turn:    tc.turn,
				Backend: backend,
				Clock:   func() time.Time { return w.now },
				NewID:   func() string { w.ids++; return "reopened-" + strconv.Itoa(w.ids) },
			})
			if err := reopened.Start(t.Context()); err != nil {
				t.Fatalf("Start: %v", err)
			}
			who := reopened.Who()
			if who == (Who{}) {
				t.Fatal("reopened Who() is empty after Start")
			}

			const callers = 6
			errs := make(chan error, callers)
			var wg sync.WaitGroup
			// First caller enters Renew and blocks until released.
			wg.Add(1)
			go func() {
				defer wg.Done()
				ans, err := reopened.Send(t.Context(), who, Request{Method: "GET", Path: "/x"})
				if err == nil {
					ans.Body.Close()
				}
				errs <- err
			}()
			<-backend.started

			// Remaining callers race Devices, Check, and Send while the first renewal is in flight.
			for i := 1; i < callers; i++ {
				wg.Add(1)
				kind := i % 3
				go func() {
					defer wg.Done()
					switch kind {
					case 0:
						_, err := reopened.Devices(t.Context())
						errs <- err
					case 1:
						_, err := reopened.Check(t.Context())
						errs <- err
					default:
						ans, err := reopened.Send(t.Context(), who, Request{Method: "GET", Path: "/x"})
						if err == nil {
							ans.Body.Close()
						}
						errs <- err
					}
				}()
			}
			time.Sleep(25 * time.Millisecond)
			close(backend.release)
			wg.Wait()
			close(errs)

			for err := range errs {
				if err != nil {
					t.Fatalf("concurrent caller error: %v", err)
				}
			}
			if got := backend.count(); got != 1 {
				t.Fatalf("Backend.Renew calls = %d, want 1", got)
			}
			if reopened.Who() != who {
				t.Fatalf("Who() after concurrent renew = %+v, want %+v", reopened.Who(), who)
			}
		})
	}
}

// Something that takes a question and says nothing is no server, and nobody waits for it for ever.
func TestAnAddressThatNeverAnswers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, 1)
		w.between = func(string) error { time.Sleep(time.Hour); return nil }
		if _, err := w.tabs[0].Find(t.Context(), "one.example", false); !problem(err, "address", ProblemUnreachable) {
			t.Errorf("it says %v", err)
		}
	})
}
