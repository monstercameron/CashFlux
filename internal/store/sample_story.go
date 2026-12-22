// SPDX-License-Identifier: MIT

package store

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// sampleStory reads the figures for the texts and tables of the sample from its own ledger, so that
// what they say is true on whatever day it is loaded (#686).
type sampleStory struct {
	txns []domain.Transaction
	// date is where an authored day of the story lies for the reader.
	date func(y int, m time.Month, d int) time.Time
	// today is the day the sample is loaded.
	today time.Time
}

// day writes a day of the story with a layout of package time.
func (s sampleStory) day(y int, m time.Month, d int, layout string) string {
	return s.date(y, m, d).Format(layout)
}

// month adds up an authored month in some categories. Spending counts below zero.
func (s sampleStory) month(y int, m time.Month, categories ...string) int64 {
	first := s.date(y, m, 1)
	next := first.AddDate(0, 1, 0)
	var sum int64
	for _, t := range s.txns {
		if slices.Contains(categories, t.CategoryID) && !t.Date.Before(first) && t.Date.Before(next) {
			sum += t.Amount.Amount
		}
	}
	return sum
}

// lowest is the lowest balance that an account closed a day with, between two days.
func (s sampleStory) lowest(accountID string, opening int64, from, until time.Time) int64 {
	moved := map[time.Time]int64{}
	balance := opening
	for _, t := range s.txns {
		switch {
		case t.AccountID != accountID:
		case t.Date.Before(from):
			balance += t.Amount.Amount
		default:
			moved[t.Date] += t.Amount.Amount
		}
	}
	low := balance
	for day := from; !day.After(until); day = day.AddDate(0, 0, 1) {
		balance += moved[day]
		low = min(low, balance)
	}
	return low
}

// sampleShopMonths are the last six whole months of the story, the ones the shop page shows.
var sampleShopMonths = []time.Month{time.January, time.February, time.March, time.April, time.May, time.June}

// shop returns the pictures and tables of the shop page that follow from the ledger. An order comes to
// about 22.50 dollars after the fees of the platforms, which keep them from the payout.
func (s sampleStory) shop(income, costs string) []domain.Artifact {
	var short []string
	var revenue, orders, value, margin []float64 // float: heights in a picture, no amounts
	var sales, profit [][]string
	for _, m := range sampleShopMonths {
		in, out := s.month(2026, m, income), -s.month(2026, m, costs)
		software := s.software(m)
		count := (in + 1125) / 2250
		label := s.day(2026, m, 1, "Jan 2006")
		short = append(short, s.day(2026, m, 1, "Jan"))
		revenue, orders = append(revenue, float64(in)/100), append(orders, float64(count))
		value = append(value, float64(in)/100/float64(count))
		margin = append(margin, float64(in-out)/float64(in)*100)
		sales = append(sales, []string{label, sampleDollars(in), strconv.FormatInt(count, 10), sampleDollars(in - out)})
		profit = append(profit, []string{label, sampleDollars(in), sampleDollars(out - software), sampleDollars(software), sampleDollars(in - out)})
	}
	made := s.date(2026, time.July, 1)
	percent := func(v float64) string { return fmt.Sprintf("%.0f%%", v) }
	return []domain.Artifact{
		sampleTable("art-shop-sales", "shop-sales-by-month.csv", made, []string{"Month", "Revenue", "Orders", "Net"}, sales),
		sampleTable("art-shop-pnl", "shop-pnl.csv", made, []string{"Month", "Revenue", "Supplies & shipping", "Software", "Net"}, profit),
		samplePicture("art-shop-rev", "shop-revenue.svg", made, svgBarChart("Shop revenue by month", "#10b981", short, revenue, dollarsLab)),
		samplePicture("art-shop-orders", "shop-orders.svg", made, svgBarChart("Orders per month", "#22d3ee", short, orders, intLab)),
		samplePicture("art-shop-aov", "shop-aov.svg", made, svgLineChart("Avg order value", "#f59e0b", short, value, dollarsLab)),
		samplePicture("art-shop-margin", "shop-margin.svg", made, svgLineChart("Net margin %", "#10b981", short, margin, percent)),
	}
}

// software is what the shop paid for its software in a month.
func (s sampleStory) software(m time.Month) int64 {
	id := fmt.Sprintf("tx-2026-%02d-bizsoft", int(m))
	i := slices.IndexFunc(s.txns, func(t domain.Transaction) bool { return t.ID == id })
	if i < 0 {
		return 0
	}
	return -s.txns[i].Amount.Amount
}

// sideProjects is the picture of what the side projects brought in.
func (s sampleStory) sideProjects(category string) domain.Artifact {
	var short []string
	var income []float64 // float: heights in a picture, no amounts
	for _, m := range sampleShopMonths {
		short, income = append(short, s.day(2026, m, 1, "Jan")), append(income, float64(s.month(2026, m, category))/100)
	}
	return samplePicture("art-sideproj", "sideproject-revenue.svg", s.date(2026, time.July, 1), svgBarChart("Side-project revenue", "#16a34a", short, income, dollarsLab))
}

// spending compares the last whole month with the twelve before it, for a few categories.
func (s sampleStory) spending(rows map[string][]string) domain.Artifact {
	var table [][]string
	for name, categories := range rows {
		var before int64
		for i := range 12 {
			before -= s.month(2025, time.June+time.Month(i), categories...)
		}
		table = append(table, []string{name, samplePlain(-s.month(2026, time.June, categories...)), samplePlain((before + 6) / 12)})
	}
	slices.SortFunc(table, func(a, b []string) int { return slices.Compare(a, b) })
	return sampleTable("art-spending", "spending-by-category.csv", s.date(2026, time.July, 1), []string{"Category", s.day(2026, time.June, 1, "January"), "Average"}, table)
}

func sampleTable(id, name string, made time.Time, columns []string, rows [][]string) domain.Artifact {
	return domain.Artifact{ID: id, Name: name, Kind: "csv", Columns: columns, Rows: rows, CreatedAt: made}
}

func samplePicture(id, name string, made time.Time, svg []byte) domain.Artifact {
	return domain.Artifact{ID: id, Name: name, Kind: "image", MIME: "image/svg+xml", Bytes: svg, Size: len(svg), CreatedAt: made}
}

// samplePlain writes cents as a plain number, 1234.50.
func samplePlain(minor int64) string { return fmt.Sprintf("%d.%02d", minor/100, minor%100) }

// sampleDollars writes an amount of cents that is not negative, with thousands: $1,234.50.
func sampleDollars(minor int64) string {
	if minor < 100_000 {
		return "$" + samplePlain(minor)
	}
	return fmt.Sprintf("$%d,%03d.%02d", minor/100_000, minor/100%1000, minor%100)
}
