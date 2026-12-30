// SPDX-License-Identifier: MIT

package serverlink

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
)

const (
	// lasts is how long a server keeps a sign-in that is not renewed.
	lasts = 30 * 24 * time.Hour
	// endFor is how long a sign-in that failed half way may take to end again.
	endFor = 10 * time.Second
	// restFor is how long the questions may take that follow when the server has replaced a credential.
	restFor = 10 * time.Second

	markCookie = "cashflux_csrf"
	markHeader = "X-CashFlux-CSRF"
	jsonKind   = "application/json"
)

// lastSeen is when a device last renewed its sign-in, which then lasts for 30 days.
func lastSeen(ends string) time.Time {
	t, err := time.Parse(time.RFC3339, ends)
	if err != nil {
		return time.Time{}
	}
	return t.Add(-lasts)
}

// SignIn signs in. When something fails after the server has made a sign-in, that one is ended again.
func (l *Link) SignIn(ctx context.Context, server connection.Server, way connection.Way) (connection.Grant, error) {
	way.Name, way.Code = strings.TrimSpace(way.Name), strings.TrimSpace(way.Code)
	name, code := way.Name, way.Code
	var pair backendrpc.TokenPairResponse
	var err error
	call := func(method string, in any) { err = l.call(ctx, server, connection.Secret{}, method, in, &pair) }
	switch way.Kind {
	case connection.WithAccessCode:
		return l.typed(ctx, server, connection.NewSecret(code))
	case connection.WithGoogle, connection.WithGitHub:
		return l.visit(ctx, server, way)
	case connection.WithPassword:
		pair, err = l.once(ctx, server, way, backendrpc.MethodAuthLogin, func(key string) any {
			return backendrpc.LoginRequest{Username: name, Password: way.Password, DeviceLabel: l.Device, IdempotencyKey: key}
		})
	case connection.WithNewAccount:
		call(backendrpc.MethodAuthRegister, backendrpc.RegisterRequest{Username: name, Password: way.Password, DeviceLabel: l.Device})
	case connection.WithRecovery:
		pair, err = l.once(ctx, server, way, backendrpc.MethodAuthResetPassword, func(key string) any {
			return backendrpc.ResetPasswordRequest{Username: name, RecoveryCode: code, NewPassword: way.Password, DeviceLabel: l.Device, IdempotencyKey: key}
		})
	case connection.WithDeviceCode:
		name = ""
		call(backendrpc.MethodAuthRedeemPairingCode, backendrpc.RedeemPairingCodeRequest{PairingCode: code, DeviceLabel: l.Device})
	default:
		return connection.Grant{}, ErrAnswer
	}
	if err != nil {
		return connection.Grant{}, err
	}
	grant, err := l.enter(ctx, server, pair)
	if err != nil {
		return grant, err
	}
	grant.Account.Name = name
	return grant, nil
}

// unanswered is a sign-in that no answer came to. The server knows it by its key.
type unanswered struct {
	about [sha256.Size]byte
	key   string
}

// once asks for a sign-in with a password. The same one asked again after no answer has the same key, so that the
// server gives what it gave the first time: this device is not in its list twice, and a recovery code that counts
// only once is no wrong one now.
func (l *Link) once(ctx context.Context, server connection.Server, way connection.Way, method string, in func(key string) any) (pair backendrpc.TokenPairResponse, err error) {
	about := sha256.Sum256([]byte(strings.Join([]string{server.ID, method, way.Name, way.Code, way.Password}, "\x00")))
	l.mu.Lock()
	again := l.last.about == about
	if !again {
		l.last = unanswered{about: about, key: rand.Text()}
	}
	key := l.last.key
	l.mu.Unlock()
	err = l.call(ctx, server, connection.Secret{}, method, in(key), &pair)
	if again && errors.Is(err, connection.ErrRefused) { // perhaps it only forgot what the key stands for
		err = l.call(ctx, server, connection.Secret{}, method, in(""), &pair)
	}
	if err == nil || ctx.Err() == nil && !errors.Is(err, ErrNoAnswer) {
		l.mu.Lock()
		l.last = unanswered{}
		l.mu.Unlock()
	}
	return pair, err
}

// enter keeps what the server gave and asks for whom it is. Beside an error there is only a recovery code.
func (l *Link) enter(ctx context.Context, server connection.Server, pair backendrpc.TokenPairResponse) (connection.Grant, error) {
	failed := connection.Grant{RecoveryCode: connection.NewSecret(pair.RecoveryCode)}
	grant, err := l.keep(ctx, server, pair)
	if err != nil {
		return failed, err
	}
	grant.Account, grant.Subscription, err = l.me(ctx, server, grant.Short)
	if err != nil {
		l.end(ctx, connection.Record{Server: server, Credential: grant.Credential, Secret: grant.Secret}, grant.Short)
		return failed, noRefusal(err)
	}
	return grant, nil
}

