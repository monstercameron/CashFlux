// SPDX-License-Identifier: MIT

// Package serverlink speaks with a CashFlux server for internal/kernel/connection.
//
// It sends a credential only to the address that it is given with it. A redirect is never followed, by
// no request: it fails, and nothing is sent to the other address.
package serverlink

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/connection"
)

// maxAnswer is the most that is read of an answer to a question of this package. Send has no such limit.
const maxAnswer = 1 << 20

// The errors. They say nothing of the address or of what was sent, and what the network layer says is
// left out, because it can hold both.
var (
	ErrNoAnswer = errors.New("serverlink: the server did not answer")
	ErrRedirect = errors.New("serverlink: the server answered with another address, and that is not followed")
	ErrAnswer   = errors.New("serverlink: the server gave an answer that is no use")
	ErrUnsafe   = errors.New("serverlink: this address is not safe to send a credential to")
	// ErrCall: the request does not have the form that its method needs. Calls gives it that.
	ErrCall = errors.New("serverlink: not the form of this call")
)

// Caller makes a call of the RPC services of a server. The client of the services worker is one, and its
// errors are *rpcprotocol.Error when the server gave them.
type Caller interface {
	Invoke(ctx context.Context, endpoint, token, method string, request, response any) error
	// These two carry a file beside the JSON, one there and one back.
	InvokeWithBinaryRequest(ctx context.Context, endpoint, token, method string, request, response any, file []byte) error
	InvokeWithBinaryResponse(ctx context.Context, endpoint, token, method string, request, response any) ([]byte, error)
	// These two send the file in pieces.
	UploadBlob(ctx context.Context, endpoint, token, method string, header, response any, file []byte) error
	DownloadBlob(ctx context.Context, endpoint, token, method string, request any) ([]byte, error)
	// Stream opens a stream, which ends with ctx.
	Stream(ctx context.Context, endpoint, token, method string, request any) (Events, error)
}

// patience is how long a stream may take to say that the server refuses it.
const patience = 2 * time.Second

// Options are what a Link works with.
type Options struct {
	Caller Caller
	// Transport carries the HTTP requests. Nil is the one of net/http, which is fetch in a browser.
	Transport http.RoundTripper
	// Jar keeps the cookies where there is no browser to do it.
	Jar http.CookieJar
	// Page is where the app itself came from, such as "https://cashflux.example". Only a server at the
	// same address can keep a sign-in in a cookie.
	Page string
	// Cookie reads a cookie of Page, and returns nothing for one that the app may not read.
	Cookie func(name string) string
	Clock  func() time.Time
	// Device is what this device is called in the list of devices.
	Device string
}

// Link is the Backend of the sign-in area.
type Link struct {
	Options
	plain, cookies *http.Client
	patience       time.Duration

	mu   sync.Mutex
	last unanswered
}

var _ connection.Backend = (*Link)(nil)

// New returns a Link.
func New(options Options) *Link {
	if options.Cookie == nil {
		options.Cookie = func(string) string { return "" }
	}
	if options.Clock == nil {
		options.Clock = time.Now
	}
	stay := func(*http.Request, []*http.Request) error { return ErrRedirect }
	return &Link{
		Options: options, patience: patience,
		plain:   &http.Client{Transport: options.Transport, CheckRedirect: stay},
		cookies: &http.Client{Transport: options.Transport, CheckRedirect: stay, Jar: options.Jar},
	}
}

// question is one HTTP request.
type question struct {
	method, path, kind string
	body               []byte
	header             map[string]string
	short              connection.Secret
	// cookies is set when the cookies of Page go with it.
	cookies bool
}

// ask sends a question to a server and to nobody else.
func (l *Link) ask(ctx context.Context, server connection.Server, q question) (*http.Response, error) {
	if !safe(server) {
		return nil, ErrUnsafe
	}
	request, err := http.NewRequestWithContext(ctx, q.method, server.Address+q.path, bytes.NewReader(q.body))
	if err != nil || request.URL.Scheme+"://"+request.URL.Host != server.Address {
		return nil, ErrUnsafe
	}
	for name, value := range q.header {
		request.Header.Set(name, value)
	}
	if q.kind != "" {
		request.Header.Set("Content-Type", q.kind)
	}
	if !q.short.Empty() {
		request.Header.Set("Authorization", "Bearer "+q.short.Open())
	}
	stayHere(request, q.cookies)
	client := l.plain
	if q.cookies {
		client = l.cookies
	}
	response, err := client.Do(request)
	switch {
	case err == nil && response.StatusCode >= 300 && response.StatusCode < 400 && response.StatusCode != http.StatusNotModified:
		_ = response.Body.Close()
		return nil, ErrRedirect
	case err == nil:
		return response, nil
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case errors.Is(err, ErrRedirect):
		return nil, ErrRedirect
	}
	return nil, ErrNoAnswer
}

