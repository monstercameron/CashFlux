// SPDX-License-Identifier: MIT

package household

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/csvsafe"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// export writes the costs and payments as a table, oldest first. A cost nobody can add up has its
// parts as they are saved: a file that left it out would look complete.
func (f *facts) export() (File, error) {
	costs, err := kernel.ByID(f.r, kernel.SharedExpenses)
	if err != nil {
		return File{}, err
	}
	payments, err := kernel.ByID(f.r, kernel.Settlements)
	if err != nil {
		return File{}, err
	}
	units, err := kernelread.Units(f.r)
	if err != nil {
		return File{}, err
	}
	var out bytes.Buffer
	w := csv.NewWriter(&out)
	rows := [][]string{{"Day", "Kind", "What for", "Paid by", "For", "Amount", "Currency"}}
	for _, d := range slices.Backward(f.deals) {
		line := func(to string, amount money.Money) {
			day := ""
			if !d.Day.IsZero() {
				day = d.Day.Format(time.DateOnly)
			}
			rows = append(rows, []string{day, string(d.Kind), csvsafe.Guard(d.What), csvsafe.Guard(f.called(d.From.ID)), csvsafe.Guard(f.called(to)),
				units.Plain(amount), csvsafe.Guard(amount.Currency)})
		}
		if d.Kind == Payment {
			line(d.To.ID, payments[d.ID].Amount)
			continue
		}
		if d.unclear {
			for _, share := range costs[d.ID].Shares {
				line(share.MemberID, share.Amount)
			}
			continue
		}
		for _, part := range f.everyones(d) {
			line(part.Who.ID, part.Amount)
		}
	}
	if err := w.WriteAll(rows); err != nil {
		return File{}, fmt.Errorf("household: write the file: %w", err)
	}
	return File{Name: "shared-costs.csv", MIME: "text/csv", Data: out.Bytes()}, nil
}

// called is the name of somebody, or the id of a person whose name nobody kept.
func (f *facts) called(personID string) string { return cmp.Or(f.who(personID).Name, personID) }
