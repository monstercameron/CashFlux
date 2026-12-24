// SPDX-License-Identifier: MIT

package adminclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
)

// DoorServer asks the server through connection.Door so the admin area never
// holds or sees a raw credential.
type DoorServer struct {
	api  connection.API
	door connection.Door
}

var _ admin.Server = (*DoorServer)(nil)

// Through returns an admin.Server backed by connection.API and connection.Door.
func Through(api connection.API, door connection.Door) *DoorServer {
	return &DoorServer{api: api, door: door}
}

// Connection returns the current server address and a non-secret sign-in identity
// derived from connection.Door.Who.
func (s *DoorServer) Connection() admin.Connection {
	on, _ := s.present()
	return on
}

func (s *DoorServer) present() (admin.Connection, connection.Who) {
	if s == nil || s.api == nil || s.door == nil {
		return admin.Connection{}, connection.Who{}
	}
	st := s.api.Now()
	addr := strings.TrimRight(strings.TrimSpace(st.Server.Address), "/")
	if st.Kind == connection.NoServer || addr == "" {
		return admin.Connection{}, connection.Who{}
	}
	who := s.door.Who()
	if who == (connection.Who{}) || (st.Server.ID != "" && st.Server.ID != who.Server) {
		return admin.Connection{Address: addr}, connection.Who{}
	}
	digest := sha256.Sum256([]byte(who.Server + "\x00" + who.Account + "\x00" + who.SignIn))
	return admin.Connection{
		Address: addr,
		SignIn:  hex.EncodeToString(digest[:]),
	}, who
}

// Get fetches path through connection.Door for the connection on, failing with
// ErrChanged if the active sign-in changed or expired.
func (s *DoorServer) Get(ctx context.Context, on admin.Connection, path string) (int, []byte, error) {
	now, who := s.present()
	if now != on || who == (connection.Who{}) {
		return 0, nil, ErrChanged
	}
	answer, err := s.door.Send(ctx, who, connection.Request{Method: http.MethodGet, Path: path})
	if err != nil {
		switch {
		case errors.Is(err, connection.ErrChanged), errors.Is(err, connection.ErrExpired):
			return 0, nil, ErrChanged
		case errors.Is(err, connection.ErrPath):
			return 0, nil, ErrAddress
		default:
			return 0, nil, noAnswer(ctx)
		}
	}
	if answer.Body == nil {
		return answer.Status, nil, nil
	}
	defer func() { _ = answer.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(answer.Body, maxAnswer+1))
	switch {
	case err != nil:
		return 0, nil, noAnswer(ctx)
	case len(body) > maxAnswer:
		return 0, nil, ErrTooLong
	}
	return answer.Status, body, nil
}
