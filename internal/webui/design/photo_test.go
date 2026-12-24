// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"errors"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestPhoto(t *testing.T) {
	arrives := make(chan struct{})
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		load := func(_ context.Context, id string) (design.PickedFile, error) {
			<-arrives
			return design.PickedFile{Name: id}, errors.New("missing")
		}
		return h.Div(
			design.Photo(ctx, design.PhotoOpts{ID: "small", Load: load}),
			design.Photo(ctx, design.PhotoOpts{ID: "wide", Load: load, Wide: true, Name: kit.Lit("A beach"), Else: func(context.Context) h.Node { return h.P(h.T("No beach")) }}))
	})
	expect(t, len(s.QueryAll("[data-photo]")), 2) // their places are there before they are
	close(arrives)
	s.WaitFor("the places to be given back", func() bool { return len(s.QueryAll("[data-photo]")) == 0 && s.Text() == "No beach" })
}
