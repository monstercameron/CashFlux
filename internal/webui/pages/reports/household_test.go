// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package reports_test

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

var (
	today = on(12, 22)
	first = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
)

// habit is a payment that comes again: on some days of the month, every so many months. Its cents
// are below zero when it goes out.
type habit struct {
	payee, category, account, member, tag string
	cents                                 int64
	days                                  []int
	every                                 int
	// before is what it was in earlier years, in percent of now; 0 for not at all.
	before int64
}

var habits = []habit{
	{"Lumen Studio, payroll", "salary", "checking", "nora", "", 4_250_00, []int{1}, 1, 96},
	{"Ferry & Sons", "freelance", "checking", "ben", "", 1_450_00, []int{12}, 1, 80},
	{"Maple Street Apartments", "rent", "joint", "", "", -1_200_00, []int{1}, 1, 98},
	{"City Power & Water", "power", "joint", "", "", -110_00, []int{8}, 1, 98},
	{"Green Market", "food", "checking", "", "family", -165_00, []int{4, 11, 18, 25}, 1, 101},
	{"Luigi's", "dining", "card", "ben", "", -104_00, []int{6, 20}, 1, 76},
	{"Corner Café", "dining", "card", "nora", "", -69_00, []int{3, 13, 19}, 1, 78},
	{"Northside Fuel", "car", "card", "ben", "", -58_00, []int{9, 21}, 1, 104},
	{"Beacon Car Insurance", "car", "checking", "", "", -420_00, []int{14}, 6, 100},
	{"Harbor Pharmacy", "health", "card", "nora", "", -45_00, []int{16}, 2, 100},
	{"Lakeside School", "school", "joint", "", "family", -140_00, []int{5}, 1, 100},
	{"Streamline", "streaming", "card", "", "", -27_99, []int{2}, 1, 85},
	{"Paper & Ink", "supplies", "card", "ben", "", -85_00, []int{10}, 1, 100},
	{"Draftline", "software", "card", "ben", "", -62_00, []int{7}, 1, 100},
	{"The Long Table", "clients", "card", "ben", "", -45_00, []int{17, 22}, 1, 100},
	{"Open Evening School", "courses", "checking", "ben", "", -190_00, []int{15}, 3, 0},
	{"Harbor Bank interest", "fees", "card", "", "", -17_85, []int{15}, 1, 60},
	{"Librairie du Canal", "books", "euros", "nora", "", -24_00, []int{12}, 1, 100},
}

func category(id, name string, class domain.CategoryClass, taxLine ...string) domain.Category {
	c := domain.Category{ID: id, Name: name, Kind: domain.KindExpense, CategoryClass: class}
	for _, line := range taxLine {
		c.Deductible, c.TaxLine = true, domain.TaxLine(line)
	}
	return c
}

func account(id, name, bank, currency string, kind domain.AccountType) domain.Account {
	a := domain.Account{ID: id, Name: name, InstitutionID: bank, Type: kind, Class: domain.ClassAsset, Currency: currency, OpeningBalance: money.New(90_000_00, currency)}
	if kind == domain.TypeCreditCard {
		a.Class, a.LiabilitySign, a.OpeningBalance.Amount = domain.ClassLiability, domain.LiabilityNegativeOwed, 0
	}
	return a
}

