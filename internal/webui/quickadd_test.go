// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"strings"
	"testing"
	"time"
)

// What is typed into quick add is stored in that money and that direction, or the line under the field asks.
func TestQuickAddBooksWhatIsTyped(t *testing.T) {
	for _, one := range []struct{ line, says, stored, language string }{
		{"¥5000 Fresh Market", "Adds ¥5,000 at Fresh Market", "-5000 JPY", "en"},
		{"€12 Fresh Market", "Adds €12 at Fresh Market", "-1200 EUR", "en"},
		{"$20 Tokyo Metro", "Adds $20 at Tokyo Metro", "-2000 USD", "en"},
		{"+20 Fresh Market", "$20 from Fresh Market", "2000 USD", "en"},
		{"£20 Fresh Market", "None of your accounts for payments is in “£”", "", "en"},
		{"12,50 Fresh Market", "Adds $12.50 at Fresh Market", "-1250 USD", "en"},
		{"12,5,0 Fresh Market", "This could be more than one amount", "", "en"},
		{"12.50 Fresh Market on 4.3.", "“4.3.” could be a day or an amount", "", "en"},
		{"12,50 Fresh Market ayer", "Añade $12.50 en Fresh Market, ayer", "-1250 USD", "es"},
		{"12,5,0 Fresh Market", "Esto podría ser más de un importe", "", "es"},
	} {
		t.Run(one.line, func(t *testing.T) {
			c := atNoon(t)
			s := c.open(t, "/transactions?open=line", one.language)
			before := c.books()
			field, plain := `[aria-label="What did you pay?"]`, "Keep my words"
			if one.language == "es" {
				field, plain = `[aria-label="¿Qué pagaste?"]`, "Conservar mis palabras"
			}
			s.user.Type(s.QueryAll(field)[0], one.line)
			for range 200 {
				if s.settle(); strings.Contains(drawerOf(s.said()), one.says) {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			mustSay(t, "the line under the field", oneLine(drawerOf(s.said())), one.says)
			for _, f := range s.QueryAll("form") {
				if strings.Contains(f.Text(), plain) {
					f.Submit()
					break
				}
			}
			stored := ""
			for range 60 {
				if s.settle(); one.stored != "" && strings.Contains(changedIn(before, c.books()), "Amount:") {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			for _, line := range strings.Split(changedIn(before, c.books()), "\n") {
				if _, amount, found := strings.Cut(line, " Amount: "); found && strings.HasPrefix(line, "+ Transactions ") {
					stored = amount
				}
			}
			if stored != one.stored {
				t.Errorf("%q is stored as %q, want %q", one.line, stored, one.stored)
			}
		})
	}
}
