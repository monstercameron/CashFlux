// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
	wdevice "github.com/monstercameron/GoWebFrameWerks/web/device"
)

// unfilled is what a text looks like when nothing went to one of its places.
var unfilled = regexp.MustCompile(`“\s*”|«\s*»|\(\s*\)|\S [.,;:!?](\s|$)|\{\w+\}|%!|<nil>`)

// inBraces is a text about figures in braces, which a person writes and reads that way.
var inBraces = regexp.MustCompile(`\{\{\w+\}\}`)

// namelessBooks is the household of followedBooks with records that have nothing where others have words.
func namelessBooks() store.Dataset {
	ds := followedBooks()
	ds.Transactions = append(ds.Transactions,
		domain.Transaction{ID: "nameless", AccountID: "chk", Date: dayOf(2026, 3, 17), Amount: usd(-91300)},
		domain.Transaction{ID: "nameless-in", AccountID: "chk", Date: dayOf(2026, 3, 16), Amount: usd(2100)})
	for i := range ds.Documents {
		ds.Documents[i].Extracted = append([]domain.DocumentRow{{Date: "2026-03-13", Amount: "-44.10"}}, ds.Documents[i].Extracted...)
	}
	ds.Documents = append(ds.Documents, domain.Document{ID: "d2", Filename: "nameless.csv", Kind: domain.DocCSV, UploadedAt: dayOf(2026, 3, 12), AccountID: "chk", Status: domain.DocExtracted,
		Extracted: []domain.DocumentRow{{Date: "2026-03-13", Amount: "44.10"}, {Date: "2026-03-14", Amount: "9.80"}}})
	return ds
}

// No page, drawer or step has a sentence with an empty place in it, also about records without words.
func TestNoTextHasAnEmptyPlace(t *testing.T) {
	more := map[string][]layer{
		"transactions": {{address: "/transactions"}, {address: "/transactions?open=nameless"}, {address: "/transactions?edit=nameless"}, {address: "/transactions?categorize=nameless"}, {address: "/transactions?split=nameless"},
			{address: "/transactions?link=nameless-in"}, {address: "/transactions?transfer=nameless"}},
		"others": {{address: "/documents"}, {address: "/documents?open=d2"}, {address: "/documents?review=d2"}, {address: "/documents?review=d2&line=1"}},
	}
	for _, tongue := range []string{"en", "es"} {
		t.Run(tongue, func(t *testing.T) {
			for name, group := range layers {
				t.Run(name, func(t *testing.T) {
					noTextIsUnfilled(t, tongue, append(more[name], group...))
				})
			}
		})
	}
}

func noTextIsUnfilled(t *testing.T, tongue string, group []layer) {
	noon := dayOf(2026, 3, 18).Add(12 * time.Hour)
	c := newLived(t, namelessBooks(), noon)
	for _, l := range group {
		if len(l.steps) > 0 {
			continue // The steps are found by their English names.
		}
		s := c.open(t, l.address, tongue)
		for line := range strings.Lines(s.said()) {
			if hit := unfilled.FindString(inBraces.ReplaceAllString(line, "0")); hit != "" {
				t.Errorf("%s has nothing at %q: %q", l.address, hit, strings.TrimSpace(line))
			}
		}
	}
}

// The question how a file writes purchases has an example only while it is open. Without one it is asked without.
func TestTheQuestionAboutPurchasesHasAnExample(t *testing.T) {
	c := atNoon(t)
	s := c.open(t, "/documents?open=new", "en")
	s.choose("Account", "chk")
	files := s.QueryAll(`input[type="file"]`)
	files[len(files)-1].SelectFiles(wdevice.NewMemoryFile("us.csv", "", []byte("Date,Description,Amount\n2026-03-13,Bakery Lane,-12.50\n2026-03-14,Fresh Market,-88.45\n")))
	for range 5 {
		time.Sleep(60 * time.Millisecond)
		s.settle()
	}
	mustSay(t, "the file", oneLine(s.said()), "us.csv has 2 new transactions")
	mustNotSay(t, "how it was read", oneLine(s.said()), "as in ?")
}
