// SPDX-License-Identifier: MIT

package documents

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/docfile"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ofx"
	"github.com/monstercameron/CashFlux/internal/statement"
)

// limits are what Read accepts. A year of a busy account has some two thousand lines.
var limits = Limits{Bytes: 10 * docfile.MB, Lines: 5000, Files: 10}

func (s service) Read(ctx context.Context, importID string, file File) (Outcome, error) {
	if file.FileID != "" {
		stored, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (domain.Artifact, error) {
			return kernel.Require(r, kernel.Artifacts, file.FileID)
		})
		if err != nil {
			return Outcome{}, err
		}
		file.Name, file.MIME, file.Data, file.Keep = stored.Name, stored.MIME, stored.Bytes, false
	}
	if int64(len(file.Data)) > limits.Bytes {
		return Outcome{}, refuse("file", ProblemSize, file.Name, limits.Bytes)
	}
	file.MIME = mimeOf(file)
	var units currency.Units
	code, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (code string, err error) {
		if units, err = kernelread.Units(r); err != nil {
			return "", err
		}
		return currencyFor(r, file)
	})
	if err != nil {
		return Outcome{}, err
	}
	parts, unread, err := split(file, code, units)
	if err != nil {
		return Outcome{}, err
	}
	if err := ctx.Err(); err != nil {
		return Outcome{}, err
	}
	out := Outcome{ImportID: importID, NeedsService: unread, Others: len(parts) - 1, Sheets: parts[0].Sheet != "" && parts[0].Part == ""}
	out.Receipt, err = s.do(ctx, "documents.read", func(tx *kernel.Tx) error {
		if before, ok, err := readHead(tx, importID); err != nil {
			return err
		} else if ok && !before.Unread {
			return refuse("", ProblemFinished)
		}
		known, others, err := alreadyRead(tx, importID, parts[0].Sum)
		if err != nil {
			return err
		}
		if known != nil {
			out.Others = others
			out.ImportID, out.Known, out.Finished, out.NeedsService = known.ID, known.Begun, known.finished(), known.Unread
			if known.finished() {
				out.Known = known.Added
			}
			return nil
		}
		return begin(tx, importID, file, parts)
	})
	if err != nil {
		return Outcome{}, err
	}
	if parts[0].Held && !out.NeedsService && out.Known.IsZero() {
		out.ServiceToo = s.canAsk(ctx, importID)
	}
	return out, nil
}

// mimeOf is the kind of a file. A browser on Windows does not always know that of a PDF.
func mimeOf(file File) string {
	switch {
	case bytes.HasPrefix(file.Data, []byte("%PDF")):
		return "application/pdf"
	case file.MIME == "" && len(file.Data) > 0:
		return docfile.Picture(file.Data)
	}
	return file.MIME
}

// currencyFor is the currency of a receipt that names none: that of the payment or the account it is
// for, else that of the household.
func currencyFor(r kernel.Reader, file File) (string, error) {
	if file.TransactionID != "" {
		t, err := kernel.Require(r, kernel.Transactions, file.TransactionID)
		return t.Amount.Currency, err
	}
	if a, ok, err := kernel.Get(r, kernel.Accounts, file.AccountID); err != nil || ok {
		return a.Currency, err
	}
	household, err := kernelread.Rules(r)
	return household.Currency, err
}

// alreadyRead returns the import that had the same contents and how many more there are, for the other
// accounts of the file. Those that were taken back do not count.
func alreadyRead(r kernel.Reader, importID, sum string) (first *head, others int, err error) {
	all, _, err := heads(r)
	if err != nil {
		return nil, 0, err
	}
	for _, h := range all {
		switch {
		case h.ID == importID || h.Sum != sum || !h.Taken.IsZero():
		case first == nil:
			first = &h
		default:
			others++
		}
	}
	return first, others, nil
}

// begin stores what was read as unfinished imports, one for each account in the file.
func begin(tx *kernel.Tx, importID string, file File, parts []*imported) error {
	fileID := file.FileID
	if file.Keep {
		var err error
		if fileID, err = keepCopy(tx, importID, file); err != nil {
			return err
		}
	}
	for _, in := range parts {
		in.File, in.MIME, in.FileID, in.Begun, in.For = strings.TrimSpace(file.Name), file.MIME, fileID, tx.Now(), file.AccountID
	}
	return storeParts(tx, importID, parts, file.AccountID)
}

