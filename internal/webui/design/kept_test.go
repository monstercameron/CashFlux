// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// The app keeps the months in its messages in English, and earlier versions kept the days so too.
func TestDaysInAMessageAreInTheLanguageOfThePage(t *testing.T) {
	t.Cleanup(func() { design.SetLanguage("en") })
	kept := copytext.OfKey("late", "", "Rent", "2026-03-12", "Mar 12, 2026", "January 2026", int64(3))
	for tongue, want := range map[string]string{
		"en": "[Rent Mar 12, 2026 Mar 12, 2026 January 2026 3]", "es": "[Rent 12 mar 2026 12 mar 2026 enero de 2026 3]",
	} {
		design.SetLanguage(tongue)
		var got string
		draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			design.Use(ctx).Notices = func(notices []kernel.Notice) string {
				return kernelcopy.Notices(notices, func(_ string, args ...any) string { return fmt.Sprint(args) },
					kernelcopy.Days(func(day time.Time) string { return design.DateText(day, design.DayFull) }))
			}
			got = design.Kept(ctx, kept)
			return h.Div()
		})
		if got != want {
			t.Errorf("%s: %s, want %s", tongue, got, want)
		}
	}
}
