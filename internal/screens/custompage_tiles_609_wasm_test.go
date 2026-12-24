// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/chartspec"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/CashFlux/internal/widgetdata"
)

func TestCustomPageTiles609(t *testing.T) {
	// 1. Cash-flow frames draw both income and spending series.
	ts := float64(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Unix())
	cf := domain.NewFrame(
		domain.Field{Name: "t", Type: domain.FieldNumber, Values: []any{ts}},
		domain.Field{Name: "income", Type: domain.FieldMoney, Values: []any{int64(620000)}},
		domain.Field{Name: "expense", Type: domain.FieldMoney, Values: []any{int64(410000)}},
	)
	spec, ok := genericChartSpec(cf, "USD")
	if !ok || spec.Kind != chartspec.Line || len(spec.Series) != 2 || !spec.Legend {
		t.Fatalf("cashflow spec = %+v (ok=%v), want 2-series line with legend", spec, ok)
	}
	if spec.Series[0].Points[0].Y != 6200 || spec.Series[1].Points[0].Y != 4100 {
		t.Errorf("cashflow values = (%v, %v), want (6200, 4100)", spec.Series[0].Points[0].Y, spec.Series[1].Points[0].Y)
	}

	// 2. Currency column formats each row in its own currency (EUR and JPY).
	accts := domain.NewFrame(
		domain.Field{Name: "name", Type: domain.FieldString, Values: []any{"Euro", "Yen"}},
		domain.Field{Name: "balance", Type: domain.FieldMoney, Values: []any{int64(100000), int64(10000)}},
		domain.Field{Name: "currency", Type: domain.FieldString, Values: []any{"EUR", "JPY"}},
	)
	balCol, _ := accts.Column("balance")
	if got := dataViewValue(balCol, 0, frameRowCurrency(accts, 0, "USD")); got != "€1,000.00" {
		t.Errorf("EUR row = %q, want €1,000.00", got)
	}
	if got := dataViewValue(balCol, 1, frameRowCurrency(accts, 1, "USD")); got != "¥10,000" {
		t.Errorf("JPY row = %q, want ¥10,000", got)
	}

	// 5. Failed formula months leave a gap instead of drawing 0 or formatting $0.00.
	t0 := float64(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC).Unix())
	t1 := float64(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC).Unix())
	t2 := float64(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Unix())
	formula := domain.NewFrame(
		domain.Field{Name: "t", Type: domain.FieldNumber, Values: []any{t0, t1, t2}},
		domain.Field{Name: "value", Type: domain.FieldMoney, Values: []any{int64(15000000), nil, int64(18240000)}},
	)
	fspec, ok := genericChartSpec(formula, "USD")
	if !ok || len(fspec.Series) != 1 || len(fspec.Series[0].Points) != 2 {
		t.Fatalf("formula spec = %+v (ok=%v), want 2 non-nil points", fspec, ok)
	}
	if fspec.Series[0].Points[0].X != 0 || fspec.Series[0].Points[1].X != 2 {
		t.Errorf("formula X positions = (%v, %v), want (0, 2) preserving gap", fspec.Series[0].Points[0].X, fspec.Series[0].Points[1].X)
	}
	valCol, _ := formula.Column("value")
	if got := dataViewValue(valCol, 1, "USD"); got != "—" {
		t.Errorf("nil formula cell = %q, want —", got)
	}
	now := time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)
	if got := monthEndNow(now, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); !got.Equal(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("monthEndNow(past) = %v, want 2026-11-30", got)
	}
	if got := monthEndNow(now, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)); !got.Equal(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("monthEndNow(current) = %v, want 2026-12-22", got)
	}

	// 3. A standard tile scoped to a deleted account refuses to fall back to household totals.
	app := primaryAccountsGoalsApp(t)
	if err := app.PutAccount(netWorthFixtureAccount("alive", "USD", 18240000, false)); err != nil {
		t.Fatalf("PutAccount: %v", err)
	}
	_, err := buildCustomPageRenderCtx(pageCtx{
		App:   app,
		Rates: currency.Rates{Base: "USD"},
	}, "kpi-networth", widgetcfg.Config{widgetdata.AccountScopeKey: "deleted-account"}, 1, 1)
	if !errors.Is(err, errCustomPageAccountDeleted) {
		t.Errorf("buildCustomPageRenderCtx(deleted) err = %v, want errCustomPageAccountDeleted", err)
	}
}
