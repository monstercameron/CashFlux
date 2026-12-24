// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestBarRoomMarksChartSize(t *testing.T) {
	for _, tc := range []struct {
		small bool
		want  string
	}{
		{false, `data-bar-room="md"`},
		{true, `data-bar-room="sm"`},
	} {
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			return design.BarRoom(ctx, tc.small, h.Div(h.T("chart")))
		})
		if html := s.HTML(); !strings.Contains(html, tc.want) || !strings.Contains(html, "chart") {
			t.Errorf("BarRoom(small=%v) HTML = %s, want %s", tc.small, html, tc.want)
		}
	}
}
