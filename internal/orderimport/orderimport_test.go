// SPDX-License-Identifier: MIT

package orderimport

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestReadAmount(t *testing.T) {
	for _, tt := range []struct {
		in, currency string
		want         int64
		ok           bool
	}{
		{"$45.99", "USD", 4599, true},
		{"1,234.56", "USD", 123456, true},
		{"$3", "USD", 300, true},
		{"-2.00", "USD", -200, true},
		{"(2.50)", "USD", -250, true},
		{"-$2.50", "USD", -250, true},
		{"USD 10.10", "USD", 1010, true},
		{".99", "USD", 99, true},
		{"45,99 €", "EUR", 4599, true},
		{"1.234,56", "EUR", 123456, true},
		{"¥4,599", "JPY", 4599, true},
		{"4599", "JPY", 4599, true},
		{"", "USD", 0, false},
		{"free", "USD", 0, false},
		{"$1.005", "USD", 0, false},
		{"2 for $5.00", "USD", 0, false},
	} {
		if got, ok := readAmount(tt.in, tt.currency, nil); ok != tt.ok || got != tt.want {
			t.Errorf("readAmount(%q, %s) = %d, %v, want %d, %v", tt.in, tt.currency, got, ok, tt.want, tt.ok)
		}
	}
}

// What an order cost follows from all of its rows, whichever way the export writes them.
func TestTheTotalOfAnOrderWithSeveralRows(t *testing.T) {
	const header = "Order ID,Order Date,Product Name,Quantity,Unit Price,Total Owed\n"
	for name, tt := range map[string]struct {
		rows string
		want int64
	}{
		"a total for each item":          {"1,2026-07-01,Cable,2,5.99,12.95\n1,2026-07-01,Case,1,6.00,6.48\n", 1943},
		"two equal items":                {"1,2026-07-01,Cable,1,9.99,9.99\n1,2026-07-01,Cable,1,9.99,9.99\n", 1998},
		"the total of the order, twice":  {"1,2026-07-01,Cable,2,5.99,19.43\n1,2026-07-01,Case,1,6.00,19.43\n", 1943},
		"a total without prices, twice":  {"1,2026-07-01,Cable,1,,19.43\n1,2026-07-01,Case,1,,19.43\n", 1943},
		"a decimal comma":                {"1,2026-07-01,Cable,1,\"45,99\",\"45,99\"\n", 4599},
		"a price that is not written":    {"1,2026-07-01,Cable,1,Not Available,45.99\n", 4599},
		"a voucher in a row of its own":  {"1,2026-07-01,Lamp,1,20.00,20.00\n1,2026-07-01,Voucher,1,-5.00,-5.00\n", 1500},
		"a voucher without a price":      {"1,2026-07-01,Lamp,1,,20.00\n1,2026-07-01,Voucher,1,,-5.00\n", 1500},
		"a minus for what was paid":      {"1,2026-07-01,Lamp,1,-20.00,-20.00\n1,2026-07-01,Voucher,1,5.00,5.00\n", 1500},
		"a discount for the whole order": {"1,2026-07-01,Cable,1,10.00,15.00\n1,2026-07-01,Case,1,10.00,15.00\n", 1500},
	} {
		t.Run(name, func(t *testing.T) {
			orders, unread, err := ParseRetailCSV(header+tt.rows, "USD", nil)
			if err != nil || len(unread) != 0 || len(orders) != 1 {
				t.Fatalf("got %+v, unread %+v, %v", orders, unread, err)
			}
			if orders[0].TotalMinor != tt.want {
				t.Errorf("the order cost %d, want %d", orders[0].TotalMinor, tt.want)
			}
			if sum := orders[0].ItemsSubtotalMinor(); strings.Contains(tt.rows, "Voucher,1,-5") && sum != tt.want {
				t.Errorf("the items cost %d, want %d", sum, tt.want)
			}
		})
	}
}

