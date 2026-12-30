// SPDX-License-Identifier: MIT

package reports

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Detail is what is behind one line.
type Detail struct {
	// Line has as Percent its part of everything that was spent, or came in, also when it is a part.
	Line Line
	// Missing are the currencies without an exchange rate, sorted, of what belongs to the line and is not
	// in its amount. BeforeMissing are those of the time before, which the comparison leaves out: a line
	// that is Fresh had something before when there are any.
	Missing, BeforeMissing []string
	// PartOf are the lines it is a part of, outermost first, with their ID, Name and Kind only.
	PartOf []Line
	// Income says that it came in.
	Income bool
	// Points are its amounts in the Steps of the page.
	Points []Point
	// Parts are what it is made of, and add up to its amount: for a category that has them its
	// subcategories, else shops; for everything else categories. What belongs to a category with
	// subcategories itself is a part with its name. There are none, and PartsBy is empty, when both the
	// category and the shop are settled. Percent is the part of the line. Every part can be opened by its
	// ID, except those of kind NoRate: they come last, one for each currency in Missing, and are not in the
	// amount.
	Parts   []Line
	PartsBy PartsBy
	// Payments are those that belong to it, newest first, and Count how many there are in all. What is
	// Counted of all of them adds up to the amount of the line, without those that are NoRate.
	Payments []Payment
	Count    int
	// BudgetID is the budget of the category, when the line is one and has one.
	BudgetID string
	// CategoryID, MemberID, Shop and Tag are the filters under which Transactions shows the same
	// payments, all of them together. What it adds up can differ: money back on another day and
	// transactions left out of reports count there, and a category has its subcategories.
	CategoryID, MemberID, Shop, Tag string
}

// PartsBy says what the parts of a line are.
type PartsBy string

// What parts can be.
const (
	Subcategories PartsBy = "subcategories"
	Shops         PartsBy = "shops"
	Categories    PartsBy = "categories"
)

// Point is an amount in one step. Missing are the currencies that are not in it.
type Point struct {
	Step    Step
	Amount  money.Money
	Missing []string
}

// Payment is a transaction, or the part of one, that counts toward a line.
type Payment struct {
	TransactionID string
	Name, Account string
	Day           time.Time
	// Counted is what counts. Whole is the transaction as it was paid, when that is something else:
	// because the line has only a part of it, because Returned came back for it, or because it was
	// paid in another currency. Whole and Returned are in the currency of the transaction, and Returned
	// is nil when nothing came back.
	Counted money.Money
	// NoRate says that there is no exchange rate for it. Counted is in the currency of the transaction
	// then, and in no sum.
	NoRate   bool
	Whole    *money.Money
	Returned *money.Money
}
