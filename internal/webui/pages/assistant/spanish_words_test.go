// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

func TestSpanishRangeAndDaysArticles(t *testing.T) {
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
	from := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, time.November, 30, 0, 0, 0, 0, time.UTC)

	gotSpent := said(ctx, assistant.Fact{Kind: assistant.SaySpent, Name: "Comida", Amount: money.New(10000, "USD"), Day: from, Until: to}, today)
	if !strings.Contains(gotSpent, "desde el\u00a01\u00a0nov hasta el\u00a030\u00a0nov") {
		t.Errorf("SaySpent = %q, want 'desde el\\u00a01\\u00a0nov hasta el\\u00a030\\u00a0nov'", gotSpent)
	}
	gotToday := said(ctx, assistant.Fact{Kind: assistant.SayOutOf, Amount: money.New(20000, "USD"), Day: from, Until: today}, today)
	if !strings.Contains(gotToday, "desde el\u00a01\u00a0nov hasta hoy") || strings.Contains(gotToday, "al hoy") {
		t.Errorf("SayOutOf(today) = %q, want 'desde el\\u00a01\\u00a0nov hasta hoy'", gotToday)
	}
	moved := assistant.Fact{Kind: assistant.ChangeTransfer, Name: "A", Other: "Viajes", Amount: money.New(5000, "USD"), Than: money.New(4000, "EUR"), Day: today}
	if got := said(ctx, moved, today); !strings.Contains(got, "Moverlo a Viajes") || !strings.Contains(got, "40") || !strings.Contains(got, "Allí llegan") {
		t.Errorf("a transfer into euros: %q", got)
	}
	moved.Than = money.Money{}
	if got := said(ctx, moved, today); strings.Contains(got, "llegan") {
		t.Errorf("a transfer in one currency: %q", got)
	}
	gotWhy := i18n.T(ctx, "web.assistant.days",
		i18n.Str("from", design.DayAlone(ctx, from, today)),
		i18n.Str("to", design.DayAlone(ctx, to, today)),
	)
	if strings.Contains(gotWhy, "a el ") || strings.HasPrefix(gotWhy, "el ") {
		t.Errorf("web.assistant.days = %q, must not double articles", gotWhy)
	}
}
