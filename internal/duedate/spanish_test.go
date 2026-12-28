// SPDX-License-Identifier: MIT

package duedate

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

var inSpanish = How{Order: EitherWay, Spanish: true}

func TestParseSpanish(t *testing.T) {
	now := time.Date(2026, time.March, 18, 9, 0, 0, 0, time.UTC) // a Wednesday
	for text, want := range map[string]struct {
		title, due string
		repeat     domain.RecurringCadence
	}{
		"Llamar al seguro el viernes":           {"Llamar al seguro", "2026-03-20", ""},
		"Llamar al seguro este viernes":         {"Llamar al seguro", "2026-03-20", ""},
		"Pagar antes del sábado.":               {"Pagar", "2026-03-21", ""},
		"Pagar la luz mañana":                   {"Pagar la luz", "2026-03-19", ""},
		"Pagar la luz pasado mañana":            {"Pagar la luz", "2026-03-20", ""},
		"Llamar mañana por la mañana":           {"Llamar por la mañana", "2026-03-19", ""},
		"Llamar el viernes por la mañana":       {"Llamar por la mañana", "2026-03-20", ""},
		"Llamar hoy":                            {"Llamar", "2026-03-18", ""},
		"Entregar para el 4 de abril":           {"Entregar", "2026-04-04", ""},
		"Entregar 4 abril":                      {"Entregar", "2026-04-04", ""},
		"Entregar el 4 de marzo de 2027":        {"Entregar", "2027-03-04", ""},
		"Entregar el 1 de enero":                {"Entregar", "2027-01-01", ""},
		"Renovar en 3 días":                     {"Renovar", "2026-03-21", ""},
		"Renovar dentro de una semana":          {"Renovar", "2026-03-25", ""},
		"Renovar en dos meses":                  {"Renovar", "2026-05-18", ""},
		"Renovar en un año":                     {"Renovar", "2027-03-18", ""},
		"Revisar la próxima semana":             {"Revisar", "2026-03-25", ""},
		"Revisar el mes que viene":              {"Revisar", "2026-04-18", ""},
		"Regar las plantas cada semana":         {"Regar las plantas", "2026-03-25", domain.CadenceWeekly},
		"Regar las plantas cada 2 semanas":      {"Regar las plantas", "2026-04-01", domain.CadenceBiweekly},
		"Regar las plantas todos los días":      {"Regar las plantas", "2026-03-19", domain.CadenceDaily},
		"Sacar la basura todos los lunes":       {"Sacar la basura", "2026-03-23", domain.CadenceWeekly},
		"Sacar la basura cada lunes":            {"Sacar la basura", "2026-03-23", domain.CadenceWeekly},
		"Felicitar a Ana el 5 de mayo cada año": {"Felicitar a Ana", "2026-05-05", domain.CadenceYearly},
		"Felicitar el 5 de mayo de cada año":    {"Felicitar", "2026-05-05", domain.CadenceYearly},
		"Pay rent friday":                       {"Pay rent", "2026-03-20", ""}, // English still works
		// What can mean something else stays where it is.
		"Llamar el próximo viernes":        {"Llamar el próximo viernes", "", ""},
		"Llamar el viernes que viene":      {"Llamar el viernes que viene", "", ""},
		"Mirar lo del viernes pasado":      {"Mirar lo del viernes pasado", "", ""},
		"Preparar la reunión de la mañana": {"Preparar la reunión de la mañana", "", ""},
		"Cerrar los viernes":               {"Cerrar los viernes", "", ""},
		"Revisar cada 5 semanas":           {"Revisar cada 5 semanas", "", ""},
		"Entregar el 31 de febrero":        {"Entregar el 31 de febrero", "", ""},
		"Entregar 31 de febrero de 2027":   {"Entregar 31 de febrero de 2027", "", ""},
		"Comprar 3 cosas en casa":          {"Comprar 3 cosas en casa", "", ""},
		"Informe de marzo":                 {"Informe de marzo", "", ""},
		"Pagar en 3 plazos":                {"Pagar en 3 plazos", "", ""},
	} {
		got, due := inSpanish.Parse(text, now), ""
		if !got.Due.IsZero() {
			due = got.Due.Format(time.DateOnly)
		}
		if got.Title != want.title || due != want.due || got.Cadence != want.repeat {
			t.Errorf("%q: %q, %q, %q, want %+v", text, got.Title, due, got.Cadence, want)
		}
	}
	for _, text := range []string{"Llamar mañana", "Llamar el viernes", "Pagar cada mes"} {
		if got := Parse(text, now); got.Found() || got.Title != text {
			t.Errorf("English reads %q as %+v", text, got)
		}
	}
}

func TestParsePastSpanish(t *testing.T) {
	now := time.Date(2026, time.March, 18, 9, 0, 0, 0, time.UTC) // a Wednesday
	for text, want := range map[string]string{
		"cena ayer": "2026-03-17", "cena anteayer": "2026-03-16", "cena antes de ayer": "2026-03-16", "cena hoy": "2026-03-18",
		"cena el viernes": "2026-03-13", "cena el miércoles": "2026-03-18", "cena miercoles": "2026-03-18",
		"cena 4 de marzo": "2026-03-04", "cena el 20 de marzo": "2025-03-20", "cena 5 ene": "2026-01-05", "cena cada mes": "",
	} {
		got, day := inSpanish.ParsePast(text, now), ""
		if !got.Due.IsZero() {
			day = got.Due.Format(time.DateOnly)
		}
		if day != want || want != "" && got.Title != "cena" {
			t.Errorf("%q: %q with the title %q, want %q", text, day, got.Title, want)
		}
	}
}
