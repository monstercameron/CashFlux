// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

func TestSpanishSpanNoDoubledArticles(t *testing.T) {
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

	today := time.Date(2026, time.October, 10, 0, 0, 0, 0, time.UTC)
	from := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, time.September, 30, 0, 0, 0, 0, time.UTC)
	p := &plan{}
	// span reads p.today(rx.Untracked()) when non-nil; test the formatted key directly with design.DayAlone.
	_ = p
	got := i18n.T(ctx, "web.budgets.open.span",
		i18n.Str("from", design.DayAlone(ctx, from, today)),
		i18n.Str("to", design.DayAlone(ctx, to, today)),
	)
	if strings.Contains(got, "a el ") || strings.HasPrefix(got, "el ") {
		t.Errorf("Spanish budget span = %q, must not include doubled articles", got)
	}
	_ = budgets.Quarterly
}
