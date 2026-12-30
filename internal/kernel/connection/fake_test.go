// SPDX-License-Identifier: MIT

package connection

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

var errLost = errors.New("no answer")

// world is one browser with some tabs, and the servers it can reach.
type world struct {
	mu      sync.Mutex
	t       *testing.T
	servers map[string]*fakeServer // by address
	rec     Record
	cookies map[string]string // address: the sign-in
	tabs    []Tab
	now     time.Time
	ids     int
	held    bool
	locks   bool
	turns   queue         // when there is one, a tab waits for its turn as in a browser
	late    time.Duration // how long a tab still has its turn after it is done

	// between is called whenever a tab talks to a server or to the disk.
	between func(what string) error
	// slow is how long each of these steps takes. A caller that is stopped does not wait.
	slow    map[string]time.Duration
	unsaved bool   // the disk takes nothing
	device  string // the last one a server gave
	bare    bool   // a new password comes without a new sign-in
	trace   []string
	windows []*window
	blocked bool // the browser lets no window open
}

// fakeServer replaces a saved credential at each renewal. It answers the one before until it hears from the new one,
// and after that the old one ends the sign-in.
type fakeServer struct {
	id       string
	sessions map[string]*session
	open     []Way // the names and passwords it knows
	sent     []string
	ways     []WayKind
	kind     Credential
}

type session struct {
	account, renew, short string
	before                string // the credential that renew has replaced
	arrived               bool   // the server has heard from whoever has renew
	over                  bool
}

func newWorld(t *testing.T, tabs int) *world {
	w := &world{t: t, servers: map[string]*fakeServer{}, cookies: map[string]string{}, locks: true, now: time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)}
	w.serve("https://one.example", "srv-1", Saved)
	for range tabs {
		w.tab()
	}
	return w
}

func (w *world) serve(address, id string, kind Credential) *fakeServer {
	s := &fakeServer{id: id, kind: kind, sessions: map[string]*session{}, ways: []WayKind{WithPassword, WithNewAccount, WithAccessCode}, open: []Way{{Name: "ana", Password: "right"}, {Name: "bo", Password: "right"}, {Code: "typed-code"}}}
	w.servers[address] = s
	return s
}

