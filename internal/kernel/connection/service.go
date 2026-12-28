// SPDX-License-Identifier: MIT

package connection

import (
	"context"
	"errors"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

const (
	// early is how long before its end a short credential is renewed.
	early = 3 * time.Minute
	// renewFor is how long a renewal can go on. It is much longer than anybody waits, because the server may have
	// replaced the credential already, and short enough that a lost question is soon asked again.
	renewFor = time.Minute
	// restFor is how long a renewal waits for the subscription, which can also be missing.
	restFor = 10 * time.Second
	// tellFor is how long signing out waits for the server.
	tellFor = 15 * time.Second
	// lookFor is how long an address has to say what server is there.
	lookFor = 15 * time.Second
	// leastPassword is the least number of characters of a new password.
	leastPassword = 12
	// longestPassword is the most bytes of a password that a server looks at. It takes no longer one, because whatever
	// follows would count for nothing.
	longestPassword = 72
	// longestName is the most bytes of a name that a server takes.
	longestName = 128
)

// Tab is the area as the app itself holds it, once in each tab. Pages get only its API, and other areas
// only its Door.
type Tab interface {
	API
	Door
	// Start reads the record, and tells servers of sign-ins that ended without them. It renews nothing.
	Start(ctx context.Context) error
	// Heard is for the news of another tab that the record changed.
	Heard(ctx context.Context) error
}

// renewal tracks an in-flight renewal in this tab so concurrent callers for the
// same session share one Backend.Renew call instead of racing a rotating token.
type renewal struct {
	who  Who
	used Secret
	done chan struct{}
	stop context.CancelFunc
	err  error
}

type service struct {
	ports Ports

	mu       sync.Mutex
	state    State
	rec      Record
	short    Secret
	ends     time.Time
	inflight *renewal
	// recovery is a new code that the person has not saved yet.
	recovery Recovery
	// waiting is the last sign-in or new password that a person asked for.
	waiting *attempt
	// over is closed when the sign-in of this tab ends.
	over context.Context
	end  context.CancelFunc
}

// New returns what pages use.
func New(ports Ports) API { return NewTab(ports) }

// NewTab returns the area. Without a Keeper and a Backend there is no server, and nothing can be signed
// in to. Start reads the record.
func NewTab(ports Ports) Tab {
	if ports.Tell == nil {
		ports.Tell = func() {}
	}
	if ports.Changed == nil {
		ports.Changed = func(State) {}
	}
	s := &service{ports: ports}
	s.over, s.end = context.WithCancel(context.Background())
	if !s.has() {
		s.state.Kind = NoServer
	}
	return s
}

func (s *service) has() bool { return s.ports.Keeper != nil && s.ports.Backend != nil }

var errNoServer = errors.New("connection: this app has no server")

func (s *service) Start(ctx context.Context) error {
	if !s.has() {
		return nil
	}
	rec, err := s.ports.Keeper.Read(ctx)
	if err != nil {
		return err
	}
	s.adopt(rec)
	return s.tellEnded(ctx)
}

func (s *service) Heard(ctx context.Context) error {
	if !s.has() {
		return nil
	}
	rec, err := s.ports.Keeper.Read(ctx)
	if err != nil {
		return err
	}
	s.adopt(rec)
	return nil
}

// Now is where the sign-in stands.
func (s *service) Now() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.copy()
}

func (st State) copy() State {
	st.Server.Ways = slices.Clone(st.Server.Ways)
	return st
}

// Who names the sign-in, and is zero while there is none to use.
func (s *service) Who() Who {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.who()
}

// who needs mu.
func (s *service) who() Who {
	if s.state.Kind != SignedIn && s.state.Kind != Unreachable {
		return Who{}
	}
	return Who{Server: s.rec.Server.ID, Account: s.rec.Account.ID, SignIn: s.rec.SignIn}
}

// adopt takes over the record as another tab or an earlier start left it. One that this tab knows is no
// news: this tab may have a newer credential, which could not be saved yet.
func (s *service) adopt(rec Record) {
	s.mu.Lock()
	known := s.state.Kind != "" && rec.N <= s.rec.N
	s.mu.Unlock()
	if !known {
		s.takeOver(rec)
	}
}

