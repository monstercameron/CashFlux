// SPDX-License-Identifier: MIT

package staging

import (
	"fmt"
	"math/rand"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The same statement is read again and again while it grows, and people correct, move and delete what
// it brought. Every line is booked exactly once. An entry typed by hand that looks like a line is
// taken for it, as before (#617).
func TestEveryLineIsBookedOnce(t *testing.T) {
	shops := []string{"SQ *BLUE BOTTLE 123", "Metro", "Metro ", "metro"}
	for seed := range int64(400) {
		dice := rand.New(rand.NewSource(seed)) // #nosec G404 -- a test, repeatable
		var file []Input
		var ledger []domain.Transaction
		var trails []Trail
		booked := map[int]int{} // by line of the statement
		ids := 0
		for round := range 5 {
			for range dice.Intn(4) + 1 {
				file = append(file, Input{Date: time.Date(2026, 12, 1+dice.Intn(2), 0, 0, 0, 0, time.UTC), Description: shops[dice.Intn(len(shops))],
					AmountMinor: -int64(100 * (1 + dice.Intn(2))), HasAmount: true})
			}
			for i := range file {
				ids++
				file[i].Transaction = &domain.Transaction{ID: fmt.Sprint("t", ids), Date: file[i].Date, Desc: file[i].Description, Amount: money.New(file[i].AmountMinor, "USD")}
			}
			batch := Stage(file, ledger, "card", "USD", trails...)
			for i, row := range batch.Rows {
				if row.Approved() {
					booked[i]++
					ledger = append(ledger, row.Transaction)
				}
			}
			trails = append(trails, batch.Trail())
			total := 0
			for _, n := range booked {
				total += n
			}
			// Equal lines cannot be told apart, so what counts is that there are as many as in the file.
			if total != len(file) {
				t.Fatalf("seed %d, round %d: %d lines were booked %d times", seed, round, len(file), total)
			}
			// The first transaction of each import stays as a rule, because an import of which nothing is
			// left was taken back.
			first := map[string]bool{}
			for _, trail := range trails {
				if at := slices.IndexFunc(trail, func(e TrailEntry) bool {
					return slices.ContainsFunc(ledger, func(x domain.Transaction) bool { return x.ID == e.ID })
				}); at >= 0 {
					first[trail[at].ID] = true
				}
			}
			for i := range ledger {
				switch dice.Intn(6) {
				case 0:
					ledger[i].Payee = "Blue Bottle"
				case 1:
					ledger[i].AccountID = "bank"
				case 2:
					ledger[i].Date = ledger[i].Date.AddDate(0, 0, 1)
				}
			}
			ledger = slices.DeleteFunc(ledger, func(x domain.Transaction) bool { return !first[x.ID] && dice.Intn(5) == 0 })
		}
	}
}

func line(desc string) Input {
	return Input{Date: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), Description: desc, AmountMinor: -550, HasAmount: true}
}

func entry(id, desc string) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "card", Date: line("").Date, Desc: desc, Amount: money.New(-550, "USD")}
}

