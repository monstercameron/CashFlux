// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import "testing"

func TestChoicesHaveASignEachOrNone(t *testing.T) {
	for _, set := range [][]string{
		{"Coming up", "Calendar", "All items"}, {"List", "Board", "Calendar"}, {"Day", "Priority", "My order"}, {"Kind", "Bank", "My groups"},
		{"You owe", "In your favor"}, {"Month", "Year"}, {"Net worth", "What you own and owe"}, {"Now", "History"}, {"By account", "By gain"},
		{"By month", "Table"}, {"Largest", "Changed most"}, {"Wall", "List"}, {"Important (2)", "Normal (4)", "Low (1)"}, {"Settings", "Preview"},
		{"As your device", "Light", "Dark", "High contrast"}, {"Ask", "Insights", "Automations"}, {"Plan", "Loans", "Cards"}, {"People", "Shared costs"},
		{"Cash", "Purchase", "Year ahead", "Retirement"}, {"Rules", "Merchant names"}, {"Tiles", "Figures", "Pages"}, {"Tiles", "Figures", "Workflows", "Pages"},
	} {
		if got := choiceMarks(set); len(got) != len(set) {
			t.Errorf("%q has no signs", set)
		}
	}
	for _, set := range [][]string{{"30 days", "60 days", "90 days"}, {"1 month", "6 months", "1 year", "All"}, {"Money paid in", "Some index"}, {"List", "List"}} {
		if got := choiceMarks(set); got != nil {
			t.Errorf("%q has signs, but not one of its own for each", set)
		}
	}
}

func TestChoicesHaveSignsInSpanish(t *testing.T) {
	SetLanguage("es")
	t.Cleanup(func() { SetLanguage("en") })
	for _, set := range [][]string{
		{"Próximamente", "Calendario", "Todos"}, {"Lista", "Tablero", "Calendario"}, {"Día", "Prioridad", "Mi orden"}, {"Tipo", "Banco", "Mis grupos"},
		{"Debes", "A tu favor"}, {"Mes", "Año"}, {"Patrimonio", "Lo que tienes y lo que debes"}, {"Ahora", "Historial"}, {"Por cuenta", "Por ganancia"},
		{"Por mes", "Tabla"}, {"Las más grandes", "Lo que más cambió"}, {"Mural", "Lista"}, {"Importante (2)", "Normal (4)", "Baja (1)"}, {"Ajustes", "Vista previa"},
		{"Como tu dispositivo", "Claro", "Oscuro", "Alto contraste"}, {"Preguntar", "Observaciones", "Automatizaciones"}, {"Plan", "Préstamos", "Tarjetas"},
		{"Personas", "Gastos compartidos"}, {"Efectivo", "Compra", "El año próximo", "Jubilación"}, {"Reglas", "Nombres de comercios"}, {"Recuadros", "Cifras", "Páginas"},
	} {
		if got := choiceMarks(set); len(got) != len(set) {
			t.Errorf("%q has no signs", set)
		}
	}
}
