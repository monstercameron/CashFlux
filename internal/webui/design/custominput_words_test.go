// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func TestOwnValue(t *testing.T) {
	today := time.Date(2026, time.March, 9, 0, 0, 0, 0, time.UTC)
	written(t, func(ctx context.Context) {
		for _, c := range []struct {
			kind  string
			value any
			want  string
		}{
			{"date", "2026-01-05", "Jan\u00a05"}, {"date", "2025-12-22", "Dec\u00a022,\u00a02025"}, {"date", "2026-03-09", "today"},
			{"date", "in spring", "in spring"}, {"text", "2026-01-05", "2026-01-05"},
			{"number", 1234567.5, "1234567.5"}, {"number", 20000000.0, "20000000"},
			{"bool", true, "Yes"}, {"bool", false, "No"}, {"select", "Blue", "Blue"}, {"text", "", ""}, {"text", nil, ""},
		} {
			expect(t, design.OwnValue(ctx, c.kind, c.value, today), c.want)
		}
	})
}
