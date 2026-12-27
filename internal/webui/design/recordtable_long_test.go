// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Long names of accounts made the table 500 px wider than the page, with the amounts out of sight. Only
// an amount, a number and a day stay on one line.
func TestALongNameDoesNotWidenTheTable(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return design.RecordTable(ctx, design.RecordTableOpts{
			Label: kit.Lit("Records"),
			Rows: rx.Const([]design.Row{{ID: "a", Title: "Market", Total: &kernel.Total{Amount: money.New(1200, "USD")},
				Facts: []design.Fact{{Text: "Dec 24"}, {Text: "Joint Checking at a bank with a very long name"}, {Text: "3"}}}}),
			Columns: []design.RecordColumn{
				{ID: "day", Title: kit.Lit("Day"), Fact: 0, Part: design.FactPart, Short: true}, {ID: "payee", Title: kit.Lit("Payee"), Part: design.NamePart},
				{ID: "account", Title: kit.Lit("Account"), Fact: 1, Part: design.FactPart}, {ID: "times", Title: kit.Lit("Times"), Fact: 2, Part: design.FactPart, Numeric: true},
				{ID: "amount", Title: kit.Lit("Amount"), Part: design.FigurePart},
			},
		})
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en"}, Bundle: design.Bundle(copyText)})), "/t")
	_, body, _ := strings.Cut(page.HTML, "<tbody")
	var got []string
	for _, cell := range strings.Split(body, `data-short="`)[1:] {
		short, _, _ := strings.Cut(cell, `"`)
		got = append(got, short)
	}
	if want := "true false false true true"; strings.Join(got, " ") != want {
		t.Errorf("on one line are %v, want %s for the day, the payee, the account, the times and the amount", got, want)
	}
}
