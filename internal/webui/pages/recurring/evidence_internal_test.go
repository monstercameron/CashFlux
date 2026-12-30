// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

func TestFindingEvidenceUsesOnDayWithoutLastOnYesterday(t *testing.T) {
	today := time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC)
	s := sheet{}
	s.Today = today

	makeFinding := func(last time.Time) recurring.Found {
		return recurring.Found{
			Name: "Beacon Bank", Rhythm: monthly, Day: 28, Count: 3,
			Amount: money.New(9_50, "USD"), Last: last,
		}
	}

	bundle := design.Bundle(Copy)
	es, err := language.Read("es")
	if err != nil {
		t.Fatalf("read es texts: %v", err)
	}
	design.AddLanguage(bundle, "es", es.Catalog())
	enCtx := i18n.WithLocale(i18n.WithBundle(context.Background(), bundle), "en")
	esCtx := i18n.WithLocale(i18n.WithBundle(context.Background(), bundle), "es")

	cases := []struct {
		name   string
		last   time.Time
		wantEN string
		wantES string
	}{
		{"today", today, "Last today.", "La última, hoy."},
		{"yesterday", today.AddDate(0, 0, -1), "Last yesterday.", "La última, ayer."},
		{"earlier date", today.AddDate(0, 0, -20), "Last on Dec 9.", "La última, " + design.OnDay(esCtx, today.AddDate(0, 0, -20), today) + "."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := makeFinding(tc.last)
			gotEN := strings.ReplaceAll(evidence(enCtx, s, f), "\u00a0", " ")
			if !strings.HasSuffix(gotEN, tc.wantEN) || strings.Contains(gotEN, "Last on yesterday") || strings.Contains(gotEN, "Last on today") {
				t.Errorf("EN evidence = %q, want suffix %q", gotEN, tc.wantEN)
			}
			gotES := evidence(esCtx, s, f)
			if !strings.HasSuffix(gotES, tc.wantES) || strings.Contains(gotES, "Last on") {
				t.Errorf("ES evidence = %q, want suffix %q", gotES, tc.wantES)
			}
		})
	}
}