// The columns are found by what they are called, wherever they stand and whatever stands before them.
func TestTheColumnsOfAnExport(t *testing.T) {
	for name, tt := range map[string]struct {
		data string
		want []Order
	}{
		"the date before the number": {"Order Date,Order Number,Product Name,Order Total\n2026-07-01,A1,Lamp,20.00\n2026-07-01,A2,Rug,30.00\n",
			[]Order{{ID: "A1", TotalMinor: 2000}, {ID: "A2", TotalMinor: 3000}}},
		"the status before the number": {"Order Status,Order No.,Order Date,Item,Total\nShipped,A1,2026-07-01,Lamp,20.00\nShipped,A2,2026-07-01,Rug,30.00\n",
			[]Order{{ID: "A1", TotalMinor: 2000}, {ID: "A2", TotalMinor: 3000}}},
		"a number of the shop": {"Purchase Order Number,Shop Order ID,Order Date,Item,Total\n,A1,2026-07-01,Lamp,20.00\n",
			[]Order{{ID: "A1", TotalMinor: 2000}}},
		"the discounts before the total": {"Order ID,Order Date,Product Name,Unit Price,Total Discounts,Total Charged\nA1,2026-07-01,Lamp,20.00,-2.00,18.00\n",
			[]Order{{ID: "A1", TotalMinor: 1800}}},
		"discounts and no total": {"Order ID,Order Date,Product Name,Unit Price,Total Discounts\nA1,2026-07-01,Lamp,20.00,-2.00\n",
			[]Order{{ID: "A1", TotalMinor: 2000}}},
		"how many before how much": {"Order ID,Order Date,Item Count,Product,Total Items,Total Charged\nA1,2026-07-01,3,Lamp,3,18.00\n",
			[]Order{{ID: "A1", TotalMinor: 1800}}},
		"the tax before the price": {"Order ID,Order Date,Product Name,Unit Price Tax,Price each\nA1,2026-07-01,Lamp,1.60,20.00\n",
			[]Order{{ID: "A1", TotalMinor: 2000}}},
		"when it was sent before when it was ordered": {"Order ID,Ship Date,Date ordered,Customer Name,Product,Total\nA1,2026-07-09,2026-07-01,Someone,Lamp,20.00\n",
			[]Order{{ID: "A1", TotalMinor: 2000}}},
	} {
		t.Run(name, func(t *testing.T) {
			orders, unread, err := ParseRetailCSV(tt.data, "USD", nil)
			if err != nil || len(unread) != 0 || len(orders) != len(tt.want) {
				t.Fatalf("got %+v, unread %+v, %v", orders, unread, err)
			}
			for i, o := range orders {
				if o.ID != tt.want[i].ID || o.TotalMinor != tt.want[i].TotalMinor || !o.Date.Equal(d(2026, 7, 1)) ||
					len(o.Items) != 1 || o.Items[0].Name != []string{"Lamp", "Rug"}[i] {
					t.Errorf("order %+v, want %s for %d", o, tt.want[i].ID, tt.want[i].TotalMinor)
				}
			}
		})
	}
	if orders, _, err := ParseRetailCSV("Order Date,Product Name,Total\n2026-07-01,Lamp,20.00\n2026-07-01,Rug,30.00\n", "USD", nil); err != nil || orders != nil {
		t.Errorf("a file without order numbers has the orders %+v, %v", orders, err)
	}
	if orders, unread, err := ParseRetailCSV("Order ID,Product Name\nA1,Lamp\n", "USD", nil); err != nil || len(orders) != 0 || len(unread) != 1 {
		t.Errorf("an order without any amount was read as %+v, unread %+v, %v", orders, unread, err)
	}
}