// household has three made-up years of a family of two earners, up to December 22, 2026.
func household(t *testing.T) *webuitest.App {
	t.Helper()
	app := webuitest.New(t)
	app.Clock.Set(today.Add(15 * time.Hour))
	seed(t, app, func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.08})})
	})
	kerneltest.Seed(t, app.Fixture, kernel.Institutions, domain.Institution{ID: "harbor", Name: "Harbor Bank"}, domain.Institution{ID: "summit", Name: "Summit Credit Union"})
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		account("checking", "Everyday Checking", "harbor", "USD", domain.TypeChecking), account("card", "Travel Card", "harbor", "USD", domain.TypeCreditCard),
		account("joint", "Joint Savings", "summit", "USD", domain.TypeSavings), account("euros", "Euro Wallet", "", "EUR", domain.TypeCash), account("francs", "Franc Wallet", "", "CHF", domain.TypeCash))
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "nora", Name: "Nora"}, domain.Member{ID: "ben", Name: "Ben"})
	rent, power := category("rent", "Rent", domain.ClassFixed), category("power", "Power and water", domain.ClassFixed)
	rent.ParentID, power.ParentID = "housing", "housing"
	kerneltest.Seed(t, app.Fixture, kernel.Categories, category("housing", "Housing", domain.ClassFixed), rent, power,
		category("food", "Groceries", domain.ClassFlex), category("dining", "Dining out", domain.ClassFlex), category("car", "Car", domain.ClassFlex),
		category("health", "Health", domain.ClassNonMonthly), category("school", "School trips, music lessons and sports for the twins", domain.ClassFixed),
		category("streaming", "Streaming", domain.ClassFixed), category("supplies", "Office supplies", domain.ClassFlex, "22"), category("software", "Software for work", domain.ClassFixed, "27a"),
		category("clients", "Lunch with clients", domain.ClassFlex, "24b"), category("courses", "Courses", domain.ClassNonMonthly, ""), category("fees", "Bank fees and interest", domain.ClassNonMonthly),
		category("books", "Books", domain.ClassFlex), category("clothes", "Clothes", domain.ClassFlex), category("travel", "Travel", domain.ClassNonMonthly), category("gifts", "Gifts", domain.ClassNonMonthly),
		domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome}, domain.Category{ID: "freelance", Name: "Freelance work", Kind: domain.KindIncome},
		domain.Category{ID: "refund", Name: "Tax refund", Kind: domain.KindIncome})
	kerneltest.Seed(t, app.Fixture, kernel.Budgets, domain.Budget{ID: "eating", Name: "Eating out", CategoryID: "dining", Period: domain.PeriodMonthly, Limit: usd(400_00)})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, slices.Concat(regular(), []domain.Transaction{
		paid("tax", on(4, 9), "IRS", "refund", "checking", 2_160_00), paid("flight", on(7, 18), "Northern Lights Airways", "travel", "card", -1_284_00),
		paid("cottage", on(7, 26), "Dune House", "travel", "card", -640_00), paid("dentist", on(5, 6), "Dr. Osei, dentist", "health", "checking", -380_00),
		paid("coat", on(9, 14), "Outfitters", "clothes", "card", -180_00), paid("coat-back", on(9, 21), "Outfitters", "clothes", "card", 60_00),
		paid("gift", on(12, 14), "Wren & Co", "gifts", "card", -240_00), paid("unsorted", on(10, 23), "Kiosk 4471", "", "checking", -600_00),
		paid("hotel", time.Date(2024, 8, 14, 0, 0, 0, 0, time.UTC), "Grand Hotel Edelweiss", "travel", "francs", -640_00),
	})...)
	kerneltest.Seed(t, app.Fixture, kernel.TxnLinks, domain.TxnLink{ID: "coats", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"coat", "coat-back"}})
	return app
}

func seed(t *testing.T, app *webuitest.App, plan func(*kernel.Tx) error) {
	t.Helper()
	if _, err := app.Do(t.Context(), kernel.Command{Name: "test", Needs: kernel.EditRecords, Plan: plan}); err != nil {
		t.Fatal(err)
	}
}

func paid(id string, day time.Time, payee, categoryID, accountID string, cents int64) domain.Transaction {
	currency := map[string]string{"euros": "EUR", "francs": "CHF"}[accountID]
	if currency == "" {
		currency = "USD"
	}
	return domain.Transaction{ID: id, AccountID: accountID, Date: day, Payee: payee, Desc: payee, Amount: money.New(cents, currency), CategoryID: categoryID, Reviewed: true}
}

// regular are the habits of three years, and each month a transfer to the savings.
func regular() []domain.Transaction {
	var out []domain.Transaction
	for month := first; !month.After(today); month = month.AddDate(0, 1, 0) {
		stamp := month.Format("2006-01")
		for i, h := range habits {
			for _, d := range h.days {
				day, cents := month.AddDate(0, 0, d-1), h.cents
				if month.Year() < today.Year() {
					cents = cents * h.before / 100
				}
				if int(month.Month())%h.every != 0 || cents == 0 || day.After(today) {
					continue
				}
				one := paid(stamp+"-"+strconv.Itoa(i)+"-"+strconv.Itoa(d), day, h.payee, h.category, h.account, cents)
				if h.member != "" {
					one.SetOwners([]string{h.member})
				}
				if h.tag != "" {
					one.Tags = []string{h.tag}
				}
				out = append(out, one)
			}
		}
		from, to := paid(stamp+"-out", month.AddDate(0, 0, 1), "Savings", "", "checking", -500_00), paid(stamp+"-in", month.AddDate(0, 0, 1), "Savings", "", "joint", 500_00)
		from.TransferAccountID, to.TransferAccountID, from.TransferGroupID, to.TransferGroupID = "joint", "checking", stamp, stamp
		out = append(out, from, to)
	}
	return out
}
