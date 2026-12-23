// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	// defaultAIUpstreamTimeout is how long the AI service may be silent, unless the configuration says
	// otherwise. A model that thinks first can take minutes to begin.
	defaultAIUpstreamTimeout = 3 * time.Minute
	// defaultAIAnswerTimeout is how long a whole answer may take, however lively it is.
	defaultAIAnswerTimeout = 15 * time.Minute
	// aiListTimeout is how long the list of models may take. Without it there is a list of our own.
	aiListTimeout = 45 * time.Second
)

// newAIClient returns what sends to the AI service. Requests go to the address of the configuration and
// nowhere else, so a redirect is an answer like any other and is not followed.
func newAIClient() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func isRedirect(code int) bool { return code >= 300 && code < 400 }

// errAIMoved tells the household why there is no answer, and who can do something about it.
func errAIMoved(code int) error {
	slog.Warn("The AI service answered with a redirect, which is not followed. Check CASHFLUX_SERVER_OPENAI_BASE_URL.", "status", code)
	return status.Error(codes.FailedPrecondition, "The AI service wants to be asked at another address, so nothing was sent there. Whoever looks after your server can check its address.")
}

// whileHeard returns a context that ends when nothing was heard for the time of silence, and in any case
// after the time for all of it. Each call of heard begins the wait anew, so that a long answer has the
// time it needs. end has to be called.
func whileHeard(ctx context.Context, silence, all time.Duration) (heardCtx context.Context, heard, end func()) {
	heardCtx, cancel := context.WithCancelCause(ctx)
	late := func() { cancel(context.DeadlineExceeded) }
	quiet, whole := time.AfterFunc(silence, late), time.AfterFunc(all, late)
	return heardCtx, func() { quiet.Reset(silence) }, func() { quiet.Stop(); whole.Stop(); cancel(nil) }
}

// tookTooLong reports whether one of the two times of whileHeard ended the context.
func tookTooLong(ctx context.Context) bool {
	return errors.Is(context.Cause(ctx), context.DeadlineExceeded)
}

var errAILate = status.Error(codes.DeadlineExceeded, "openai request timed out")

// heardBody calls heard whenever something of the body arrives.
type heardBody struct {
	io.ReadCloser
	heard func()
}

func (b heardBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.heard()
	}
	return n, err
}
