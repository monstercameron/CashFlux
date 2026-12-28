// SPDX-License-Identifier: MIT

package kernelread

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/staging"
)

// importHead is what this package needs to know of a finished import. The area of documents keeps it.
type importHead struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	AccountID   string    `json:"account"`
	Added       time.Time `json:"added,omitzero"`
	Taken       time.Time `json:"taken,omitzero"`
	Old         bool      `json:"old"`
	ReadBy      string    `json:"readBy"`
	MIME        string    `json:"mime"`
	Bank        bool      `json:"bank"`
	Header      []string  `json:"header"`
	Separator   rune      `json:"separator"`
	Spreadsheet bool      `json:"spreadsheet"`
}

// ImportedFiles returns the finished statements of the accounts that have several, with what became of
// their lines. One file alone cannot have booked the payment of another.
func ImportedFiles(r kernel.Reader) ([]importtrail.File, error) { return importedFiles(r, 2) }

// importedFiles returns the finished statements of the accounts that have at least so many.
func importedFiles(r kernel.Reader, least int) ([]importtrail.File, error) {
	documents, err := kernel.List(r, kernel.Documents)
	if err != nil {
		return nil, err
	}
	var heads []importHead
	var out []importtrail.File
	of := map[string]int{} // how many files an account has
	for _, d := range documents {
		var h importHead
		if err := importValue(r, "cashflux:import:"+d.ID, &h); err != nil {
			return nil, err
		}
		if h.ID == "" || h.Old {
			files, err := earlierFiles(r, d.ID)
			if err != nil {
				return nil, err
			}
			for _, f := range files {
				of[f.AccountID]++
			}
			out = append(out, files...)
		} else if h.Kind == "statement" && !h.Added.IsZero() {
			heads = append(heads, h)
			of[h.AccountID]++
		}
	}
	for _, h := range heads {
		if of[h.AccountID] < least {
			continue
		}
		var lines []struct {
			Done *struct {
				State string `json:"state"`
				importtrail.Outcome
			} `json:"done"`
		}
		if err := importValue(r, "cashflux:import-lines:"+h.ID, &lines); err != nil {
			return nil, err
		}
		f := importtrail.File{ID: h.ID, AccountID: h.AccountID, Format: importtrail.FormatOf(importtrail.Written{
			ImportID: h.ID, Bank: h.Bank, ReadBy: h.ReadBy, MIME: h.MIME, Separator: h.Separator, Spreadsheet: h.Spreadsheet, Header: h.Header,
		})}
		for _, l := range lines {
			if l.Done != nil && l.Done.Stands(h.Taken.IsZero(), l.Done.State == "new") {
				f.Lines = append(f.Lines, importtrail.Line{ID: l.Done.TransactionID, Says: l.Done.Says()})
			}
		}
		out = append(out, f)
	}
	return slices.DeleteFunc(out, func(f importtrail.File) bool { return of[f.AccountID] < least }), nil
}

func earlierFiles(r kernel.Reader, importID string) ([]importtrail.File, error) {
	text, ok, err := kernel.Value(r, kernel.Values, staging.TrailPrefix+importID)
	if err != nil || !ok || text == "" {
		return nil, err
	}
	trail, err := staging.ReadTrail(text)
	return trail.Files(importID), err
}

func importValue(r kernel.Reader, name string, to any) error {
	text, ok, err := kernel.Value(r, kernel.Values, name)
	if err != nil || !ok || text == "" {
		return err
	}
	if err := json.Unmarshal([]byte(text), to); err != nil {
		return fmt.Errorf("kernelread: decode %q: %w", name, err)
	}
	return nil
}

// Gone reads what is left of a transaction that no longer exists, for importtrail.Follow.
func Gone(r kernel.Reader) func(id string) (importtrail.Gone, bool, error) {
	return func(id string) (importtrail.Gone, bool, error) {
		text, ok, err := kernel.Value(r, kernel.Values, importtrail.Name(id))
		if err != nil || !ok || text == "" {
			return importtrail.Gone{}, false, err
		}
		g, err := importtrail.Read(text)
		return g, err == nil, err
	}
}

// bookedTwice returns the pairs of transactions that two files booked for one line of the bank.
func bookedTwice(r kernel.Reader) ([][2]string, error) {
	files, err := ImportedFiles(r)
	if err != nil || len(files) == 0 {
		return nil, err
	}
	now, err := StandsFor(r)
	if err != nil {
		return nil, err
	}
	return importtrail.Twice(files, now)
}

// StandsFor returns a function that says which transaction stands for one now, or "" when it is gone.
// besides are transactions that count as there although they are gone.
func StandsFor(r kernel.Reader, besides ...string) (func(id string) (string, error), error) {
	there := map[string]bool{}
	for _, id := range besides {
		there[id] = true
	}
	if err := kernel.EachRef(r, kernel.Transactions, func(t *domain.Transaction) error {
		there[t.ID] = true
		return nil
	}); err != nil {
		return nil, err
	}
	kept := Gone(r)
	return func(id string) (string, error) {
		now, _, _, err := importtrail.Follow(id, func(id string) bool { return there[id] }, kept)
		return now, err
	}, nil
}

// onlyElsewhere returns a function that says whether only a file of another account has a transaction, as
// dedupe.Books.Elsewhere wants it. The files are read when it is asked for the first time: few
// households have two transfers that raise the question.
func onlyElsewhere(r kernel.Reader) func(domain.Transaction) (bool, error) {
	type place struct{ id, account string }
	var listed map[place]bool // the transactions on a file of an account
	var of map[string]bool    // the imports whose account is known
	read := func() error {
		files, err := importedFiles(r, 1)
		if err != nil {
			return err
		}
		now, err := StandsFor(r)
		if err != nil {
			return err
		}
		listed, of = map[place]bool{}, map[string]bool{}
		for _, f := range files {
			of[f.ID] = true
			for _, l := range f.Lines {
				id, err := now(l.ID)
				if err != nil {
					return err
				}
				listed[place{id, f.AccountID}] = true
			}
		}
		return nil
	}
	return func(t domain.Transaction) (bool, error) {
		if listed == nil {
			if err := read(); err != nil {
				return false, err
			}
		}
		return of[t.SourceDocID] && !listed[place{t.ID, t.AccountID}], nil
	}
}
