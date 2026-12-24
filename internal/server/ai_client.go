// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/monstercameron/CashFlux/internal/ai"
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

// errAIMoved tells the household why there is no answer, and who can do something about it.
func errAIMoved() error {
	slog.Warn("The AI service answered with a redirect, which is not followed. Check CASHFLUX_SERVER_OPENAI_BASE_URL.")
	return status.Error(codes.FailedPrecondition, "The AI service wants to be asked at another address, so nothing was sent there. Whoever looks after your server can check its address.")
}

// publicAddress is what the household reads as the address of the AI service: its host, and nothing for
// OpenAI, which package ai knows by name. The address of the configuration can hold more than that.
func publicAddress(address string) string {
	if ai.ServiceName(address) == ai.ServiceName("") {
		return ""
	}
	if at, err := url.Parse(address); err == nil && at.Hostname() != "" {
		return at.Hostname()
	}
	return "The AI service"
}

// errAIUnreached tells the household that the AI service did not answer. What went wrong names machines
// and ports, so it is for the log, without the address that a request adds to it.
func errAIUnreached(err error) error {
	var request *url.Error
	if errors.As(err, &request) {
		err = request.Err
	}
	slog.Warn("The AI service was not reached", "error", err)
	return status.Error(codes.Unavailable, "Your server couldn't reach the AI service. Please try again in a moment.")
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