// One date that only fits one way tells how all of them are written.
func TestTheDayBeforeTheMonth(t *testing.T) {
	for name, tt := range map[string]struct {
		dates string
		want  []time.Time
	}{
		"the day first":    {"03/07/2026 25/07/2026", []time.Time{d(2026, 7, 3), d(2026, 7, 25)}},
		"the month first":  {"07/03/2026 07/25/2026", []time.Time{d(2026, 7, 3), d(2026, 7, 25)}},
		"nothing tells":    {"07/03/2026 07/04/2026", []time.Time{d(2026, 7, 3), d(2026, 7, 4)}},
		"both in one file": {"25/07/2026 07/25/2026", []time.Time{{}, d(2026, 7, 25)}},
	} {
		data := "Order ID,Order Date,Product Name,Total Owed\n"
		for i, date := range strings.Fields(tt.dates) {
			data += []string{"A1", "A2"}[i] + "," + date + ",Lamp,20.00\n"
		}
		orders, unread, err := ParseRetailCSV(data, "USD", nil)
		if err != nil || len(unread) != 0 || len(orders) != 2 {
			t.Fatalf("%s: got %+v, unread %+v, %v", name, orders, unread, err)
		}
		for i, o := range orders {
			if !o.Date.Equal(tt.want[i]) {
				t.Errorf("%s: order %s is of %v, want %v", name, o.ID, o.Date, tt.want[i])
			}
		}
	}
}

// Every row is part of an order or is returned as unread.
func TestNoRowOfAnExportDisappears(t *testing.T) {
	orders, unread, err := ParseRetailCSV("Order ID,Product Name,Total Owed\n"+
		"1,Cable,5.99\n,Gift,3.00\n2,Case,soon\n2,Lamp,8.00\n3,Bulb,2.00\n", "USD", nil)
	if err != nil || len(orders) != 2 || orders[0].ID != "1" || orders[1].ID != "3" {
		t.Fatalf("orders %+v, %v", orders, err)
	}
	want := []Unread{{3, ",Gift,3.00", NoOrderNumber}, {4, "2,Case,soon", BadAmount}, {5, "2,Lamp,8.00", BadAmount}}
	if !slices.Equal(unread, want) {
		t.Errorf("unread %+v, want %+v", unread, want)
	}
	pasted, unread := ParseOrdersPaste("ORDER PLACED July 1, 2026\nOrder # 7\nA very long lamp\n", "USD", nil)
	if len(pasted) != 0 || !slices.Equal(unread, []Unread{{1, "ORDER PLACED July 1, 2026", BadAmount}}) {
		t.Errorf("pasted %+v, unread %+v", pasted, unread)
	}
}

func TestParseRetailCSVFuzzyHeaders(t *testing.T) {
	// Column names drift and are reordered; the parser maps by fuzzy header.
	csv := "Order Date,Order ID,Product Name,Quantity,Unit Price,Total Owed,Currency\n" +
		"2026-07-01,111-2223334,USB Cable,2,5.99,17.98,USD\n" +
		"2026-07-01,111-2223334,Phone Case,1,6.00,17.98,USD\n" +
		"2026-07-03,111-9998887,Coffee Beans,1,14.50,14.50,USD\n"
	orders, _, err := ParseRetailCSV(csv, "USD", nil)
	if err != nil {
		t.Fatalf("ParseRetailCSV: %v", err)
	}
	if len(orders) != 2 {
		t.Fatalf("want 2 orders, got %d: %+v", len(orders), orders)
	}
	o := orders[0]
	if o.ID != "111-2223334" || o.TotalMinor != 1798 || o.Currency != "USD" {
		t.Errorf("order0 = %+v", o)
	}
	if len(o.Items) != 2 || o.Items[0].Name != "USB Cable" || o.Items[0].Qty != 2 || o.Items[0].UnitMinor != 599 {
		t.Errorf("order0 items = %+v", o.Items)
	}
	if o.ItemsSubtotalMinor() != 599*2+600 {
		t.Errorf("subtotal = %d", o.ItemsSubtotalMinor())
	}
	if !o.Date.Equal(time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("date = %v", o.Date)
	}
}

func TestParseRetailCSVNoHeader(t *testing.T) {
	if got, _, err := ParseRetailCSV("just one line", "USD", nil); err != nil || got != nil {
		t.Fatalf("want nil,nil got %+v,%v", got, err)
	}
	// Header with no order-id column → nothing dependable to group on.
	if got, _, _ := ParseRetailCSV("Name,Price\nThing,1.00\n", "USD", nil); got != nil {
		t.Fatalf("want nil for no order-id column, got %+v", got)
	}
}

