// SPDX-License-Identifier: MIT

package kernelcopy

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestProblem(t *testing.T) {
	translate := func(key string, args ...any) string { return fmt.Sprint(append([]any{key}, args...)...) }
	invalid := &kernel.InvalidError{Problems: []kernel.Problem{
		{Field: "amount", Code: "a.b", Args: []any{money.New(-1250, "USD"), time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC), 7}},
		{Field: "name", Code: "second"},
	}}
	for _, c := range []struct {
		err  error
		want string
	}{
		{invalid, "a.b($12.50)Mar 4, 20267"},
		{fmt.Errorf("saving: %w", kernel.ErrConflict), "kernel.conflict"},
		{kernel.ErrNotFound, "kernel.notFound"},
		{kernel.ErrForbidden, "kernel.forbidden"},
		{fmt.Errorf("%w (budgets.add)", kernel.ErrUnread), "kernel.unread"},
		{kernel.ErrBusy, "kernel.busy"},
		{kernel.ErrNoFiles, "kernel.noFiles"},
		{kernel.ErrOpenElsewhere, "kernel.openElsewhere"},
		{fmt.Errorf("%w: %w", kernel.ErrNotSaved, invalid), "kernel.notSaved"},
		{&kernel.InvalidError{}, "kernel.failed"},
		{errors.New("disk"), "kernel.failed"},
	} {
		if got := Problem(c.err, translate); got != c.want {
			t.Errorf("%v: got %q, want %q", c.err, got, c.want)
		}
	}
}

func TestNotices(t *testing.T) {
	translate := func(key string, args ...any) string { return fmt.Sprint(append([]any{key}, args...)...) }
	got := Notices([]kernel.Notice{{Code: "a", Args: []any{money.New(100, "USD")}}, {Code: "b"}}, translate)
	if want := "a$1.00 b"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if Notices(nil, translate) != "" {
		t.Error("no notices need no words")
	}
}

func TestText(t *testing.T) {
	translate := func(key string, args ...any) string { return fmt.Sprint(append([]any{key}, args...)...) }
	got := Text(kernel.Notice{Code: "a", Args: []any{money.New(100, "USD"), time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)}}, translate)
	if want := "a$1.00Mar 4, 2026"; got.Key != "a" || got.String() != want || len(got.Args) != 2 || got.Args[1] != "Mar 4, 2026" {
		t.Errorf("got %+v, want %q", got, want)
	}
}
