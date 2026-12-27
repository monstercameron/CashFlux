// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package setup

import (
	"maps"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/webui/language"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestSampleOnlyNowDoesNotRepeatUndoHint(t *testing.T) {
	got := Copy.Messages["web.setup.sample.gone.onlyNow"]
	if strings.Contains(got, "You can only undo it from this message.") {
		t.Fatalf("web.setup.sample.gone.onlyNow duplicates design/run.go notice: %q", got)
	}
}

func TestBillRejectsPastDueDate(t *testing.T) {
	app, e := webuitest.New(t), fresh()
	e.currency, e.fixed = "USD", true
	s := open(t, app, e, "/setup?view=bills")
	s.WaitFor("bill form", has(s, "When is it due next?"))
	s.Fill("What is it?", "Rent")
	s.Fill("How much is it?", "1400")
	s.Fill("When is it due next?", "2020-01-01")
	s.Press("button", "Add bill")
	s.WaitFor("past due error", has(s, "Choose today or a coming date."))
	if len(e.bills) != 0 {
		t.Fatalf("past-dated bill was added: %+v", e.bills)
	}
}

func TestSpanishSetupTranslatesCurrencyAndStarterCategories(t *testing.T) {
	es, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	esCatalog := i18n.Catalog{Messages: maps.Clone(es.Messages), Plurals: map[string]i18n.PluralForms{}}
	for k, forms := range es.Plurals {
		esCatalog.Plurals[k] = i18n.PluralForms{Zero: forms["zero"], One: forms["one"], Other: forms["other"]}
	}

	app, e := webuitest.New(t), fresh()
	e.currency, e.fixed = "USD", true
	s := app.Open(t, "/setup", "/setup", Page(e), esCatalog)
	s.WaitFor("spanish currency name", has(s, "Tu moneda principal es Dólar estadounidense."))

	s2 := app.Open(t, "/setup", "/setup?view=categories", Page(fresh()), esCatalog)
	s2.WaitFor("spanish starter categories", has(s2, "Salario"))
	for _, want := range []string{"Salario", "Supermercado", "Restaurantes", "Viajes"} {
		if !strings.Contains(s2.Text(), want) {
			t.Errorf("Spanish setup categories missing %q", want)
		}
	}
}