func TestParseOrdersPaste(t *testing.T) {
	paste := `Your Orders
ORDER PLACED July 1, 2026
TOTAL $23.98
Order # 111-5556667
USB-C Charging Cable 6ft
Delivered July 3
Bluetooth Speaker
Buy it again

ORDER PLACED July 5, 2026
TOTAL $14.50
Order # 111-1112223
Whole Bean Coffee 2lb
`
	orders, _ := ParseOrdersPaste(paste, "USD", nil)
	if len(orders) != 2 {
		t.Fatalf("want 2 orders, got %d: %+v", len(orders), orders)
	}
	if orders[0].ID != "111-5556667" || orders[0].TotalMinor != 2398 {
		t.Errorf("order0 = %+v", orders[0])
	}
	// "Delivered" and "Buy it again" lines are metadata, not items.
	names := []string{}
	for _, it := range orders[0].Items {
		names = append(names, it.Name)
	}
	if len(names) != 2 || names[0] != "USB-C Charging Cable 6ft" || names[1] != "Bluetooth Speaker" {
		t.Errorf("order0 items = %v", names)
	}
	if orders[1].TotalMinor != 1450 {
		t.Errorf("order1 total = %d", orders[1].TotalMinor)
	}
}

func d(y int, m time.Month, day int) time.Time {
	return time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
}

func TestMatchOrderSingle(t *testing.T) {
	o := Order{ID: "o1", Date: d(2026, 7, 1), TotalMinor: 4599, Currency: "USD"}
	charges := []Charge{
		{TxnID: "t1", Date: d(2026, 7, 2), AmountMinor: -4599, Currency: "USD"},
		{TxnID: "t2", Date: d(2026, 7, 2), AmountMinor: -1000, Currency: "USD"},
	}
	m := MatchOrder(o, charges, nil)
	if m.Kind != MatchSingle || len(m.TxnIDs) != 1 || m.TxnIDs[0] != "t1" {
		t.Fatalf("match = %+v", m)
	}
}

func TestMatchOrderMultiShipment(t *testing.T) {
	o := Order{ID: "o1", Date: d(2026, 7, 1), TotalMinor: 5000, Currency: "USD"}
	charges := []Charge{
		{TxnID: "a", Date: d(2026, 7, 1), AmountMinor: -3000, Currency: "USD"},
		{TxnID: "b", Date: d(2026, 7, 2), AmountMinor: -2000, Currency: "USD"},
		{TxnID: "c", Date: d(2026, 7, 3), AmountMinor: -999, Currency: "USD"},
	}
	m := MatchOrder(o, charges, nil)
	if m.Kind != MatchMulti || len(m.TxnIDs) != 2 {
		t.Fatalf("match = %+v", m)
	}
}

// A smaller charge near the order is not a payment for it: this one could be a coffee.
func TestAnotherAmountIsNotAMatch(t *testing.T) {
	o := Order{ID: "o1", Date: d(2026, 7, 1), TotalMinor: 5000, Currency: "USD"}
	charges := []Charge{{TxnID: "t1", Date: d(2026, 7, 1), AmountMinor: -3000, Currency: "USD"}}
	if m := MatchOrder(o, charges, nil); m.Kind != MatchNone || len(m.TxnIDs) != 0 {
		t.Fatalf("match = %+v, want none", m)
	}
	charges[0].AmountMinor = -4995
	if m := MatchOrder(o, charges, nil); m.Kind != MatchNone {
		t.Fatalf("a charge that is five cents off matched: %+v", m)
	}
}