func TestWhatALineIsMatchedWith(t *testing.T) {
	coffee, tea := "card|2026-12-03|-550|USD|coffee", "card|2026-12-03|-550|USD|tea"
	for name, tt := range map[string]struct {
		file   []Input
		ledger []domain.Transaction
		trails []Trail
		want   []string // the id each line is matched with, "" for a new one
		gone   int
	}{
		"nothing is known":                        {file: []Input{line("Coffee")}, want: []string{""}},
		"as before, by looks":                     {file: []Input{line("Coffee"), line("Coffee")}, ledger: []domain.Transaction{entry("a", "coffee")}, want: []string{"a", ""}},
		"renamed since":                           {file: []Input{line("Coffee")}, ledger: []domain.Transaction{entry("a", "Blue Bottle")}, trails: []Trail{{{Key: coffee, ID: "a"}}}, want: []string{"a"}},
		"two files had the line, and it is one":   {file: []Input{line("Coffee"), line("Coffee")}, ledger: []domain.Transaction{entry("a", "Coffee")}, trails: []Trail{{{Key: coffee, ID: "a"}}, {{Key: coffee, ID: "a"}}}, want: []string{"a", ""}},
		"deleted since":                           {file: []Input{line("Coffee")}, ledger: []domain.Transaction{entry("b", "Tea")}, trails: []Trail{{{Key: coffee, ID: "a"}, {Key: "x", ID: "b"}}}, want: []string{"a"}, gone: 1},
		"the one that is still there comes first": {file: []Input{line("Coffee")}, ledger: []domain.Transaction{entry("b", "Tea")}, trails: []Trail{{{Key: coffee, ID: "a"}, {Key: coffee, ID: "b"}}}, want: []string{"b"}},
		"the whole import was deleted":            {file: []Input{line("Coffee")}, trails: []Trail{{{Key: coffee, ID: "a"}}}, want: []string{""}},
		"also when another file had the line": {file: []Input{line("Coffee")}, ledger: []domain.Transaction{entry("b", "Tea")},
			trails: []Trail{{{Key: coffee, ID: "a"}}, {{Key: coffee, ID: "a"}, {Key: "x", ID: "b"}}}, want: []string{""}},
		"it looks like another line now": {file: []Input{line("Tea"), line("Coffee")}, ledger: []domain.Transaction{entry("a", "Tea")}, trails: []Trail{{{Key: coffee, ID: "a"}}}, want: []string{"", "a"}},
		"merged into one that was typed": {file: []Input{line("Coffee"), line("Coffee")}, ledger: []domain.Transaction{entry("m", "Coffee")},
			trails: []Trail{{{Key: coffee, ID: "a", Now: "m"}}}, want: []string{"a", ""}},
		"two lines merged into one are both here": {file: []Input{line("Tea"), line("Coffee")}, ledger: []domain.Transaction{entry("a", "Coffee")},
			trails: []Trail{{{Key: coffee, ID: "a"}, {Key: tea, ID: "b", Now: "a"}}}, want: []string{"b", "a"}},
		"merged, and that one was deleted": {file: []Input{line("Coffee")}, ledger: []domain.Transaction{entry("b", "Tea")},
			trails: []Trail{{{Key: coffee, ID: "a", Now: "m"}, {Key: "x", ID: "b"}}}, want: []string{"a"}, gone: 1},
	} {
		t.Run(name, func(t *testing.T) {
			batch := Stage(tt.file, tt.ledger, "card", "USD", tt.trails...)
			for i, row := range batch.Rows {
				if row.MatchID != tt.want[i] || row.Approved() != (tt.want[i] == "") {
					t.Errorf("line %d is %v with %q, want %q", i, row.Verdict, row.MatchID, tt.want[i])
				}
			}
			if batch.Counts.Deleted != tt.gone {
				t.Errorf("%d were deleted, want %d", batch.Counts.Deleted, tt.gone)
			}
		})
	}
}

func TestATrailIsKeptAsText(t *testing.T) {
	trail := Trail{{Key: "k", ID: "a"}}
	text, err := trail.Text()
	if err != nil || text != `[{"key":"k","id":"a"}]` {
		t.Fatal(text, err)
	}
	if back, err := ReadTrail(text); err != nil || !slices.Equal(back, trail) {
		t.Fatal(back, err)
	}
	if _, err := ReadTrail("{"); err == nil {
		t.Error("a broken trail was read")
	}
}

func TestATrailIsComparedLikeAFile(t *testing.T) {
	files := Trail{
		{Key: "a|2026-06-15|-550|USD|cafe", ID: "1"}, {Key: "b|2026-06-16|-100|USD|bus", ID: "2"}, {Key: "a|2026-06-15|-550|USD|cafe", ID: "3"},
		{Key: "damaged", ID: "4"}, {Key: "a|2026-06-15|-550|USD|cafe", ID: "5", LinkedBefore: &domain.Transaction{ID: "5"}},
	}.Files("old")
	if len(files) != 2 || files[0].AccountID != "a" || len(files[0].Lines) != 2 || files[1].Lines[0].ID != "2" || !files[0].Earlier || files[0].ID != "old" {
		t.Fatalf("got %+v", files)
	}
	if said := files[0].Lines[1].Says[0]; said.Amount != -550 || said.Text != "cafe" || said.Day.Format(time.DateOnly) != "2026-06-15" {
		t.Errorf("got %+v", said)
	}
}
