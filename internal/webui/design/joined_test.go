// SPDX-License-Identifier: MIT

package design

import "testing"

// "Alquiler y Impuestos" stood wherever two names were joined.
func TestJoinedNamesInSpanish(t *testing.T) {
	t.Cleanup(func() { SetLanguage("en") })
	SetLanguage("es")
	for last, want := range map[string]string{
		"Impuestos": "e", "Internet": "e", "ingresos": "e", "Hipoteca": "e", "Índice": "e", "hijos": "e",
		"Comida": "y", "Hielo": "y", "iones": "y", "iPhone": "y", "Hogar": "y", "Yoga": "y", "": "y",
	} {
		if got := Joined("Casa y "+last+" suben", last); got != "Casa "+want+" "+last+" suben" {
			t.Errorf("%q: %q", last, got)
		}
	}
	SetLanguage("en")
	if got := Joined("Rent and Internet", "Internet"); got != "Rent and Internet" {
		t.Errorf("English: %q", got)
	}
}