// storeParts stores the accounts of a file as one import each, the first one under the given id. chosen is the
// account that a person said the file is for.
func storeParts(tx *kernel.Tx, importID string, parts []*imported, chosen string) error {
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	named := map[string]int{}
	for _, in := range parts {
		in.Part = called(in.Part)
		named[in.Part]++
	}
	for i, in := range parts {
		in.Alike = in.Part != "" && named[in.Part] > 1
		in.ID = importID
		if i > 0 {
			in.ID += "-" + strconv.Itoa(i+1)
		}
		if in.Kind == Statement {
			if in.AccountID, err = accountOf(tx, accounts, in, chosen, len(parts) == 1 || len(named) == 1 && in.Part == ""); err != nil {
				return err
			}
		}
		if err := in.useFormat(tx); err != nil {
			return err
		}
		if err := in.save(tx); err != nil {
			return err
		}
	}
	return nil
}

// accountOf finds the account a file is for: the one a person chose, or the one its number or name
// stood for before, or the only one with those last digits. A worksheet that is called like an account is for
// that one. alone says that the file names no accounts.
func accountOf(r kernel.Reader, accounts []domain.Account, in *imported, chosen string, alone bool) (string, error) {
	usable := func(id string) bool {
		return slices.ContainsFunc(accounts, func(a domain.Account) bool { return a.ID == id && !a.Archived })
	}
	if at := slices.IndexFunc(accounts, func(a domain.Account) bool { return !a.Archived && in.Sheet != "" && words(a.Name) == words(in.Sheet) }); alone && at >= 0 {
		return accounts[at].ID, nil
	}
	if chosen != "" && alone {
		if !usable(chosen) {
			return "", fmt.Errorf("%w: account %q", kernel.ErrNotFound, chosen)
		}
		return chosen, nil
	}
	if in.Part == "" || in.Alike {
		return "", nil
	}
	var fits []string
	for _, a := range accounts {
		digits := a.MaskDigits()
		if !a.Archived && (words(a.Name) == in.Part || len(digits) == 4 && strings.HasSuffix(in.Part, digits)) {
			fits = append(fits, a.ID)
		}
	}
	before, _, err := kernel.Value(r, kernel.Values, partName(in.Part))
	switch {
	case err != nil || len(fits) > 1: // two of them fit
		return "", err
	case usable(before):
		return before, nil
	case len(fits) == 1:
		return fits[0], nil
	}
	return "", nil
}

// partName is where the account is kept that a file calls by this name.
func partName(part string) string { return "cashflux:import-account:" + part }

// called is what is kept of the name or number that a file has for an account: of a number only the last
// four digits, as an account shows them. What is kept goes into exports and to other devices, and a
// number of an account could be found from a hash of it by trying them all.
func called(part string) string {
	var digits []rune
	rest := strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			digits = append(digits, r)
			return ' '
		}
		return r
	}, part)
	if len(digits) <= 4 {
		return words(part)
	}
	return strings.TrimSpace(words(rest) + " " + string(digits[len(digits)-4:]))
}

func keepCopy(tx *kernel.Tx, importID string, file File) (string, error) {
	name := strings.TrimSpace(file.Name)
	if name == "" {
		name = "import.txt"
	}
	checked, err := docfile.Check(name, file.MIME, file.Data)
	if err != nil {
		return "", refuse("file", ProblemKind, file.Name)
	}
	id := importID + "-file"
	return id, kernel.Put(tx, kernel.Artifacts, domain.Artifact{
		ID: id, Name: name, Kind: checked.Kind, MIME: checked.MIME, Size: len(file.Data), Bytes: file.Data, CreatedAt: tx.Now(),
	})
}

func problemOf(err error) string {
	for kind, code := range map[error]string{
		statement.ErrEmpty: ProblemEmpty, statement.ErrDamaged: ProblemDamaged, statement.ErrLocked: ProblemLocked,
		statement.ErrHoldings: ProblemHoldings, statement.ErrBackup: ProblemBackup,
	} {
		if errors.Is(err, kind) {
			return code
		}
	}
	return ProblemKind
}

