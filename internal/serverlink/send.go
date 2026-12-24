// SPDX-License-Identifier: MIT

package serverlink

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
)

// calls is how the path of a call of the RPC services starts.
const calls = "/cashflux."

// statusOf says in HTTP what a code of a call means. Any other code means that there was no answer.
var statusOf = map[string]int{
	"InvalidArgument": http.StatusBadRequest, "OutOfRange": http.StatusBadRequest, "FailedPrecondition": http.StatusPreconditionFailed,
	"Unauthenticated": http.StatusUnauthorized, "PermissionDenied": http.StatusForbidden, "NotFound": http.StatusNotFound,
	"AlreadyExists": http.StatusConflict, "Aborted": http.StatusConflict, "ResourceExhausted": http.StatusTooManyRequests,
	"Unimplemented": http.StatusNotImplemented, "Internal": http.StatusInternalServerError, "DataLoss": http.StatusInternalServerError,
}

// Send sends a request. The answer to a call of the RPC services has what the server returned, or a
// rpcprotocol.Error in JSON with one of the statuses from 400. Calls reads both.
func (l *Link) Send(ctx context.Context, server connection.Server, short connection.Secret, request connection.Request) (connection.Answer, error) {
	if strings.HasPrefix(request.Path, calls) {
		return l.sendCall(ctx, server, short, request)
	}
	response, err := l.ask(ctx, server, question{method: request.Method, path: request.Path, kind: request.Type, body: request.Body, header: request.Header, short: short})
	if err != nil {
		return connection.Answer{}, err
	}
	header := make(map[string]string, len(response.Header))
	for name := range response.Header {
		header[name] = response.Header.Get(name)
	}
	return connection.Answer{Status: response.StatusCode, Header: header, Body: newBody(ctx, response.Body)}, nil
}

func (l *Link) sendCall(ctx context.Context, server connection.Server, short connection.Secret, request connection.Request) (connection.Answer, error) {
	switch {
	case !safe(server) || short.Empty():
		return connection.Answer{}, ErrUnsafe
	case l.Caller == nil:
		return connection.Answer{}, ErrNoAnswer
	}
	if server.Plain {
		ctx = withPlainConsent(ctx)
	}
	answer, err := l.carry(ctx, howCarried[request.Path], server.Address, short.Open(), request)
	var said *rpcprotocol.Error
	switch {
	case err == nil || err == ErrCall:
		return answer, err
	case ctx.Err() != nil:
		return connection.Answer{}, ctx.Err()
	case !errors.As(err, &said) || statusOf[said.Code] == 0:
		return connection.Answer{}, understood(err)
	}
	out, err := json.Marshal(said)
	if err != nil {
		return connection.Answer{}, ErrAnswer
	}
	return answered(statusOf[said.Code], jsonKind, io.NopCloser(bytes.NewReader(out))), nil
}

// body is an answer that stops when ctx does. In a browser net/http looks at ctx only until the answer
// begins, and a body that was cut off there ends as if it were complete.
type body struct {
	io.ReadCloser
	ctx  context.Context
	stop func() bool
}

func newBody(ctx context.Context, from io.ReadCloser) *body {
	return &body{from, ctx, context.AfterFunc(ctx, func() { _ = from.Close() })}
}

func (b *body) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if over := b.ctx.Err(); over != nil {
		return 0, over
	}
	if err != nil && err != io.EOF {
		err = ErrNoAnswer
	}
	return n, err
}

func (b *body) Close() error {
	b.stop()
	return b.ReadCloser.Close()
}