// takeOver makes rec what this tab goes by, whatever it was before.
func (s *service) takeOver(rec Record) {
	s.change(func() {
		same := rec.SignIn == s.rec.SignIn && rec.SignIn != ""
		s.rec = rec
		s.state.Server, s.state.Account, s.state.Typed = rec.Server, rec.Account, rec.Credential == Typed
		switch {
		case rec.SignIn == "":
			s.leave(SignedOut)
		case rec.Refused:
			s.leave(Expired)
		case !same:
			s.leave(SignedIn)
			s.state.Account = rec.Account
		case s.state.Kind != Unreachable:
			s.state.Kind = SignedIn
		}
	})
}

// change runs f with mu, and tells whoever listens when the state is another one.
func (s *service) change(f func()) {
	s.mu.Lock()
	before := s.state.copy()
	f()
	s.state.Recovery = s.recovery != Recovery{}
	after := s.state.copy()
	s.mu.Unlock()
	if !equal(before, after) {
		s.ports.Changed(after)
	}
}

func equal(a, b State) bool {
	ways := slices.Equal(a.Server.Ways, b.Server.Ways)
	return ways && a.Kind == b.Kind && a.Account == b.Account && a.Subscription == b.Subscription && a.Typed == b.Typed && a.Recovery == b.Recovery &&
		a.Checked.Equal(b.Checked) && a.Server.ID == b.Server.ID && a.Server.Address == b.Server.Address && a.Server.Own == b.Server.Own && a.Server.Plain == b.Server.Plain
}

// leave ends what this tab does with its sign-in: requests on their way stop, and the short credential
// goes. It needs mu.
func (s *service) leave(kind Kind) {
	s.end()
	s.over, s.end = context.WithCancel(context.Background())
	s.short, s.ends = Secret{}, time.Time{}
	s.state.Kind, s.state.Subscription, s.state.Checked = kind, Subscription{}, time.Time{}
	if kind == SignedOut {
		s.state.Account, s.state.Typed = Account{}, false
		if s.rec.Server.ID == "" {
			s.state.Kind = NoServer
		}
	}
}

// enter takes over what the server gave for the record. It needs mu.
func (s *service) enter(rec Record, grant Grant) {
	if rec.SignIn != s.rec.SignIn || s.state.Kind == Expired {
		s.leave(SignedIn)
	}
	s.rec, s.short, s.ends = rec, grant.Short, grant.Ends
	s.state = State{Kind: SignedIn, Server: rec.Server, Account: rec.Account, Subscription: grant.Subscription, Typed: rec.Credential == Typed, Checked: s.ports.Clock()}
}

func refuse(field, code string) error {
	var p kernel.Problems
	p.Add(field, code)
	return p.Err()
}

// Find looks for a server. A sign-in that still waits for one is given up.
func (s *service) Find(ctx context.Context, address string, plain bool) (Server, error) {
	s.giveUp()
	address, isPlain, ok := cleanAddress(address)
	switch {
	case !s.has():
		return Server{}, errNoServer
	case !ok:
		return Server{}, refuse("address", ProblemAddress)
	case isPlain && !plain:
		return Server{}, refuse("address", ProblemPlain)
	}
	server, err := s.look(ctx, address)
	if err != nil {
		return Server{}, err
	}
	server.Plain = isPlain
	return server, nil
}

func (s *service) look(ctx context.Context, address string) (Server, error) {
	waits, stop := context.WithTimeout(ctx, lookFor)
	defer stop()
	server, err := s.ports.Backend.Look(waits, address)
	switch {
	case ctx.Err() != nil:
		return Server{}, ctx.Err()
	case errors.Is(err, ErrNotServer), err == nil && server.ID == "":
		return Server{}, refuse("address", ProblemNotServer)
	case err != nil:
		return Server{}, refuse("address", ProblemUnreachable)
	}
	server.Address = address
	return server, nil
}

// cleanAddress returns an address without a slash at the end, and whether what is sent there is not
// encrypted and leaves this computer. An address with a name and password, a path, a query or a
// fragment is none. Without http or https it is taken as https.
func cleanAddress(address string) (clean string, plain, ok bool) {
	address = strings.TrimSpace(address)
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.HasSuffix(address, "#") || strings.Trim(u.Path, "/") != "" {
		return "", false, false
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", false, false
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), u.Scheme == "http" && !thisComputer(u.Hostname()), true
}

func thisComputer(host string) bool {
	host = strings.ToLower(host)
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || err == nil && ip.Unmap().IsLoopback()
}