func dayOrZero(s string) time.Time {
	t, err := ofx.ParseDay(s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// fromBank is the import of one account of an OFX file.
func fromBank(base head, account ofx.Statement) *imported {
	in := &imported{head: base}
	in.Bank, in.Part, in.Currency = true, account.AccountID, account.Currency
	in.Begin, in.Until = dayOrZero(account.Start), dayOrZero(account.End)
	in.EndRaw = account.Balance
	for i, t := range account.Transactions {
		raw := t.Raw
		t.Raw = ""
		in.lines = append(in.lines, line{ID: strconv.Itoa(i + 1), Number: i + 1, Raw: raw, Bank: &t})
	}
	return in
}

// byAccount is a table as one import, or one for each account when a column says which it is: the
// lines of two accounts must never be booked in one.
func byAccount(base head, source statement.Source) []*imported {
	column := statement.LayoutOf(source.Header).Account
	parts := map[string]*imported{}
	var order []string
	changes, last := 0, ""
	for i, l := range source.Lines {
		part, cut := "", source.CutOff && i == len(source.Lines)-1
		switch {
		case cut && i > 0 && column >= len(l.Cells)-1:
			part = last // It ends before it says all of its account.
		case column >= 0 && column < len(l.Cells):
			part = l.Cells[column]
		}
		if i > 0 && part != last {
			changes++
		}
		last = part
		in := parts[part]
		if in == nil {
			in = &imported{head: base}
			in.Part, in.Header, in.Separator, in.Spreadsheet = part, source.Header, source.Separator, source.Spreadsheet
			in.Last, in.LastDayFirst, in.Shown = source.Last, source.LastDayFirst, source.Shown
			in.From1904, in.Sheet = source.From1904, source.Sheet
			parts[part] = in
			order = append(order, part)
		}
		raw := l.Raw
		if part != "" {
			raw = strings.Replace(raw, part, called(part), 1)
		}
		in.lines = append(in.lines, line{ID: strconv.Itoa(l.Number), Number: l.Number, Raw: raw, Section: l.Section})
		if cut {
			in.CutLine = l.Number
		}
	}
	out := make([]*imported, len(order))
	for i, part := range order {
		out[i] = parts[part]
		// When one account follows the other, only the last one is not whole.
		out[i].Cut = source.CutOff && (i == len(order)-1 || changes >= len(order))
	}
	out[0].Omitted = named(source.Omitted)
	if len(out) == 1 && source.Start+source.End != "" {
		out[0].StartRaw, out[0].EndRaw, out[0].Printed = source.Start, source.End, true
	}
	return out
}

// format is how files of one kind are read for an account, as a person said it once.
type format struct {
	Columns *statement.Layout       `json:"columns,omitempty"`
	Answers map[QuestionKind]string `json:"answers,omitempty"`
}

func (in *imported) formatName() string {
	kind := "table"
	if in.Bank {
		kind = "bank"
	}
	return "cashflux:import-format:" + in.AccountID + ":" + hash(append([]string{kind, string(in.Separator)}, in.Header...)...)
}

// useFormat fills in what a person said about such a file before. What they said about this one stays.
func (in *imported) useFormat(r kernel.Reader) error {
	// A service is told how to write days and amounts, so there is nothing to remember about its lines.
	if in.AccountID == "" || in.Unread || in.Kind != Statement || in.ReadBy != "" {
		return nil
	}
	var f format
	if ok, err := readJSON(r, in.formatName(), &f); err != nil || !ok {
		return err
	}
	if in.Columns == nil {
		in.Columns = f.Columns
	}
	answers := maps.Clone(f.Answers)
	if answers == nil {
		answers = map[QuestionKind]string{}
	}
	maps.Copy(answers, in.Answers)
	in.Answers = answers
	return nil
}

// keepFormat remembers how the file was read, and for which account.
func (in *imported) keepFormat(tx *kernel.Tx) error {
	if in.Part != "" && !in.Alike {
		if err := kernel.SetValue(tx, kernel.Values, partName(in.Part), in.AccountID); err != nil {
			return err
		}
	}
	if in.ReadBy != "" {
		return nil
	}
	answers := maps.Clone(in.Answers)
	delete(answers, QuestionEnd) // The next file may end too early as well.
	if in.Columns == nil && len(answers) == 0 {
		return nil
	}
	return writeJSON(tx, in.formatName(), format{Columns: in.Columns, Answers: answers})
}
