// SPDX-License-Identifier: MIT

package holdings

import (
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

// Column is what a column of a list of holdings has.
type Column string

// The columns that can be used. The cost of all shares and of one are never taken for each other.
const (
	Unused       Column = "unused"
	TickerColumn Column = "ticker"
	NameColumn   Column = "name"
	SharesColumn Column = "shares"
	PriceColumn  Column = "price"
	CostColumn   Column = "cost"
	EachColumn   Column = "costPerShare"
	KindColumn   Column = "class"
	SectorColumn Column = "industry"
	RegionColumn Column = "region"
	MoneyColumn  Column = "currency"

	// unclear is a column that has a cost, but does not say whether it is that of one share.
	unclear Column = "?"
)

// headings are the names brokers give their columns, in whole. A name that only resembles one of
// them, such as "last price change", is not used.
var headings = map[Column][]string{
	TickerColumn: {"symbol", "ticker", "ticker symbol", "symbol cusip", "stock symbol", "instrument"},
	NameColumn:   {"name", "description", "security", "security name", "security description", "fund name", "fund", "holding", "investment", "investment name", "company", "company name"},
	SharesColumn: {"shares", "quantity", "qty", "qty quantity", "units", "number of shares", "share balance", "position", "balance shares"},
	CostColumn:   {"cost basis", "cost basis total", "total cost basis", "total cost", "book value", "book cost", "total book cost", "cost basis money"},
	EachColumn: {"average cost basis", "average cost", "avg cost", "avg cost basis", "average cost per share", "cost per share", "cost share", "cost basis share", "cost basis per share",
		"unit cost", "average price", "avg price", "purchase price", "cost price", "average cost share", "price paid"},
	PriceColumn: {"price", "last price", "current price", "market price", "share price", "price per share", "price share", "closing price", "close price", "close", "last", "nav",
		"mark", "mark price", "unit price"},
	KindColumn:   {"asset class", "class", "asset type", "security type", "type", "category"},
	SectorColumn: {"sector", "industry"},
	RegionColumn: {"region", "country", "geography"},
	MoneyColumn:  {"currency", "currency code", "ccy"},
	unclear:      {"cost"},
}

func columnOf(text string) Column {
	name := heading(text)
	for column, names := range headings {
		if slices.Contains(names, name) {
			return column
		}
	}
	return Unused
}

// accountParts are the words that brokers such as Fidelity have in a column "Type" for the part of the
// account that a holding is held in. They say nothing about what the holding is.
var accountParts = []string{"cash", "margin", "short", "cash account", "margin account"}

// ofAccount reports whether a column that is only called "Type" names parts of the account: none of its
// values is anything else. Beside kinds such as "Stock", "Cash" is a kind as well.
func ofAccount(title string, lines []line, column int) bool {
	return heading(title) == "type" && !slices.ContainsFunc(lines, func(l line) bool {
		value := heading(l.cell(column))
		return !isBlank(l.cell(column)) && value != "" && !slices.Contains(accountParts, value)
	})
}

// Row is a holding as a list has it. nil is what the list does not say.
type Row struct {
	// Lines are the lines it is on, counted from 1.
	Lines                              []int
	Ticker, Name, Kind, Sector, Region string
	Shares                             quantity.Decimal
	Cost                               *int64
	Price                              *quantity.Decimal
	// Option says that the list calls it an option. It has no price then, and a cost only from a column
	// with that of all of it: lists quote options for one share or for one contract, and do not say which.
	Option bool
	// each says that the cost was worked out from that of one share.
	each bool
}

// key is what makes two rows the same holding. The ticker of an option is often that of the shares it
// is about, so its name comes first.
func (r Row) key() string {
	if r.Option {
		return optionKey(r.Ticker, r.Name)
	}
	return keyOf(r.Ticker, r.Name)
}

func optionKey(ticker, name string) string { return "option " + heading(cmpOr(name, ticker)) }

// withoutQuote leaves out what may be for one share and not for one contract.
func (r *Row) withoutQuote() {
	r.Price = nil
	if r.each {
		r.Cost = nil
	}
}

func keyOf(ticker, name string) string {
	if ticker = strings.ToLower(strings.TrimSpace(ticker)); ticker != "" {
		return "ticker " + ticker
	}
	return "name " + heading(name)
}

// Reason says why a line is not used.
type Reason string

// The reasons.
const (
	ByChoice      Reason = "choice"
	NoName        Reason = "noName"
	NoShares      Reason = "noShares"
	NotANumber    Reason = "number"
	TotalLine     Reason = "total"
	OtherCurrency Reason = "currency"
	// Twice is a holding with two different prices, or one that fits several of the account.
	Twice Reason = "twice"
)

// LeftOut is a line that is not used. Text is the cell that cannot be read or does not fit.
type LeftOut struct {
	Line   int
	Name   string
	Reason Reason
	Text   string
}

// List is what a list of holdings says.
type List struct {
	units currency.Units // what the household counts amounts in

	Rows    []Row
	LeftOut []LeftOut
	// Titles are the names of the columns, nil when it has none. Samples are the first value of each
	// column, and Columns what each is used for.
	Titles, Samples []string
	Columns         []Column
	// Unsure means that somebody has to say what the columns in Doubt are. There are no rows then.
	Unsure bool
	Doubt  []int
}

// ReadList reads a list of holdings in an account of a currency. Rows of the same holding are added
// up. columns are the ones somebody has decided about, by their place, and leave the lines to leave
// out. A column that cannot be told from its title is asked for and never guessed, and a number that
// can be read in two ways is not read.
func ReadList(text, code string, units currency.Units, columns map[int]Column, leave []int) (List, error) {
	lines, err := readTable(text)
	if err != nil {
		return List{}, err
	}
	list := List{units: units}
	if first, found := headingLine(lines); found {
		list.Titles, lines = lines[first].cells, lines[first+1:]
	}
	list.place(lines, columns)
	if list.Unsure {
		return list, nil
	}
	decimal := separatorsOf(list.numbers(lines))
	for _, l := range lines {
		row, left, err := list.row(l, decimal, code, units.Decimals(code))
		if err != nil {
			return List{}, err
		}
		if slices.Contains(leave, l.number) {
			left = &LeftOut{Line: l.number, Name: cmpOr(row.Name, row.Ticker, strings.Join(l.cells, " ")), Reason: ByChoice}
		}
		if left != nil {
			list.LeftOut = append(list.LeftOut, *left)
			continue
		}
		list.Rows = append(list.Rows, row)
	}
	return list, list.addUp()
}

// headingLine finds the line with the names of the columns. Files often have a title above it.
func headingLine(lines []line) (at int, found bool) {
	at = slices.IndexFunc(lines, func(l line) bool {
		identity, shares := false, false
		for _, cell := range l.cells {
			switch columnOf(cell) {
			case TickerColumn, NameColumn:
				identity = true
			case SharesColumn:
				shares = true
			}
		}
		return identity && shares
	})
	return max(at, 0), at >= 0
}

// place finds out what each column is, and which of them somebody has to decide about.
func (l *List) place(lines []line, chosen map[int]Column) {
	width := len(l.Titles)
	for _, row := range lines {
		width = max(width, len(row.cells))
	}
	at := map[Column][]int{}
	for i := range width {
		column, decided := chosen[i]
		if !decided {
			title := line{cells: l.Titles}.cell(i)
			if column = columnOf(title); column == KindColumn && ofAccount(title, lines, i) {
				column = Unused
			}
		}
		at[column] = append(at[column], i)
		if column == unclear {
			column = Unused
		}
		l.Columns = append(l.Columns, column)
		sample := slices.IndexFunc(lines, func(row line) bool { return row.cell(i) != "" })
		l.Samples = append(l.Samples, "")
		if sample >= 0 {
			l.Samples[i] = lines[sample].cell(i)
		}
	}
	l.Doubt = slices.Clone(at[unclear])
	for column, places := range at {
		if column != Unused && column != unclear && len(places) > 1 {
			l.Doubt = append(l.Doubt, places...)
		}
	}
	if len(at[SharesColumn]) == 0 || len(at[TickerColumn])+len(at[NameColumn]) == 0 {
		for _, i := range at[Unused] {
			if _, decided := chosen[i]; !decided {
				l.Doubt = append(l.Doubt, i)
			}
		}
		l.Unsure = true
	}
	slices.Sort(l.Doubt)
	l.Unsure = l.Unsure || len(l.Doubt) > 0
}

// numbers returns the text of all cells that have a number.
func (l *List) numbers(lines []line) []string {
	var out []string
	for i, column := range l.Columns {
		if slices.Contains([]Column{SharesColumn, CostColumn, EachColumn, PriceColumn}, column) {
			for _, row := range lines {
				out = append(out, row.cell(i))
			}
		}
	}
	return out
}

func (l *List) text(from line, column Column) string {
	return from.cell(slices.Index(l.Columns, column))
}

// row reads one line, or says why it is left out.
func (l *List) row(from line, decimal, code string, decimals int) (Row, *LeftOut, error) {
	row := Row{
		Lines: []int{from.number}, Ticker: strings.ToUpper(l.text(from, TickerColumn)), Name: l.text(from, NameColumn),
		Kind: l.text(from, KindColumn), Sector: l.text(from, SectorColumn), Region: l.text(from, RegionColumn),
	}
	row.Option = isOption(row.Kind)
	if isBlank(row.Ticker) {
		row.Ticker = ""
	}
	leave := func(reason Reason, text string) (Row, *LeftOut, error) {
		return Row{}, &LeftOut{Line: from.number, Name: cmpOr(row.Name, row.Ticker, strings.Join(from.cells, " ")), Reason: reason, Text: text}, nil
	}
	if isTotal(row.Ticker) || row.Ticker == "" && isTotal(row.Name) {
		return leave(TotalLine, "")
	}
	numbers := map[Column]*quantity.Decimal{}
	for _, column := range []Column{SharesColumn, CostColumn, EachColumn, PriceColumn} {
		number, known, ok := numberOf(l.text(from, column), decimal)
		if !ok {
			return leave(NotANumber, l.text(from, column))
		}
		if known {
			numbers[column] = &number
		}
	}
	shares, cost, each := numbers[SharesColumn], numbers[CostColumn], numbers[EachColumn]
	other := strings.ToUpper(l.text(from, MoneyColumn))
	switch {
	case shares == nil || *shares == 0:
		return leave(NoShares, "")
	case row.Ticker == "" && heading(row.Name) == "":
		return leave(NoName, "")
	case *shares < 0:
		return leave(NotANumber, l.text(from, SharesColumn)) // sold without having them
	case !isBlank(other) && other != code:
		return leave(OtherCurrency, other)
	}
	for _, column := range []Column{CostColumn, EachColumn, PriceColumn} {
		if number := numbers[column]; number != nil && *number < 0 {
			return leave(NotANumber, l.text(from, column))
		}
	}
	row.Shares, row.Price = *shares, numbers[PriceColumn]
	var paid int64
	var err error
	switch {
	case cost != nil:
		paid, err = cost.Minor(decimals)
	case each != nil:
		paid, err = quantity.Value(*shares, *each, decimals)
	default:
		if row.Option {
			row.withoutQuote()
		}
		return row, nil, nil
	}
	row.Cost, row.each = &paid, cost == nil
	if err != nil {
		return row, nil, fmt.Errorf("line %d: %w", from.number, err)
	}
	if row.Option {
		row.withoutQuote()
	}
	return row, nil, nil
}

// isOption reads the word a list has for what sort of thing a holding is.
func isOption(kind string) bool {
	return slices.ContainsFunc(strings.Fields(heading(kind)), func(word string) bool { return word == "option" || word == "options" })
}

func cmpOr(texts ...string) string {
	for _, text := range texts {
		if strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}

func isTotal(text string) bool {
	words := strings.Fields(heading(text))
	return len(words) > 0 && (words[0] == "total" || words[len(words)-1] == "total" || words[len(words)-1] == "totals")
}

// addUp puts the rows of one holding together. A cost that is missing in one of them makes the whole
// unknown, and two prices for the same share cannot both be right.
func (l *List) addUp() error {
	var rows []Row
	at, wrong := map[string]int{}, map[string]bool{}
	for _, row := range l.Rows {
		i, again := at[row.key()]
		if !again {
			at[row.key()] = len(rows)
			rows = append(rows, row)
			continue
		}
		have := &rows[i]
		have.Lines = append(have.Lines, row.Lines...)
		if have.Price != nil && row.Price != nil && *have.Price != *row.Price {
			wrong[row.key()] = true
		}
		if have.Price == nil {
			have.Price = row.Price
		}
		var err error
		if have.Shares, err = have.Shares.Add(row.Shares); err != nil {
			return fmt.Errorf("line %d: %w", row.Lines[0], err)
		}
		if have.Cost == nil || row.Cost == nil {
			have.Cost = nil
			continue
		}
		cost, err := money.Add(*have.Cost, *row.Cost)
		if err != nil {
			return fmt.Errorf("line %d: %w", row.Lines[0], err)
		}
		have.Cost = &cost
	}
	l.Rows = slices.DeleteFunc(rows, func(row Row) bool {
		if wrong[row.key()] {
			l.LeftOut = append(l.LeftOut, LeftOut{Line: row.Lines[0], Name: cmpOr(row.Name, row.Ticker), Reason: Twice})
		}
		return wrong[row.key()]
	})
	return nil
}
