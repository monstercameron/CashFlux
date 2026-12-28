// SPDX-License-Identifier: MIT

package serverlink

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
)

// visitFor is how long somebody may take in the window of Google or GitHub.
const visitFor = 5 * time.Minute

// visit signs in with Google or GitHub. The server sends the window there and gets the answer. It sends
// the window back with a code, which it exchanges only for the proof that is kept here, or at the
// address of the page with a cookie and no code.
func (l *Link) visit(ctx context.Context, server connection.Server, way connection.Way) (connection.Grant, error) {
	window := way.Window()
	switch {
	case !safe(server):
		return connection.Grant{}, ErrUnsafe
	case window == nil:
		return connection.Grant{}, ErrAnswer
	}
	proof := make([]byte, 32)
	_, _ = rand.Read(proof) // it never fails
	verifier, back := base64.RawURLEncoding.EncodeToString(proof), window.Back()
	query := url.Values{"returnTo": {back}}
	if !l.here(server) {
		hash := sha256.Sum256([]byte(verifier))
		query.Set("code_challenge", base64.RawURLEncoding.EncodeToString(hash[:]))
		query.Set("code_challenge_method", "S256")
	}
	waits, cancel := context.WithTimeout(ctx, visitFor)
	defer cancel()
	code, err := window.Visit(waits, server.Address+"/v1/auth/"+string(way.Kind)+"?"+query.Encode())
	switch {
	case err != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded):
		return connection.Grant{}, connection.ErrLate
	case err != nil:
		return connection.Grant{}, err
	case l.here(server):
		return l.fromCookie(ctx, server)
	case code == "":
		return connection.Grant{}, ErrAnswer
	}
	var says struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
		ExpiresIn    int64  `json:"expiresIn"`
		DeviceID     string `json:"deviceId"`
	}
	body, _ := json.Marshal(map[string]string{"code": code, "codeVerifier": verifier, "returnTo": back})
	if _, err := l.fetch(ctx, server, question{method: http.MethodPost, path: "/v1/auth/session/code", kind: jsonKind, body: body}, &says); err != nil {
		return connection.Grant{}, noRefusal(err)
	}
	return l.enter(ctx, server, backendrpc.TokenPairResponse{AccessToken: says.AccessToken, RefreshToken: says.RefreshToken, ExpiresInSeconds: says.ExpiresIn, DeviceID: says.DeviceID})
}

// fromCookie takes over the sign-in that the server has just put into a cookie.
func (l *Link) fromCookie(ctx context.Context, server connection.Server) (connection.Grant, error) {
	record := connection.Record{Server: server, Credential: connection.Cookie}
	grant, err := l.Renew(ctx, record)
	if err != nil {
		l.end(ctx, record, connection.Secret{})
		return connection.Grant{}, noRefusal(err)
	}
	rest, enough := context.WithTimeout(ctx, restFor)
	defer enough()
	grant.Subscription, _ = l.Subscription(rest, server, grant.Short)
	return grant, nil
}
