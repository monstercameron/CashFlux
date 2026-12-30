// SPDX-License-Identifier: MIT

package admin

import (
	"context"
	"net/url"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// keepFor is how long an answer of the server counts without asking again.
const keepFor = 30 * time.Second

// askAgain is how long to wait after a try before it is worth asking who may look once more.
const askAgain = 5 * time.Minute

// patience is how long the server may take for one answer. After that it does not answer.
const patience = 15 * time.Second

// Server reaches the server the app is connected to.
type Server interface {
	// Connection says where the server is and who is signed in to it now.
	Connection() Connection
	// Get asks the server on that connection for a path below its address, such as
	// "/v1/admin/overview", with the credential of its sign-in. It returns the HTTP status and what the
	// server said, whatever the status. An error means that there was no answer, and it is one too when
	// the connection is not the present one any more.
	Get(ctx context.Context, on Connection, path string) (status int, body []byte, err error)
}

// Connection is a server and a sign-in.
type Connection struct {
	// Address is where the server is, such as "https://money.example.com", without a slash at the end.
	// It is empty when the app has no server.
	Address string
	// SignIn tells one sign-in from another and is empty when nobody is signed in. It is never the
	// credential itself, because this area has no use for that.
	SignIn string
}

type service struct {
	k      *kernel.Kernel
	server Server

	mu sync.Mutex
	// on is the connection that kept, known and tried are about.
	on   Connection
	kept map[string]answer
	// known is what the last answer said about who may look, and tried is when the server was last asked.
	known Access
	tried time.Time
	// forgotten counts how often everything was dropped, so that an answer that was asked for before
	// is not kept after it.
	forgotten int
}

// answer is what the server said to one question, and when. The body is only read.
type answer struct {
	status int
	body   []byte
	at     time.Time
}

var _ API = (*service)(nil)

// New returns the admin area. server may be nil, which is an app without one.
func New(k *kernel.Kernel, server Server) API { return &service{k: k, server: server} }

func (s *service) Forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drop()
}

// drop needs mu.
func (s *service) drop() {
	s.kept = nil
	s.forgotten++
}

// connected returns the connection, and why there is nothing to ask when there is no usable one.
func (s *service) connected() (Connection, Access) {
	if s.server == nil {
		return Connection{}, NoServer
	}
	on := s.server.Connection()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.on != on {
		s.on, s.known, s.tried = on, "", time.Time{}
		s.drop()
	}
	switch {
	case on.Address == "":
		return on, NoServer
	case on.SignIn == "":
		return on, SignedOut
	}
	return on, Granted
}

func (s *service) Access() (now Access, ask bool) {
	on, usable := s.connected()
	if usable != Granted {
		return usable, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.on != on || s.known != "" {
		return s.known, false
	}
	age := s.k.Now().Sub(s.tried)
	return "", age < 0 || age >= askAgain
}

// learn notes what an answer said about who may look. An error says nothing about it.
func (s *service) learn(on Connection, access Access) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.on == on && access != "" {
		s.known = access
	}
}

// ask returns what the server says to one question, from memory while that is fresh. Only a success is
// kept. ok is false when the connection is not the present one any more: the answer is then about
// somebody else's server or sign-in, and nobody gets to see it.
func (s *service) ask(ctx context.Context, on Connection, path string) (said answer, ok bool, err error) {
	now := s.k.Now()
	s.mu.Lock()
	if s.on != on {
		s.mu.Unlock()
		return answer{}, false, nil
	}
	for asked, old := range s.kept {
		if age := now.Sub(old.at); age < 0 || age >= keepFor {
			delete(s.kept, asked)
		}
	}
	old, fresh := s.kept[path]
	round := s.forgotten
	if !fresh {
		s.tried = now
	}
	s.mu.Unlock()
	if fresh {
		return old, true, nil
	}
	waits, stop := context.WithTimeout(ctx, patience)
	defer stop()
	status, body, err := s.server.Get(waits, on, path)
	if ctx.Err() != nil {
		return answer{}, true, ctx.Err()
	}
	if s.server.Connection() != on {
		return answer{}, false, nil
	}
	if err != nil {
		return answer{}, true, problem(ProblemUnreachable)
	}
	said = answer{status, body, s.k.Now()}
	s.mu.Lock()
	defer s.mu.Unlock()
	if said.succeeded() && s.forgotten == round && s.on == on {
		if s.kept == nil {
			s.kept = make(map[string]answer)
		}
		s.kept[path] = said
	}
	return said, true, nil
}

func (a answer) succeeded() bool { return a.status >= 200 && a.status < 300 }

// The HTTP statuses that say whether somebody may look.
const (
	statusSignedOut = 401
	statusRefused   = 403
	statusNoSuch    = 404
)

// access says what an answer means for whoever asked. Whoever is not let in loses what was kept too.
func (s *service) access(said answer) (Access, error) {
	switch {
	case said.succeeded():
		return Granted, nil
	case said.status == statusSignedOut:
		s.Forget()
		return SignedOut, nil
	case said.status == statusRefused:
		s.Forget()
		return Refused, nil
	}
	return "", problem(ProblemFailed, said.status)
}

func problem(code string, args ...any) error {
	return &kernel.InvalidError{Problems: []kernel.Problem{{Code: code, Args: args}}}
}

// console returns the address of the server's console, without anything secret the address may hold,
// or nothing when it is not a web address.
func console(address string) string {
	at, err := url.Parse(address)
	if err != nil || at.Host == "" || at.Scheme != "https" && at.Scheme != "http" {
		return ""
	}
	at.User, at.RawQuery, at.Fragment = nil, "", ""
	return at.JoinPath("console/").String()
}