// typed signs in with the code of an own server, which goes with each request as it is.
func (l *Link) typed(ctx context.Context, server connection.Server, code connection.Secret) (connection.Grant, error) {
	if code.Empty() || strings.ContainsFunc(code.Open(), func(r rune) bool { return r <= ' ' || r > '~' }) {
		return connection.Grant{}, connection.ErrRefused
	}
	account, subscription, err := l.me(ctx, server, code)
	if err != nil {
		return connection.Grant{}, err
	}
	return connection.Grant{Account: account, Subscription: subscription, Credential: connection.Typed, Secret: code, Short: code}, nil
}

// keep makes a Grant of what the server gave. At the address of the page the browser keeps the long
// credential, where no script can read it.
func (l *Link) keep(ctx context.Context, server connection.Server, pair backendrpc.TokenPairResponse) (connection.Grant, error) {
	if pair.AccessToken == "" || pair.RefreshToken == "" {
		return connection.Grant{}, ErrAnswer
	}
	grant := connection.Grant{
		Credential: connection.Saved, Secret: connection.NewSecret(pair.RefreshToken),
		Short: connection.NewSecret(pair.AccessToken), Ends: l.after(pair.ExpiresInSeconds),
		Device: pair.DeviceID, RecoveryCode: connection.NewSecret(pair.RecoveryCode),
	}
	if !l.here(server) {
		return grant, nil
	}
	mark, err := l.newMark(ctx, server, grant.Short)
	if err != nil {
		return grant, nil // a server that is built into another site has no cookies to give
	}
	var says session
	body, _ := json.Marshal(map[string]string{"refreshToken": pair.RefreshToken})
	_, err = l.fetch(ctx, server, question{method: http.MethodPost, path: "/v1/auth/session/cookie", kind: jsonKind, body: body, header: map[string]string{markHeader: mark}, short: grant.Short, cookies: true}, &says)
	if err == nil && says.AccessToken == "" {
		err = ErrAnswer
	}
	if err != nil {
		l.end(ctx, connection.Record{Server: server, Credential: connection.Saved, Secret: grant.Secret}, grant.Short)
		return connection.Grant{}, noRefusal(err)
	}
	grant.Credential, grant.Secret = connection.Cookie, connection.Secret{}
	grant.Short, grant.Ends = connection.NewSecret(says.AccessToken), l.after(says.ExpiresIn)
	return grant, nil
}

// session is what the server answers when the long credential is in a cookie.
type session struct {
	AccessToken string `json:"accessToken"`
	ExpiresIn   int64  `json:"expiresIn"`
	UserID      string `json:"userId"`
}

// here reports whether the app itself comes from this server.
func (l *Link) here(server connection.Server) bool {
	return l.Page == server.Address && strings.HasPrefix(l.Page, "https://")
}

func (l *Link) after(seconds int64) time.Time {
	return l.Clock().Add(time.Duration(seconds) * time.Second)
}

// newMark asks for the mark that the server wants with each request that uses its cookie.
func (l *Link) newMark(ctx context.Context, server connection.Server, short connection.Secret) (string, error) {
	header, err := l.fetch(ctx, server, question{method: http.MethodPost, path: "/v1/auth/session/csrf", short: short, cookies: true}, nil)
	if err != nil {
		return "", err
	}
	if header.Get(markHeader) == "" {
		return "", ErrAnswer
	}
	return header.Get(markHeader), nil
}

// noRefusal: a credential that the server has just given is not refused, whatever it answers.
func noRefusal(err error) error {
	if errors.Is(err, connection.ErrRefused) {
		return ErrAnswer
	}
	return err
}

// end ends a sign-in that nobody will have, also when nobody waits any more.
func (l *Link) end(ctx context.Context, record connection.Record, short connection.Secret) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), endFor)
	defer cancel()
	_ = l.End(ctx, record, short)
}

