// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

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

// What changed the most this month opens in the report on this month, which has the same difference.
func TestTheCategoryThatChangedMostOpensInThisMonth(t *testing.T) {
	m := dashboard.Month{Compared: dashboard.More, Mover: "Shopping", MoverID: "shop & more", MoverUp: true, MoverChange: money.New(218350, "USD")}
	s := sheet{Page: dashboard.Page{Today: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)}, member: "ana"}
	want := "/reports?month=2026-12&open=shop+%26+more&member=ana"
	if says := sayMover(t.Context(), s, m); !strings.Contains(fmt.Sprintf("%+v", says), want) {
		t.Errorf("%+v does not lead to %s", says, want)
	}
}