// safe reports whether nobody can read on the way what is sent to a server, or the person agreed to it.
func safe(server connection.Server) bool {
	u, err := url.Parse(server.Address)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	ip, err := netip.ParseAddr(u.Hostname())
	return u.Scheme == "http" && (server.Plain || u.Hostname() == "localhost" || err == nil && ip.Unmap().IsLoopback())
}

// fetch asks a question and reads the answer into out, which can be nil.
func (l *Link) fetch(ctx context.Context, server connection.Server, q question, out any) (http.Header, error) {
	response, err := l.ask(ctx, server, q)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	switch status := response.StatusCode; {
	case status == http.StatusUnauthorized:
		return nil, connection.ErrRefused
	case status < 200 || status > 299:
		return nil, statusError(status)
	case out == nil:
		return response.Header, nil
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case err != nil:
		return nil, ErrNoAnswer
	case json.Unmarshal(raw, out) != nil:
		return nil, ErrAnswer
	}
	return response.Header, nil
}

// statusError is an answer that says neither yes nor "refused".
type statusError int

func (e statusError) Error() string {
	return "serverlink: the server answered " + strings.ToLower(http.StatusText(int(e)))
}

// Is makes it an ErrAnswer.
func (statusError) Is(target error) bool { return target == ErrAnswer }

// Look asks who answers at an address.
func (l *Link) Look(ctx context.Context, address string) (connection.Server, error) {
	var says struct {
		ServerID          string   `json:"serverId"`
		APIVersion        string   `json:"apiVersion"`
		AuthMode          string   `json:"authMode"`
		AuthProviders     []string `json:"authProviders"`
		BillingEnabled    bool     `json:"billingEnabled"`
		CustomAuthEnabled bool     `json:"customAuthEnabled"`
		RegistrationOpen  bool     `json:"registrationOpen"`
	}
	// Nothing secret goes with this, so it may go anywhere.
	_, err := l.fetch(ctx, connection.Server{Address: address, Plain: true}, question{method: http.MethodGet, path: "/v1/version"}, &says)
	var status statusError
	switch {
	case errors.As(err, &status) && status < 500 && status != http.StatusTooManyRequests, err == ErrAnswer, err == connection.ErrRefused, err == nil && says.APIVersion == "":
		return connection.Server{}, connection.ErrNotServer
	case err != nil:
		return connection.Server{}, err
	}
	server := connection.Server{ID: says.ServerID, Address: address, Own: !says.BillingEnabled}
	if server.ID == "" {
		// One that is built into another site does not say its number. It is known by its address then.
		server.ID = "at " + address
	}
	if says.CustomAuthEnabled {
		server.Ways = append(server.Ways, connection.WithPassword, connection.WithRecovery, connection.WithDeviceCode)
	}
	if says.CustomAuthEnabled && says.RegistrationOpen {
		server.Ways = append(server.Ways, connection.WithNewAccount)
	}
	// At its own address such a server gives a cookie, and that works only with https.
	if l.Page != address || l.here(server) {
		for _, way := range []connection.WayKind{connection.WithGoogle, connection.WithGitHub} {
			if slices.Contains(says.AuthProviders, string(way)) {
				server.Ways = append(server.Ways, way)
			}
		}
	}
	if says.AuthMode == "token" {
		server.Ways = append(server.Ways, connection.WithAccessCode)
	}
	return server, nil
}

// me asks whom a short credential belongs to.
func (l *Link) me(ctx context.Context, server connection.Server, short connection.Secret) (connection.Account, connection.Subscription, error) {
	var says struct {
		UserID       string `json:"userId"`
		Subscription struct {
			Status           string `json:"status"`
			Plan             string `json:"plan"`
			CurrentPeriodEnd string `json:"currentPeriodEnd"`
			TrialEnd         string `json:"trialEnd"`
			Active           bool   `json:"active"`
		} `json:"subscription"`
	}
	if _, err := l.fetch(ctx, server, question{method: http.MethodGet, path: "/v1/me", short: short}, &says); err != nil {
		return connection.Account{}, connection.Subscription{}, err
	}
	if says.UserID == "" {
		return connection.Account{}, connection.Subscription{}, ErrAnswer
	}
	s := says.Subscription
	until, err := time.Parse(time.RFC3339, s.CurrentPeriodEnd)
	if err != nil {
		until, _ = time.Parse(time.RFC3339, s.TrialEnd)
	}
	return connection.Account{ID: says.UserID}, connection.Subscription{Status: s.Status, Plan: s.Plan, Until: until, Active: s.Active}, nil
}
