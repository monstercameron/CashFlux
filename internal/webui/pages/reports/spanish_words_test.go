// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

func TestSpanishWhenDaysAndPercent(t *testing.T) {
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	bundle := i18n.NewBundle("es")
	bundle.AddCatalog("es", i18n.Catalog{Messages: texts.Messages})
	ctx := i18n.WithLocale(i18n.WithBundle(context.Background(), bundle), "es")
	prev := design.Language()
	design.SetLanguage("es")
	defer design.SetLanguage(prev)

	today := time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC)
	from := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	p := reports.Page{
		Today: today,
		Span:  reports.Span{From: from, To: today, Days: 10, Time: reports.Time{Kind: reports.Days}},
	}
	got := when(ctx, p)
	if !strings.Contains(got, "entre el 1 dic y hoy") {
		t.Errorf("when() = %q, want 'entre el 1 dic y hoy'", got)
	}
	pct := 42
	if gotPct := percent(ctx, reports.Line{Percent: &pct, Amount: money.New(100, "USD")}); gotPct != "42 %" {
		t.Errorf("percent() = %q, want %q", gotPct, "42 %")
	}
}
