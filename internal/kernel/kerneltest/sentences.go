// SPDX-License-Identifier: MIT

package kerneltest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
)

// Sentences returns what a person reads about each problem of a refusal, in English, and fails the test when one of
// them is nothing to read. Other errors have no problems. What a command of a Fixture refuses is read without being
// asked; this is for what an area refuses before it runs one, and for tests that compare the words.
func Sentences(tb testing.TB, err error) []string {
	tb.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		return nil
	}
	out := make([]string, len(invalid.Problems))
	for i, problem := range invalid.Problems {
		one := &kernel.InvalidError{Problems: []kernel.Problem{problem}}
		out[i] = kernelcopy.Problem(one, kerneltext.Say)
		complain(tb, problem.Code, out[i], problem.Args)
	}
	return out
}

// complain fails the test when nobody could read what is said for code with args.
func complain(tb testing.TB, code, said string, args []any) {
	tb.Helper()
	if why := unreadable(code, said, args); why != "" {
		tb.Errorf("%s says %q: %s", code, said, why)
	}
}

// aVerb is a place of a text that got no value.
var aVerb = regexp.MustCompile(`%(\[\d\])?(\.\d)?[a-z]`)

// aCode is a key of a text, such as "budgets.problem.name", that somebody forgot to turn into words.
var aCode = regexp.MustCompile(`^[a-z]+\.[a-z]+\.[A-Za-z.]+$`)

// unreadable says why nobody could read a sentence, or "".
func unreadable(code, said string, args []any) string {
	switch {
	case strings.HasPrefix(code, "test."):
		return "" // a test of the kernel has made it up
	case said == code || strings.HasPrefix(said, code+"%!"):
		return "the code has no words"
	case strings.Contains(said, "%!"):
		return "the values do not fit the text"
	case aVerb.MatchString(said):
		return "a value is missing"
	}
	for _, arg := range args {
		if day, ok := arg.(time.Time); ok && day.IsZero() {
			return "a day in it is empty"
		}
		switch word := strings.TrimSpace(fmt.Sprint(arg)); {
		case word == "":
			return "a value in it is empty"
		case aCode.MatchString(word) && strings.Contains(said, word):
			return "a value in it is a code"
		}
	}
	return ""
}

// reader reads every refusal and every notice of the commands of a test, so that each test of a refusal is one of
// its words too, also when it only compares codes.
type reader struct {
	slog.Handler // where the log of the test goes, if anywhere
	tb           testing.TB
	ended        *atomic.Bool // what runs on after the test has nobody to fail
}

// readAll puts a reader into the configuration of a kernel.
func readAll(tb testing.TB, cfg *kernel.Config) {
	r := reader{Handler: slog.DiscardHandler, tb: tb, ended: new(atomic.Bool)}
	if cfg.Log != nil {
		r.Handler = cfg.Log.Handler()
	}
	tb.Cleanup(func() { r.ended.Store(true) })
	cfg.Log = slog.New(r)
	cfg.Observers = append(cfg.Observers, r)
}

// Enabled implements slog.Handler. A refusal is read whatever the level of the log.
func (r reader) Enabled(context.Context, slog.Level) bool { return true }

// Handle implements slog.Handler.
func (r reader) Handle(ctx context.Context, record slog.Record) error {
	record.Attrs(func(attr slog.Attr) bool {
		if err, ok := attr.Value.Any().(error); ok && !r.ended.Load() {
			Sentences(r.tb, err)
		}
		return true
	})
	if !r.Handler.Enabled(ctx, record.Level) {
		return nil
	}
	return r.Handler.Handle(ctx, record)
}

// WithAttrs implements slog.Handler.
func (r reader) WithAttrs(attrs []slog.Attr) slog.Handler {
	r.Handler = r.Handler.WithAttrs(attrs)
	return r
}

// WithGroup implements slog.Handler.
func (r reader) WithGroup(name string) slog.Handler {
	r.Handler = r.Handler.WithGroup(name)
	return r
}

// Committed implements kernel.Observer.
func (r reader) Committed(_ context.Context, receipt kernel.Receipt) {
	if r.ended.Load() {
		return
	}
	for _, notice := range receipt.Notices {
		complain(r.tb, notice.Code, kernelcopy.Notices([]kernel.Notice{notice}, kerneltext.Say), notice.Args)
	}
	if receipt.Final != "" {
		complain(r.tb, receipt.Final, kerneltext.Say(receipt.Final), nil)
	}
}