func (w *world) tab() Tab {
	s := NewTab(Ports{Keeper: w, Turn: w, Backend: w, Window: w, Clock: func() time.Time {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.now
	}, NewID: func() string { return w.id("sign-in") }})
	if err := s.Start(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
	w.tabs = append(w.tabs, s)
	return s
}

func (w *world) id(kind string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.idLocked(kind)
}

func (w *world) idLocked(kind string) string {
	w.ids++
	return fmt.Sprintf("%s-%d", kind, w.ids)
}

func (w *world) note(format string, a ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.noteLocked(format, a...)
}

func (w *world) noteLocked(format string, a ...any) {
	w.trace = append(w.trace, fmt.Sprintf(format, a...))
}

func (w *world) fail(format string, a ...any) {
	w.t.Helper()
	w.mu.Lock()
	trace := strings.Join(w.trace, "\n")
	w.mu.Unlock()
	w.t.Fatalf("%s\n%s", trace, fmt.Sprintf(format, a...))
}

func (w *world) step(ctx context.Context, what string) error {
	w.mu.Lock()
	between, slow := w.between, w.slow[what]
	w.mu.Unlock()
	if slow > 0 {
		select {
		case <-time.After(slow):
		case <-ctx.Done():
		}
	}
	if between != nil {
		if err := between(what); err != nil {
			return err
		}
	}
	return ctx.Err()
}

var errBusy = errors.New("another tab has its turn")

func (w *world) Take(ctx context.Context) (func(), error) {
	if w.turns != nil {
		return w.turns.Take(ctx)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.locks {
		return func() {}, ctx.Err()
	}
	if w.held {
		return nil, errBusy
	}
	w.held = true
	return func() {
		if w.late > 0 {
			time.Sleep(w.late)
		}
		w.mu.Lock()
		w.held = false
		w.mu.Unlock()
	}, nil
}

// rested waits until the renewal that s has begun is over. It goes on when whoever asked for it is gone, and in a
// browser the other tabs wait for its turn.
func rested(s Tab) {
	tab := s.(*service)
	tab.mu.Lock()
	call := tab.inflight
	tab.mu.Unlock()
	if call != nil {
		<-call.done
	}
}

func (w *world) Read(ctx context.Context) (Record, error) {
	if err := w.step(ctx, "reading"); err != nil {
		return Record{}, err
	}
	w.mu.Lock()
	rec := w.rec
	w.mu.Unlock()
	return rec, nil
}

func (w *world) Replace(ctx context.Context, n uint64, next Record) (Record, error) {
	if err := w.step(ctx, "saving"); err != nil {
		return Record{}, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.unsaved {
		return Record{}, errors.New("the disk is full")
	}
	if n != w.rec.N {
		return Record{}, ErrMoved
	}
	next.N = n + 1
	w.rec = next
	w.noteLocked("saved as %d: %s %s refused %v ended %d", next.N, next.SignIn, next.Account.ID, next.Refused, len(next.Ended))
	return next, nil
}

func (w *world) atLocked(address string) (*fakeServer, error) {
	if s := w.servers[address]; s != nil {
		return s, nil
	}
	return nil, errLost
}

func (w *world) at(ctx context.Context, address, what string) (*fakeServer, error) {
	if err := w.step(ctx, what); err != nil {
		return nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.atLocked(address)
}

// mineLocked is the server that a credential belongs to. One that goes to another is the end of the test.
func (w *world) mineLocked(server Server, what string) (*fakeServer, error) {
	s, err := w.atLocked(server.Address)
	if err == nil && s.id != server.ID {
		trace := strings.Join(w.trace, "\n")
		w.mu.Unlock()
		w.t.Fatalf("%s\n%s", trace, fmt.Sprintf("%s: something secret of %s goes to %s", what, server.ID, s.id))
	}
	return s, err
}

func (w *world) Look(ctx context.Context, address string) (Server, error) {
	if err := w.step(ctx, "looking"); err != nil {
		return Server{}, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	s, err := w.atLocked(address)
	if err != nil {
		return Server{}, err
	}
	return Server{ID: s.id, Address: address, Ways: s.ways}, nil
}

func (s *fakeServer) grant(w *world, id string) Grant {
	se := s.sessions[id]
	se.before, se.renew, se.short, se.arrived = se.renew, w.idLocked("renew"), w.idLocked("short"), false
	return s.gives(w, id)
}

// gives is the grant that a sign-in has now.
func (s *fakeServer) gives(w *world, id string) Grant {
	se := s.sessions[id]
	w.device = id
	g := Grant{Device: id, Account: Account{ID: se.account, Name: se.account}, Credential: s.kind, Short: NewSecret(id + " " + se.short), Ends: w.now.Add(15 * time.Minute)}
	if s.kind == Saved {
		g.Secret = NewSecret(id + " " + se.renew)
	}
	return g
}

func (w *world) SignIn(ctx context.Context, server Server, way Way) (Grant, error) {
	if err := w.step(ctx, "signing in"); err != nil {
		return Grant{}, err
	}
	account := way.Name
	if way.Kind == WithGoogle || way.Kind == WithGitHub {
		code, err := way.Window().Visit(ctx, server.Address)
		if err != nil {
			return Grant{}, err
		}
		account = code
	}
	g, err := w.enter(server, way, account)
	if err != nil {
		return Grant{}, err
	}
	if err := w.step(ctx, "signed in"); err != nil {
		return Grant{}, err // the answer was lost
	}
	return g, nil
}

func (w *world) enter(server Server, way Way, account string) (Grant, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s, err := w.mineLocked(server, "signing in")
	if err != nil {
		return Grant{}, err
	}
	switch way.Kind {
	case WithGoogle, WithGitHub:
	case WithNewAccount:
		if slices.ContainsFunc(s.open, func(o Way) bool { return o.Name == way.Name }) {
			return Grant{}, ErrTaken
		}
		s.open = append(s.open, Way{Name: way.Name, Password: way.Password})
	default:
		if !slices.ContainsFunc(s.open, func(o Way) bool {
			return o.Name == way.Name && o.Password == way.Password && o.Code == way.Code
		}) {
			return Grant{}, ErrRefused
		}
	}
	if way.Kind == WithAccessCode {
		account = "owner"
	}
	id := w.idLocked("session")
	s.sessions[id] = &session{account: account}
	g := s.grant(w, id)
	if way.Kind == WithNewAccount {
		g.RecoveryCode = NewSecret("recovery")
	}
	if way.Kind == WithAccessCode {
		g.Credential, g.Secret = Typed, NewSecret(way.Code)
	}
	if s.kind == Cookie && way.Kind != WithAccessCode {
		w.cookies[server.Address] = id
	}
	w.noteLocked("%s signs %s in", s.id, account)
	return g, nil
}

func (w *world) of(s *fakeServer, rec Record) string {
	if rec.Credential == Cookie {
		return w.cookies[rec.Server.Address]
	}
	id, renew, _ := strings.Cut(rec.Secret.Open(), " ")
	switch se := s.sessions[id]; {
	case se == nil:
		return ""
	case se.renew != renew && (se.before != renew || se.arrived):
		if se.before == renew {
			w.noteLocked("%s ends %s, whose old credential came back", s.id, id)
			se.over = true
		}
		return ""
	}
	return id
}

func (w *world) Renew(ctx context.Context, rec Record) (Grant, error) {
	if err := w.step(ctx, "renewing"); err != nil {
		return Grant{}, err
	}
	grant, err := w.renew(rec)
	if err == nil {
		err = w.step(ctx, "renewed")
	}
	return grant, err
}

func (w *world) renew(rec Record) (Grant, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s, err := w.mineLocked(rec.Server, "renewing")
	if err != nil {
		return Grant{}, err
	}
	if rec.Credential == Typed {
		if !slices.ContainsFunc(s.open, func(o Way) bool { return o.Code != "" && o.Code == rec.Secret.Open() }) {
			return Grant{}, ErrRefused
		}
		id := w.idLocked("session")
		s.sessions[id] = &session{account: "owner"}
		g := s.grant(w, id)
		g.Credential, g.Secret = Typed, rec.Secret
		return g, nil
	}
	id := w.of(s, rec)
	if se := s.sessions[id]; se == nil || se.over {
		w.noteLocked("%s refuses to renew", s.id)
		return Grant{}, ErrRefused
	}
	w.noteLocked("%s renews %s of %s for %s", s.id, id, s.sessions[id].account, rec.Account.ID)
	if _, renew, _ := strings.Cut(rec.Secret.Open(), " "); rec.Credential == Saved && s.sessions[id].renew != renew {
		s.sessions[id].short = w.idLocked("short")
		return s.gives(w, id), nil
	}
	return s.grant(w, id), nil
}

func (w *world) Subscription(ctx context.Context, server Server, short Secret) (Subscription, error) {
	if err := w.step(ctx, "the subscription"); err != nil {
		return Subscription{}, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	_, _, err := w.askedLocked(server, short)
	return Subscription{Status: "active", Active: err == nil}, err
}

func (w *world) End(ctx context.Context, rec Record, short Secret) error {
	if err := w.step(ctx, "ending"); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	s, err := w.mineLocked(rec.Server, "ending")
	if err != nil {
		return err
	}
	id := w.of(s, rec)
	if id == "" {
		id, _, _ = strings.Cut(short.Open(), " ")
	}
	delete(w.cookies, rec.Server.Address)
	if se := s.sessions[id]; se == nil || se.over {
		return ErrRefused
	}
	s.sessions[id].over = true
	w.noteLocked("%s ends %s", s.id, id)
	return nil
}

func (w *world) askedLocked(server Server, short Secret) (*fakeServer, *session, error) {
	s, err := w.mineLocked(server, "asking")
	if err != nil {
		return nil, nil, err
	}
	id, value, _ := strings.Cut(short.Open(), " ")
	if se := s.sessions[id]; se != nil && !se.over && se.short == value {
		se.arrived = true
		return s, se, nil
	}
	return s, nil, ErrRefused
}

func (w *world) Send(ctx context.Context, server Server, short Secret, request Request) (Answer, error) {
	if err := w.step(ctx, "asking"); err != nil {
		return Answer{}, err
	}
	w.mu.Lock()
	s, se, err := w.askedLocked(server, short)
	if errors.Is(err, ErrRefused) {
		w.mu.Unlock()
		return Answer{Status: 401, Body: io.NopCloser(strings.NewReader("no"))}, nil
	}
	if err != nil {
		w.mu.Unlock()
		return Answer{}, err
	}
	account := se.account
	s.sent = append(s.sent, account+" "+request.Path)
	w.mu.Unlock()
	return Answer{Status: 200, Body: io.NopCloser(strings.NewReader("for " + account))}, w.step(ctx, "the answer")
}

func (w *world) Devices(ctx context.Context, server Server, short Secret) ([]Device, error) {
	if err := w.step(ctx, "asking"); err != nil {
		return nil, err
	}
	w.mu.Lock()
	_, _, err := w.askedLocked(server, short)
	dev := w.device
	w.mu.Unlock()
	return []Device{{ID: "d1"}, {ID: dev}}, err
}

func (w *world) SignOutDevice(ctx context.Context, server Server, short Secret, id string) error {
	if err := w.step(ctx, "asking"); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, _, err := w.askedLocked(server, short); err != nil {
		return err
	}
	if id != "d1" {
		return kernel.ErrNotFound
	}
	return nil
}

// SetPassword ends every sign-in of the account and gives a new one, as the server does.
func (w *world) SetPassword(ctx context.Context, rec Record, short Secret, draft PasswordDraft) (Grant, error) {
	if err := w.step(ctx, "asking"); err != nil {
		return Grant{}, err
	}
	w.mu.Lock()
	s, se, err := w.askedLocked(rec.Server, short)
	switch {
	case err != nil:
		w.mu.Unlock()
		return Grant{}, err
	case draft.Name != se.account && draft.Name == "bo":
		w.mu.Unlock()
		return Grant{}, ErrTaken
	case draft.Old != s.password(se.account):
		w.mu.Unlock()
		return Grant{}, ErrOld
	}
	s.changePassword(se.account, draft.New)
	for _, other := range s.sessions {
		other.over = other.over || other.account == se.account
	}
	g := Grant{RecoveryCode: NewSecret("new recovery")}
	if !w.bare {
		id := w.idLocked("session")
		s.sessions[id] = &session{account: se.account}
		g = s.grant(w, id)
		g.RecoveryCode = NewSecret("new recovery")
		if s.kind == Cookie {
			w.cookies[rec.Server.Address] = id
		}
	}
	w.noteLocked("%s has a new password for %s", s.id, se.account)
	w.mu.Unlock()
	return g, w.step(ctx, "the password")
}

func (s *fakeServer) password(account string) string {
	return s.open[slices.IndexFunc(s.open, func(o Way) bool { return o.Name == account })].Password
}

func (s *fakeServer) changePassword(account, password string) {
	s.open[slices.IndexFunc(s.open, func(o Way) bool { return o.Name == account })].Password = password
}

// window is the window of Google or GitHub.
type window struct {
	w      *world
	closed bool
}

func (w *world) Open() (Opened, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.blocked {
		return nil, errors.New("the browser says no")
	}
	w.noteLocked("a window opens")
	w.windows = append(w.windows, &window{w: w})
	return w.windows[len(w.windows)-1], nil
}

func (o *window) Back() string { return "https://app.example/signed-in.html" }

func (o *window) Visit(ctx context.Context, address string) (string, error) {
	return "somebody", o.w.step(ctx, "the window")
}

func (o *window) Close() { o.closed = true }

// dice are numbers that look random and are the same for the same start.
type dice struct{ at uint64 }

func (d *dice) roll(sides int) int {
	d.at += 0x9e3779b97f4a7c15
	x := d.at
	x = (x ^ x>>30) * 0xbf58476d1ce4e5b9
	x = (x ^ x>>27) * 0x94d049bb133111eb
	return int((x ^ x>>31) % uint64(sides))
}
