// SPDX-License-Identifier: MIT

// Package orderimport parses a retailer's own order-history export (TX4) into a
// structured order list and matches those orders to the card transactions that
// paid for them. It is local-first and pure: no network, no scraping, no
// syscall/js — the two inputs are a privacy-export CSV and a copy-paste of the
// orders page, both fed in as strings, and it unit-tests on native Go.
//
// The flagship retailer is Amazon (Amazon retired the self-serve order-report
// CSV in 2023, so the dependable local inputs are the "Request My Data" privacy
// export — Retail.OrderHistory.*.csv — and a paste from the orders page). Column
// names in the privacy export drift, so ParseRetailCSV maps headers by FUZZY
// match rather than fixed position; ParseOrdersPaste reads the semi-structured
// page text leniently, best-effort. Other retailers land later as new parsers
// against the same Order shape.
package orderimport

import (
	"encoding/csv"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/amountmath"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Item is one line of an order: a product name and its per-unit price and
// quantity. Prices are integer minor units. Below zero it is a voucher or a discount.
type Item struct {
	Name      string
	UnitMinor int64
	Qty       int
}

// LineTotalMinor returns the item's extended cost (unit price × quantity).
func (it Item) LineTotalMinor() int64 {
	q := it.Qty
	if q <= 0 {
		q = 1
	}
	return it.UnitMinor * int64(q)
}

// Order is one parsed purchase: a stable order id, its date, the grand total the
// buyer owed (positive minor units), the currency, and the line items. Items may
// be empty for a paste that only exposed the order total.
type Order struct {
	ID         string
	Date       time.Time
	TotalMinor int64
	Currency   string
	Items      []Item
}

// ItemsSubtotalMinor sums the extended cost of every line item. When it differs
// from TotalMinor the gap is tax, shipping, gift-card credit, or a promo — the
// caller states that drift plainly (never hides it).
func (o Order) ItemsSubtotalMinor() int64 {
	var sum int64
	for _, it := range o.Items {
		sum += it.LineTotalMinor()
	}
	return sum
}

// readAmount reads the first amount in a text such as "$45.99", "45,99 €" or "TOTAL $1,234.50", in the
// decimals that the household counts its currency in. ok is false when there is none or it cannot be read for certain.
func readAmount(s, code string, units currency.Units) (minor int64, ok bool) {
	start := strings.IndexFunc(s, func(r rune) bool { return r >= '0' && r <= '9' })
	if start < 0 {
		return 0, false
	}
	if start > 0 && (s[start-1] == '.' || s[start-1] == ',') {
		start--
	}
	end := strings.LastIndexFunc(s, func(r rune) bool { return r >= '0' && r <= '9' }) + 1
	minor, err := amountmath.Read(s[start:end], units.Decimals(code), amountmath.Separators{})
	if err != nil || (money.Money{Amount: minor}).ExceedsMax() {
		return 0, false
	}
	before := s[:start]
	if strings.HasSuffix(strings.TrimRight(before, "$€£¥ "), "-") || strings.Contains(before, "\u2212") ||
		strings.Contains(before, "(") && strings.HasPrefix(strings.TrimSpace(s[end:]), ")") {
		return -minor, true
	}
	return minor, true
}

// parseInt parses a small positive integer from a lenient string ("2", "x2",
// "Qty: 3"), defaulting to 1 when no digits are present.
func parseInt(s string) int {
	n, seen := 0, false
	for _, r := range s {
		if r >= '0' && r <= '9' && n < 1_000_000 {
			n = n*10 + int(r-'0')
			seen = true
		} else if seen {
			break
		}
	}
	if !seen || n == 0 {
		return 1
	}
	return n
}

// parseDate reads the date formats the two inputs use. 3/7/2026 is a day in March, or in July when
// dayFirst is true. It returns the zero time when it reads none (the order still imports; it just
// won't match on date).
func parseDate(s string, dayFirst bool) time.Time {
	s = strings.TrimSpace(s)
	numbers := "1/2/2006"
	if dayFirst {
		numbers = "2/1/2006"
	}
	for _, f := range []string{
		"2006-01-02T15:04:05Z", "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02", numbers,
		"January 2, 2006", "Jan 2, 2006", "2 January 2006",
	} {
		if t, err := time.Parse(f, s); err == nil && !dateutil.Mistyped(t) {
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		}
	}
	return time.Time{}
}

// dayFirst reports whether an export writes the day before the month: some of its dates can only be
// read that way, and none only the other way.
func dayFirst(rows [][]string, column int) bool {
	found := false
	for _, row := range rows {
		s := cell(row, column)
		day, month := !parseDate(s, true).IsZero(), !parseDate(s, false).IsZero()
		if month && !day {
			return false
		}
		found = found || day && !month
	}
	return found
}

// field is how the column of a value is found by its heading: one of names, or else the first heading
// with one of the words in it and none of not. Capitals, spaces and signs do not count.
type field struct{ names, words, not []string }

var (
	orderNumber = field{names: []string{"Order ID", "Order Number", "Order No", "Order"}, words: []string{"Order ID", "Order Number", "Order Ref"}}
	orderDay    = field{names: []string{"Order Date", "Date"}, words: []string{"date"},
		not: []string{"update", "ship", "deliver", "return", "refund", "due", "pay"}}
	orderOwed = field{names: []string{"Total Owed", "Order Total", "Grand Total", "Total Amount", "Total"}, words: []string{"total"},
		not: []string{"sub", "items", "count", "quantity", "discount", "saving", "promo", "refund", "tax", "vat", "ship", "delivery", "before"}}
	itemName = field{names: []string{"Product Name", "Title", "Item"}, words: []string{"item", "product", "name"},
		not: []string{"id", "number", "count", "quantity", "price", "total", "tax", "status", "items", "customer", "buyer", "recipient", "seller", "user", "account", "carrier", "pay", "ship"}}
	itemPrice = field{names: []string{"Unit Price", "Purchase Price Per Unit", "Item Price", "Price"}, words: []string{"price"},
		not: []string{"tax", "vat", "total", "discount", "list"}}
	itemQuantity  = field{names: []string{"Quantity", "Qty"}, words: []string{"quantity", "qty"}}
	orderCurrency = field{names: []string{"Currency", "Currency Code"}, words: []string{"currency"}}
)

// in returns the place of the column among the headings, or -1.
func (f field) in(headings []string) int {
	plain := make([]string, len(headings))
	for i, h := range headings {
		plain[i] = plainHeading(h)
	}
	for _, name := range f.names {
		if i := slices.Index(plain, plainHeading(name)); i >= 0 {
			return i
		}
	}
	for _, word := range f.words {
		for i, h := range plain {
			if strings.Contains(h, plainHeading(word)) && !slices.ContainsFunc(f.not, func(w string) bool { return strings.Contains(h, w) }) {
				return i
			}
		}
	}
	return -1
}

func plainHeading(s string) string {
	return strings.NewReplacer(" ", "", "_", "", "-", "", ".", "", "#", "").Replace(strings.ToLower(s))
}

// Unread is a line of the input that could not be used, with what is wrong with it.
type Unread struct {
	Line int
	Raw  string
	Why  Why
}

// Why says what is wrong with a line.
type Why string

// The reasons.
const (
	NoOrderNumber Why = "order"
	BadAmount     Why = "amount"
)

// columns are where the values of an order-history export are, or -1.
type columns struct{ id, day, total, name, price, quantity, currency int }

// line is one row of an export.
type line struct {
	number            int
	raw, name         string
	unit, price, owed int64
	quantity          int
}

// ParseRetailCSV reads a shop's order history. Columns are found by name, because the names differ
// between exports. Each row is one item; the rows with the same order number are one order.
//
// Some exports repeat the total of the order on each row, others give each row its own part. A row
// that cannot be read is returned as unread and takes nothing with it. A file without a column for
// the order number has no orders: neither its date nor its status says which rows belong together. units
// are the decimals that the household counts each currency in.
func ParseRetailCSV(data string, defaultCurrency string, units currency.Units) ([]Order, []Unread, error) {
	r := csv.NewReader(strings.NewReader(data))
	r.FieldsPerRecord = -1 // tolerate ragged rows
	r.TrimLeadingSpace = true
	records, err := r.ReadAll()
	if err != nil {
		return nil, nil, err
	}
	if len(records) < 2 {
		return nil, nil, nil
	}
	h := records[0]
	c := columns{
		id: orderNumber.in(h), day: orderDay.in(h), total: orderOwed.in(h), name: itemName.in(h),
		price: itemPrice.in(h), quantity: itemQuantity.in(h), currency: orderCurrency.in(h),
	}
	if c.id < 0 {
		return nil, nil, nil // nothing dependable to group on
	}
	return group(c, records[1:], defaultCurrency, units)
}

// group puts the rows of each order together, in the order in which they first come.
func group(c columns, rows [][]string, defaultCurrency string, units currency.Units) ([]Order, []Unread, error) {
	var orders []Order
	var unread []Unread
	lines, bad := map[string][]line{}, map[string]bool{}
	dayFirst := dayFirst(rows, c.day)
	for i, row := range rows {
		id, code := cell(row, c.id), strings.ToUpper(cell(row, c.currency))
		if code == "" {
			code = defaultCurrency
		}
		l, ok := c.read(row, code, units)
		l.number = i + 2 // the first line has the headers
		if id == "" {
			unread = append(unread, Unread{Line: l.number, Raw: l.raw, Why: NoOrderNumber})
			continue
		}
		if len(lines[id]) == 0 {
			orders = append(orders, Order{ID: id, Date: parseDate(cell(row, c.day), dayFirst), Currency: code})
		}
		lines[id] = append(lines[id], l)
		bad[id] = bad[id] || !ok
	}
	whole := make([]Order, 0, len(orders))
	for _, o := range orders {
		total, err := orderTotal(lines[o.ID])
		if err != nil {
			return nil, nil, err
		}
		sign := int64(1)
		if total < 0 { // This export writes what was paid with a minus.
			sign = -1
		}
		o.TotalMinor = sign * total
		for _, l := range lines[o.ID] {
			if bad[o.ID] { // Without one of its rows the total would be wrong.
				unread = append(unread, Unread{Line: l.number, Raw: l.raw, Why: BadAmount})
			} else if l.name != "" {
				o.Items = append(o.Items, Item{Name: l.name, UnitMinor: sign * l.unit, Qty: l.quantity})
			}
		}
		if !bad[o.ID] {
			whole = append(whole, o)
		}
	}
	slices.SortStableFunc(unread, func(a, b Unread) int { return a.Line - b.Line })
	return whole, unread, nil
}

// read reports whether the amounts of a row could be read. A price may be missing next to a total,
// because the export writes "Not Available" for some.
func (c columns) read(row []string, code string, units currency.Units) (line, bool) {
	l := line{raw: strings.Join(row, ","), name: cell(row, c.name), quantity: parseInt(cell(row, c.quantity))}
	unit, priced := readAmount(cell(row, c.price), code, units)
	price, err := money.Mul(unit, int64(l.quantity))
	if err != nil || (money.Money{Amount: price}).ExceedsMax() {
		return l, false
	}
	l.unit, l.price = unit, price
	if c.total < 0 {
		l.owed = l.price
		return l, priced // Without a price nobody knows what this row cost.
	}
	owed, ok := readAmount(cell(row, c.total), code, units)
	l.owed = owed
	return l, ok
}

// orderTotal returns what an order cost, with the sign that the export gives it. Rows with different totals each have their own part of it.
// When all say the same, it is either the total of the order, repeated, or the same part each time:
// whichever is closer to what the items cost.
func orderTotal(lines []line) (int64, error) {
	var parts, items int64
	same := true
	for _, l := range lines {
		var errParts, errItems error
		parts, errParts = money.Add(parts, l.owed)
		items, errItems = money.Add(items, l.price)
		if err := errors.Join(errParts, errItems); err != nil {
			return 0, fmt.Errorf("orderimport: total: %w", err)
		}
		same = same && l.owed == lines[0].owed
	}
	if same && absMinor(lines[0].owed-items) <= absMinor(parts-items) {
		return lines[0].owed, nil
	}
	return parts, nil
}

func cell(row []string, i int) string {
	if i < 0 || i >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[i])
}

func absMinor(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
