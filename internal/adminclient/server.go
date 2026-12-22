// SPDX-License-Identifier: MIT

// Package adminclient asks the server the app is connected to, for the admin area of the kernel.
package adminclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/monstercameron/CashFlux/internal/backendauth"
	"github.com/monstercameron/CashFlux/internal/kernel/admin"
)

// maxAnswer is the most of an answer that is read. The largest one, 200 users, takes far less.
const maxAnswer = 4 << 20

// The errors of Get. They say nothing of the address, the credential or what the network layer
// reported, because each of these can hold a secret.
var (
	ErrChanged  = errors.New("adminclient: the server or the sign-in has changed")
	ErrAddress  = errors.New("adminclient: the address of the server is not safe to send a credential to")
	ErrNoAnswer = errors.New("adminclient: the server did not answer")
	ErrTooLong  = errors.New("adminclient: the answer is too long")
)

// Doer sends a request. An *http.Client is one.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// Credential returns the address of the server the app is connected to and the credential of the
// present sign-in there. Either is empty when there is none.
type Credential func() (address, token string)

// Server asks the server of the app with the credential of the present sign-in.
type Server struct {
	doer       Doer
	credential Credential
}

var _ admin.Server = (*Server)(nil)

// New returns a Server that sends its requests with doer. credential is asked again every time.
func New(doer Doer, credential Credential) *Server {
	return &Server{doer: doer, credential: credential}
}

// Connection says where the server is and who is signed in. SignIn is a digest of the credential.
func (s *Server) Connection() admin.Connection {
	on, _ := s.present()
	return on
}

func (s *Server) present() (admin.Connection, string) {
	address, token := s.credential()
	token = strings.TrimSpace(token)
	on := admin.Connection{Address: strings.TrimRight(strings.TrimSpace(address), "/")}
	if token != "" {
		digest := sha256.Sum256([]byte(token))
		on.SignIn = hex.EncodeToString(digest[:])
	}
	return on, token
}

// Get asks for a path. It sends the credential only to the server it belongs to, and never over a
// connection that others can read.
func (s *Server) Get(ctx context.Context, on admin.Connection, path string) (int, []byte, error) {
	now, token := s.present()
	switch {
	case now != on || token == "":
		return 0, nil, ErrChanged
	case backendauth.ValidateServerEndpoint(on.Address) != nil:
		return 0, nil, ErrAddress
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, on.Address+path, nil)
	if err != nil {
		return 0, nil, ErrAddress
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := s.doer.Do(request)
	if err != nil {
		return 0, nil, noAnswer(ctx)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer+1))
	switch {
	case err != nil:
		return 0, nil, noAnswer(ctx)
	case len(body) > maxAnswer:
		return 0, nil, ErrTooLong
	}
	return response.StatusCode, body, nil
}

func noAnswer(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return ErrNoAnswer
}
