// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

func TestMonthTileMemberAndTypographicMinus(t *testing.T) {
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	enBundle := i18n.NewBundle("en")
	enBundle.AddCatalog("en", Copy)
	enCtx := i18n.WithLocale(i18n.WithBundle(context.Background(), enBundle), "en")
	esBundle := i18n.NewBundle("es")
	esBundle.AddCatalog("es", i18n.Catalog{Messages: texts.Messages})
	esCtx := i18n.WithLocale(i18n.WithBundle(context.Background(), esBundle), "es")

	m := dashboard.Month{
		Compared:     dashboard.NotCompared,
		Spending:     kernel.Total{Amount: money.New(12000, "USD")},
		SavedKnown:   true,
		SavedPercent: -40,
	}
	if got := sayMonth(m, "Elena").String(enCtx); !strings.HasPrefix(got, "Elena has spent ") {
		t.Errorf("EN member sentence = %q", got)
	}
	if got := sayMonth(m, "Elena").String(esCtx); !strings.HasPrefix(got, "Elena ha gastado ") {
		t.Errorf("ES member sentence = %q", got)
	}
	if got := sayMonth(m, "").String(enCtx); !strings.HasPrefix(got, "You have spent ") {
		t.Errorf("EN household sentence = %q", got)
	}
	s := sheet{Page: dashboard.Page{Tiles: dashboard.Tiles{Month: &m}}}
	rows := flowRows(enCtx, s)
	if len(rows) != 3 || len(rows[2].Facts) != 1 || !strings.HasPrefix(rows[2].Facts[0].Text, "\u221240%") {
		t.Errorf("flowRows kept fact = %+v, want typographic minus −40%%", rows[2].Facts)
	}
}