func TestAnOrderWithoutADateNeedsTheOnlyChargeOfItsAmount(t *testing.T) {
	o := Order{ID: "o1", TotalMinor: 5000, Currency: "USD"}
	charges := []Charge{
		{TxnID: "t1", Date: d(2020, 7, 1), AmountMinor: -5000, Currency: "USD"},
		{TxnID: "t2", Date: d(2020, 7, 1), AmountMinor: -2000, Currency: "USD"},
		{TxnID: "t3", Date: d(2020, 7, 1), AmountMinor: -3000, Currency: "USD"},
	}
	if m := MatchOrder(o, charges, nil); m.Kind != MatchSingle || m.TxnIDs[0] != "t1" {
		t.Errorf("match = %+v, want t1", m)
	}
	if m := MatchOrder(o, charges[1:], nil); m.Kind != MatchNone {
		t.Errorf("charges of any year were added up: %+v", m)
	}
	charges[1].AmountMinor = -5000
	if m := MatchOrder(o, charges, nil); m.Kind != MatchNone {
		t.Errorf("one of two equal charges was chosen: %+v", m)
	}
}

func TestTheNearestChargeOfTheSameAmount(t *testing.T) {
	o := Order{ID: "o1", Date: d(2026, 7, 4), TotalMinor: 5000, Currency: "USD"}
	charges := []Charge{
		{TxnID: "a", Date: d(2026, 7, 1), AmountMinor: -5000, Currency: "USD"},
		{TxnID: "b", Date: d(2026, 7, 5), AmountMinor: -5000, Currency: "USD"},
	}
	if m := MatchOrder(o, charges, nil); m.Kind != MatchSingle || m.TxnIDs[0] != "b" {
		t.Errorf("match = %+v, want b", m)
	}
}

func TestMatchOrderNoneOutOfWindow(t *testing.T) {
	o := Order{ID: "o1", Date: d(2026, 7, 1), TotalMinor: 4599, Currency: "USD"}
	charges := []Charge{{TxnID: "t1", Date: d(2026, 7, 20), AmountMinor: -4599, Currency: "USD"}}
	if m := MatchOrder(o, charges, nil); m.Kind != MatchNone {
		t.Fatalf("out-of-window charge should not match: %+v", m)
	}
}

func TestMatchOrdersNoDoubleAssign(t *testing.T) {
	orders := []Order{
		{ID: "big", Date: d(2026, 7, 1), TotalMinor: 5000, Currency: "USD"},
		{ID: "small", Date: d(2026, 7, 1), TotalMinor: 3000, Currency: "USD"},
	}
	charges := []Charge{
		{TxnID: "a", Date: d(2026, 7, 1), AmountMinor: -3000, Currency: "USD"},
		{TxnID: "b", Date: d(2026, 7, 1), AmountMinor: -2000, Currency: "USD"},
	}
	res := MatchOrders(orders, charges)
	// The small order was paid by exactly "a", which leaves too little for the big one.
	if res[1].Kind != MatchSingle || res[1].TxnIDs[0] != "a" {
		t.Errorf("small order = %+v, want a", res[1])
	}
	if res[0].Kind != MatchNone {
		t.Errorf("big order = %+v, want no match", res[0])
	}
}

func TestAnOrderInPartsLeavesTheExactChargeOfAnother(t *testing.T) {
	day := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	orders := []Order{
		{Date: day, TotalMinor: 5000, Currency: "USD"},
		{Date: day.AddDate(0, 0, 1), TotalMinor: 2000, Currency: "USD"},
	}
	charges := []Charge{
		{TxnID: "a", Date: day, AmountMinor: -2000, Currency: "USD"},
		{TxnID: "b", Date: day, AmountMinor: -3000, Currency: "USD"},
		{TxnID: "c", Date: day.AddDate(0, 0, 3), AmountMinor: -2000, Currency: "USD"},
	}
	got := MatchOrders(orders, charges)
	if got[1].Kind != MatchSingle || got[1].TxnIDs[0] != "a" || got[0].Kind != MatchMulti || !slices.Equal(got[0].TxnIDs, []string{"b", "c"}) {
		t.Errorf("got %+v", got)
	}
}

func TestARefundDoesNotPayForAnOrder(t *testing.T) {
	day := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	got := MatchOrder(Order{Date: day, TotalMinor: 2000}, []Charge{{TxnID: "refund", Date: day, AmountMinor: 2000}}, nil)
	if got.Kind != MatchNone {
		t.Errorf("got %+v", got)
	}
}
