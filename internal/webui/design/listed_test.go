// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestListedNamesReadLikeASentence(t *testing.T) {
	for want, names := range map[string][]string{
		"":                 nil,
		"EUR":              {"EUR"},
		"EUR and PLN":      {"EUR", "PLN"},
		"CHF, EUR and PLN": {"CHF", "EUR", "PLN"},
		// A name in another script stays where it is, and so does what stands beside it.
		"\u2068דירה\u2069, Car and \u2068عمل\u2069": {"דירה", "Car", "عمل"},
	} {
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node { return h.P(h.T(design.Listed(ctx, names))) })
		if got := s.QueryAll("p")[0].Text(); got != want {
			t.Errorf("%v reads %q, want %q", names, got, want)
		}
	}
}
