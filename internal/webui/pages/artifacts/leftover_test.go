// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package artifacts_test

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
)

// left is the examples with stored contents that belong to nothing.
type left struct {
	artifacts.API
	mu    sync.Mutex
	stray []artifacts.Stray
	fail  error
}

func (l *left) Stray(context.Context) ([]artifacts.Stray, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.stray), l.fail
}

func (l *left) DropStray(_ context.Context, files []artifacts.Stray) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stray = slices.DeleteFunc(l.stray, func(file artifacts.Stray) bool { return slices.Contains(files, file) })
	return nil
}

func TestLeftovers(t *testing.T) {
	area := &left{API: examples(), stray: []artifacts.Stray{
		{ID: "a", Kind: artifacts.Picture, State: artifacts.Here, Bytes: 9 * mb, Stored: exampleDay(3, 5)},
		{ID: "b", State: artifacts.Damaged, Bytes: 3 * mb},
	}}
	s := open(t, area, "/artifacts")
	s.Press("button", "Look for leftover files")
	s.WaitFor("the sum", has(s, "2 stored files belong to nothing any more. They take up"))
	for _, text := range []string{"Stored by an earlier version", "Damaged", "Picture", "they cannot be brought back"} {
		if !has(s, text)() {
			t.Errorf("%q is missing: %s", text, s.Text())
		}
	}
	s.Press("button", "Delete all")
	s.WaitFor("the question", has(s, "Delete 2 stored files of"))
	if len(area.stray) != 2 {
		t.Error("deleted before anybody said so")
	}
	s.Fill("Type delete to go on", "delete")
	dialogs := s.QueryAll(`[role="alertdialog"] button`)
	s.User.Click(dialogs[len(dialogs)-1])
	s.WaitFor("nothing left", has(s, "Nothing is left over"))
	s.WaitFor("the message", has(s, "2 files deleted"))
}

func TestLeftoversThatNobodyCanTell(t *testing.T) {
	s := open(t, &left{API: examples(), fail: kernel.ErrOpenElsewhere}, "/artifacts?open=leftovers")
	s.WaitFor("what went wrong", has(s, "This could not be loaded"))
	s = open(t, fake{API: examples(), page: func(_ artifacts.View, p *artifacts.Page) { p.CanEdit = false }}, "/artifacts")
	s.WaitFor("the page", has(s, "Space on this device"))
	if has(s, "Look for leftover files")() {
		t.Error("offered to somebody who may only look")
	}
}