// Renew exchanges a credential for a new Grant.
func (l *Link) Renew(ctx context.Context, record connection.Record) (connection.Grant, error) {
	server := record.Server
	grant := connection.Grant{Credential: record.Credential, Account: record.Account, Device: record.Device}
	switch record.Credential {
	case connection.Typed:
		return l.typed(ctx, server, record.Secret)
	case connection.Cookie:
		mark := l.Cookie(markCookie)
		if !l.here(server) || mark == "" {
			return connection.Grant{}, connection.ErrRefused // the browser has deleted its cookies
		}
		var says session
		_, err := l.fetch(ctx, server, question{method: http.MethodPost, path: "/v1/auth/refresh", header: map[string]string{markHeader: mark}, cookies: true}, &says)
		if err != nil {
			return connection.Grant{}, err
		}
		if says.AccessToken == "" || says.UserID == "" {
			return connection.Grant{}, ErrAnswer
		}
		grant.Short, grant.Ends = connection.NewSecret(says.AccessToken), l.after(says.ExpiresIn)
		grant.Account = connection.Account{ID: says.UserID}
	default:
		if record.Secret.Empty() {
			return connection.Grant{}, connection.ErrRefused
		}
		var pair backendrpc.TokenPairResponse
		err := l.call(ctx, server, connection.Secret{}, backendrpc.MethodAuthRefreshToken, backendrpc.RefreshTokenRequest{RefreshToken: record.Secret.Open()}, &pair)
		if err != nil {
			return connection.Grant{}, err
		}
		if pair.AccessToken == "" || pair.RefreshToken == "" {
			return connection.Grant{}, ErrAnswer
		}
		grant.Secret, grant.Short, grant.Ends = connection.NewSecret(pair.RefreshToken), connection.NewSecret(pair.AccessToken), l.after(pair.ExpiresInSeconds)
	}
	return grant, nil
}

// Subscription asks what the server says about the subscription of a sign-in.
func (l *Link) Subscription(ctx context.Context, server connection.Server, short connection.Secret) (connection.Subscription, error) {
	_, subscription, err := l.me(ctx, server, short)
	return subscription, err
}

// errNoMark: without its mark the server does not take its cookie, not even to end the sign-in.
var errNoMark = errors.New("serverlink: the browser has deleted the mark of the sign-in")

// End tells the server that a sign-in is over.
func (l *Link) End(ctx context.Context, record connection.Record, short connection.Secret) error {
	switch record.Credential {
	case connection.Typed:
		return nil // the server knows only its code
	case connection.Cookie:
		mark := l.Cookie(markCookie)
		if mark == "" && !short.Empty() {
			mark, _ = l.newMark(ctx, record.Server, short)
		}
		if !l.here(record.Server) || mark == "" {
			return errNoMark
		}
		_, err := l.fetch(ctx, record.Server, question{method: http.MethodPost, path: "/v1/auth/refresh/logout", header: map[string]string{markHeader: mark}, cookies: true}, nil)
		return err
	}
	if record.Secret.Empty() {
		return connection.ErrRefused
	}
	var says backendrpc.LogoutResponse
	return l.call(ctx, record.Server, connection.Secret{}, backendrpc.MethodAuthLogout, backendrpc.LogoutRequest{RefreshToken: record.Secret.Open()}, &says)
}

// SetPassword gives the account a password, or another one.
func (l *Link) SetPassword(ctx context.Context, record connection.Record, short connection.Secret, draft connection.PasswordDraft) (connection.Grant, error) {
	var says backendrpc.SetPasswordResponse
	err := l.call(ctx, record.Server, short, backendrpc.MethodAuthSetPassword, backendrpc.SetPasswordRequest{Username: draft.Name, Password: draft.New, CurrentPassword: draft.Old}, &says)
	switch {
	case errors.Is(err, connection.ErrRefused):
		// The server says the same for a wrong old password and for a credential that ran out.
		if _, _, err := l.me(ctx, record.Server, short); err != nil {
			return connection.Grant{}, err
		}
		return connection.Grant{}, connection.ErrOld
	case err == codeError("InvalidArgument") && draft.Old == "":
		return connection.Grant{}, connection.ErrOld // the account has a password already
	case err != nil:
		return connection.Grant{}, err
	}
	// The password is changed, so there is no error from here on, and nobody has to wait for the rest.
	ctx, enough := context.WithTimeout(context.WithoutCancel(ctx), restFor)
	defer enough()
	changed := connection.Grant{RecoveryCode: connection.NewSecret(says.RecoveryCode)}
	grant, err := l.keep(ctx, record.Server, backendrpc.TokenPairResponse{AccessToken: says.AccessToken, RefreshToken: says.RefreshToken, ExpiresInSeconds: says.ExpiresInSeconds, DeviceID: says.DeviceID, RecoveryCode: says.RecoveryCode})
	if err != nil {
		return changed, nil
	}
	grant.Account = record.Account
	if _, subscription, err := l.me(ctx, record.Server, grant.Short); err == nil {
		grant.Subscription = subscription
	}
	return grant, nil
}
