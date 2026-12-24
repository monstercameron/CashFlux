// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// kept is a value outside the kernel's records, so that saving it makes no commit.
type kept struct {
	value *rx.Signal[string]
	fail  error
	saves []string
}

func (k *kept) save(_ context.Context, want string) (kernel.Receipt, error) {
	k.saves = append(k.saves, want)
	if k.fail == nil {
		k.value.Set(want)
	}
	return kernel.Receipt{}, k.fail
}

func TestSaved(t *testing.T) {
	k := &kept{value: rx.New("light")}
	var saved *design.Saved[string]
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		saved = design.NewSaved(ctx, design.SavedOpts[string]{Value: k.value.Get, Save: k.save})
		return h.P(h.Text(saved.Signal().Get))
	})
	settled := func(want string) {
		t.Helper()
		s.WaitFor("the control to say "+want, func() bool { return s.QueryAll("p")[0].Text() == want && !saved.IsBusy(rx.Untracked()) })
	}
	settled("light")
	k.value.Set("dark") // on another device
	settled("dark")
	saved.Change("light")
	settled("light")
	saved.Change("light") // nothing to save
	settled("light")
	expect(t, strings.Join(k.saves, " "), "light")

	k.fail = errors.New("the disk is full")
	saved.Change("dark")
	settled("light")
	s.WaitFor("the reason", func() bool { return strings.Contains(s.Text(), "nothing was saved") })
	expect(t, k.value.Peek(), "light")
}
