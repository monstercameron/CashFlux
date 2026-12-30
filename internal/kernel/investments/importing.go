// SPDX-License-Identifier: MIT

package investments

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// imported is what an import would do, as records and as the page shows it.
type imported struct {
	ImportPreview
	put  []domain.Holding
	gone []string
}

// readImport works out what a table changes. Its Stamp stands for every record that would be written
// or deleted, and for the lines that are left out.
func (b *books) readImport(file Import) (imported, error) {
	account, ok := b.account(file.AccountID)
	switch {
	case file.AccountID == "":
		return imported{}, problem("account", ProblemMissing)
	case !ok:
		return imported{}, notFound(kernel.Accounts, file.AccountID)
	}
	c := checks{today: b.today}
	c.day("day", file.Day)
	columns := map[int]holdings.Column{}
	for i, use := range file.Columns {
		if !slices.Contains(ColumnUses(), use) {
			c.Add("columns", ProblemRange)
		}
		columns[i] = holdings.Column(use)
	}
	if err := c.Err(); err != nil {
		return imported{}, err
	}
	list, err := holdings.ReadList(file.Table, account.Currency, b.rates.TwoDecimals, columns, file.LeaveOut)
	if errors.Is(err, holdings.ErrEmpty) || errors.Is(err, holdings.ErrTooLong) {
		return imported{}, problem("table", ProblemTable)
	}
	if err != nil {
		return imported{}, tooLarge(err)
	}
	out := imported{ImportPreview: ImportPreview{Unsure: list.Unsure, Columns: columnsOf(list)}}
	if !list.Unsure {
		if err := b.planImport(&out, file, account, list); err != nil {
			return imported{}, err
		}
	}
	return out, out.sign(file)
}

func columnsOf(list holdings.List) []Column {
	out := make([]Column, len(list.Columns))
	for i, use := range list.Columns {
		out[i] = Column{Index: i, Use: ColumnUse(use), Unsure: slices.Contains(list.Doubt, i)}
		if i < len(list.Titles) {
			out[i].Title = list.Titles[i]
		}
		if i < len(list.Samples) {
			out[i].Sample = list.Samples[i]
		}
	}
	return out
}

func (b *books) planImport(out *imported, file Import, account domain.Account, list holdings.List) error {
	var have []domain.Holding
	for _, h := range b.heldIn([]domain.Account{account}) {
		if h.unclear {
			return problem("currency", ProblemUnclear)
		}
		if h.wrong {
			return problem("shares", ProblemWrong, h.title())
		}
		// Compared by what the words mean: a file with "Equity" does not change a holding in stocks.
		stored := h.Holding
		stored.AssetClass = string(h.class())
		have = append(have, stored)
	}
	for i := range list.Rows {
		class := classOf(list.Rows[i].Kind)
		if class == OtherClass {
			class = Unsorted // "ETF" says nothing about what it holds
		}
		list.Rows[i].Kind = string(class)
	}
	steps, missing, leftOut, err := holdings.Plan(have, list, account.Currency, dayOf(file.Day), file.NotSplitIDs...)
	if err != nil {
		return tooLarge(err)
	}
	for i, step := range steps {
		if err := out.take(i, step, file, account, b.rates.TwoDecimals); err != nil {
			return err
		}
	}
	for _, h := range missing {
		before, err := amountsOf(h, account, b.rates.TwoDecimals)
		if err != nil {
			return err
		}
		out.Missing = append(out.Missing, ImportRow{HoldingID: h.ID, Name: h.Name, Ticker: h.Ticker, Before: before})
	}
	for _, id := range file.GoneIDs {
		if _, err := b.holding(id); err != nil {
			continue // it is gone already
		}
		if !slices.ContainsFunc(missing, func(h domain.Holding) bool { return h.ID == id }) {
			return notFound(kernel.Holdings, id)
		}
		if !slices.Contains(out.gone, id) {
			out.gone = append(out.gone, id)
		}
	}
	for _, line := range append(slices.Clone(list.LeftOut), leftOut...) {
		out.LeftOut = append(out.LeftOut, SkippedLine{Line: line.Line, Name: line.Name, Text: line.Text, Reason: SkipReason(line.Reason)})
	}
	slices.SortStableFunc(out.LeftOut, func(x, y SkippedLine) int { return cmp.Compare(x.Line, y.Line) })
	out.Count = len(out.New) + len(out.Changed) + len(out.gone)
	return nil
}

// take adds what one step does to the preview, and to what is written.
func (out *imported) take(i int, step holdings.Step, file Import, account domain.Account, units currency.Units) error {
	after := step.After
	if step.Before == nil {
		after.ID, after.AccountID = file.ID+"-"+strconv.Itoa(i+1), account.ID
	}
	row := ImportRow{Line: step.Row.Lines[0], Lines: step.Row.Lines, Name: after.Name, Ticker: after.Ticker}
	var err error
	if row.After, err = amountsOf(after, account, units); err != nil {
		return tooLarge(err)
	}
	if step.Before == nil {
		out.New, out.put = append(out.New, row), append(out.put, after)
		return nil
	}
	row.HoldingID = step.Before.ID
	if row.Before, err = amountsOf(*step.Before, account, units); err != nil {
		return err
	}
	if step.Same {
		out.Same = append(out.Same, row)
		return nil
	}
	if row.Split = step.Split; !row.Split || slices.Contains(file.NotSplitIDs, row.HoldingID) {
		row.Fewer = max(row.Before.Shares-row.After.Shares, 0)
	}
	out.Changed, out.put = append(out.Changed, row), append(out.put, after)
	return nil
}

func amountsOf(h domain.Holding, account domain.Account, units currency.Units) (*Amounts, error) {
	read, err := newHeld(h, account, units)
	if err != nil {
		return nil, err
	}
	out := &Amounts{Shares: Decimal(read.Position.Shares), Price: priceOf(read.Position),
		Name: h.Name, Ticker: h.Ticker, Class: read.class(), Industry: h.Sector, Region: h.Region}
	if read.Cost != nil {
		out.Cost = amountOf(*read.Cost, read.Position.Currency)
	}
	return out, nil
}

// sign makes the Stamp.
func (out *imported) sign(file Import) error {
	raw, err := json.Marshal(struct {
		ID, AccountID string
		Unsure        bool
		Put           []domain.Holding
		Gone          []string
		LeftOut       []SkippedLine
	}{file.ID, file.AccountID, out.Unsure, out.put, out.gone, out.LeftOut})
	if err != nil {
		return fmt.Errorf("investments: sign an import: %w", err)
	}
	sum := sha256.Sum256(raw)
	out.Stamp = kernel.Stamp(hex.EncodeToString(sum[:16]))
	return nil
}

func (p plan) importFile(file Import) error {
	result, err := p.readImport(file)
	switch {
	case err != nil:
		return err
	case result.Unsure:
		return problem("columns", ProblemColumns)
	case result.Count == 0:
		return nil // sent twice, or somebody else did the same
	case result.Stamp != file.Stamp:
		return fmt.Errorf("%w: the import would do something else", kernel.ErrConflict)
	}
	for _, holding := range result.put {
		if err := kernel.Put(p.tx, kernel.Holdings, holding); err != nil {
			return err
		}
	}
	for _, row := range result.Changed {
		if row.Split && !slices.Contains(file.NotSplitIDs, row.HoldingID) {
			if err := p.splitAfterSales(row.HoldingID); err != nil {
				return err
			}
		}
	}
	for _, id := range result.gone {
		if _, err := kernel.Delete(p.tx, kernel.Holdings, id); err != nil {
			return err
		}
	}
	return nil
}
