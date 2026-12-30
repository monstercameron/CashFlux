// SPDX-License-Identifier: MIT

package documents

import (
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/money"
)

func exampleDay(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func exampleUSD(minor int64) money.Money { return money.New(minor, "USD") }

func exampleAmount(minor int64) *money.Money {
	amount := exampleUSD(minor)
	return &amount
}

var (
	exampleAccounts = []documents.Choice{
		{ID: "checking", Name: "Everyday Checking"}, {ID: "card", Name: "Sapphire Card"},
		{ID: "euro", Name: "Reisekonto for the summers with the grandparents in Freiburg"}, {ID: "savings", Name: "Rainy day"}, {ID: "wallet", Name: "Wallet"},
	}
	exampleCategories = []documents.Choice{
		{ID: "coffee", Name: "Coffee and snacks"}, {ID: "eating", Name: "Eating out"}, {ID: "food", Name: "Groceries"},
		{ID: "home", Name: "Rent"}, {ID: "salary", Name: "Salary"}, {ID: "shopping", Name: "Shopping"}, {ID: "travel", Name: "Travel"},
	}
)

func nameOf(choices []documents.Choice, id string) string {
	for _, choice := range choices {
		if choice.ID == id {
			return choice.Name
		}
	}
	return ""
}

// count makes the counts and sums fit the lines.
func (s *sample) count() {
	if s.Unread || s.detail.NoLines {
		return
	}
	s.Counts = documents.Counts{Need: len(s.Lines.Need), New: len(s.Lines.New), Here: len(s.Lines.Here), Left: len(s.Lines.Left)}
	s.Counts.Lines = s.Counts.Need + s.Counts.New + s.Counts.Here + s.Counts.Left
	s.NoCategory, s.Sums.In, s.Sums.Out = 0, exampleUSD(0), exampleUSD(0)
	s.SameIDs = nil
	for _, line := range s.Lines.New {
		if line.CategoryID == "" {
			s.NoCategory++
		}
		if line.Amount.IsPositive() {
			s.Sums.In = exampleUSD(s.Sums.In.Amount + line.Amount.Amount)
		} else {
			s.Sums.Out = exampleUSD(s.Sums.Out.Amount - line.Amount.Amount)
		}
	}
	for _, line := range s.Lines.Need {
		if line.Doubt == documents.DoubtSame {
			s.SameIDs = append(s.SameIDs, line.ID)
		}
	}
	if s.Sums.Before != nil {
		s.Sums.After = exampleAmount(s.Sums.Before.Amount + s.Sums.In.Amount - s.Sums.Out.Amount)
	}
}

// take removes a line from where it is.
func (s *sample) take(id string) (documents.Line, bool) {
	for _, lines := range []*[]documents.Line{&s.Lines.Need, &s.Lines.New, &s.Lines.Here, &s.Lines.Left} {
		if i := slices.IndexFunc(*lines, func(line documents.Line) bool { return line.ID == id }); i >= 0 {
			line := (*lines)[i]
			*lines = slices.Delete(slices.Clone(*lines), i, i+1)
			return line, true
		}
	}
	return documents.Line{}, false
}

// put adds a line where its state says, in the order of the file.
func (s *sample) put(line documents.Line) {
	at := map[documents.State]*[]documents.Line{documents.StateNew: &s.Lines.New, documents.StateHere: &s.Lines.Here, documents.StateLeft: &s.Lines.Left}[line.State]
	*at = append(slices.Clone(*at), line)
	slices.SortStableFunc(*at, func(a, b documents.Line) int { return a.Number - b.Number })
}

// How a payment got into the books.
const byHand, recurring, imported = "manual", "recurring", "imported"

// set gives a value of the kernel's own kind of text to a field.
func set[T ~string](field *T, value string) { *field = T(value) }

// exampleReview is a file with one line of every kind.
func exampleReview(id, file, accountID string) documents.Review {
	other := func(id, name string, day int, minor int64, account, category, source string) documents.Other {
		out := documents.Other{TransactionID: id, Name: name, Day: exampleDay(12, day), Amount: exampleUSD(minor), Account: account, Category: category}
		set(&out.Source, source)
		return out
	}
	number := 0
	line := func(day int, text string, minor int64, category string) documents.Line {
		number++
		return documents.Line{
			ID: fmt.Sprintf("%s-%d", id, number), Number: number, Raw: fmt.Sprintf("12/%02d/2026,%s,%s", day, text, exampleUSD(minor).Format(2)), Day: exampleDay(12, day), Text: text,
			Amount: exampleAmount(minor), State: documents.StateNew, CategoryID: category, Category: nameOf(exampleCategories, category),
		}
	}
	doubt := func(line documents.Line, doubt documents.Doubt, others ...documents.Other) documents.Line {
		line.State, line.Doubt, line.Others = documents.StateNeed, doubt, others
		return line
	}
	bad := line(5, "RENT", 0, "")
	bad.Raw, bad.Amount, bad.State, bad.Doubt, bad.Problem = "12/05/2026,RENT,1.200,00", nil, documents.StateNeed, documents.DoubtUnreadable, documents.UnreadableAmount
	deleted := doubt(line(9, "STREAMFLIX MONTHLY", -1599, "shopping"), documents.DoubtDeleted)
	deleted.Deleted = exampleDay(12, 11)
	lines := documents.Lines{
		Need: []documents.Line{
			bad,
			doubt(line(3, "SQ *BLUE BOTTLE 123", -550, "coffee"), documents.DoubtSame, other("blue", "Blue Bottle", 3, -550, "Everyday Checking", "Coffee and snacks", byHand)),
			doubt(line(6, "CITY POWER AND WATER AUTOPAY 88120", -8418, "home"), documents.DoubtSame, other("power", "City Power", 4, -8418, "Everyday Checking", "Rent", recurring)),
			deleted,
			doubt(line(10, "ONLINE PAYMENT THANK YOU", -50000, ""), documents.DoubtTransfer, other("paid", "Payment received", 11, 50000, "Sapphire Card", "", imported)),
		},
		New: []documents.Line{
			line(1, "ACME INTERNATIONAL HOLDINGS PAYROLL", 1245018000, "salary"), line(2, "CORNER MARKET", -4210, "food"), line(7, "NOODLE BAR", -2350, "eating"),
			line(8, "PAYPAL *THE VERY LONG NAME OF A SHOP THAT SELLS LAMPS", -12999, ""), line(12, "CORNER MARKET", -3875, "food"),
		},
	}
	seen := line(1, "RENT DECEMBER", -120000, "home")
	seen.State, seen.TransactionID = documents.StateHere, "rent"
	lines.Here = []documents.Line{seen}
	return documents.Review{
		Row: documents.Row{
			ID: id, File: file, Account: nameOf(exampleAccounts, accountID), Kind: documents.Statement, From: exampleDay(12, 1), To: exampleDay(12, 18), At: exampleDay(12, 20),
		},
		Today: exampleDay(12, 20), Stamp: "1", CanEdit: true, AccountID: accountID, Currency: "USD", Accounts: exampleAccounts, OtherAccounts: exampleAccounts, Categories: exampleCategories, Lines: lines,
		Questions: []documents.Question{
			{Kind: documents.QuestionAccount, Options: exampleAccounts, Chosen: accountID, Open: accountID == ""},
			{Kind: documents.QuestionOrder, Example: "12/03", Options: []documents.Choice{{ID: "2026-12-03"}, {ID: "2026-03-12"}}, Chosen: "2026-12-03"},
			{Kind: documents.QuestionSign, Example: "CORNER MARKET -42.10", Options: []documents.Choice{{ID: documents.SignMinus}, {ID: documents.SignPlus}}, Chosen: documents.SignMinus},
		},
		Columns: []documents.FileColumn{{Name: "Date", Is: documents.ColumnDay}, {Name: "Description", Is: documents.ColumnText}, {Name: "Amount", Is: documents.ColumnAmount}},
		Sums:    documents.Sums{Before: exampleAmount(120450)},
		Check:   &documents.Check{Start: exampleAmount(120450), End: exampleAmount(1244930616), Off: exampleAmount(0), From: exampleDay(12, 1), To: exampleDay(12, 18)},
	}
}

// exampleReceipt is a receipt that may belong to one of two payments.
func exampleReceipt(id, file string) documents.Review {
	item := func(n int, text string, minor int64, category string) documents.ReceiptLine {
		return documents.ReceiptLine{ID: fmt.Sprintf("%s-item-%d", id, n), Text: text, Amount: exampleUSD(minor), CategoryID: category, Category: nameOf(exampleCategories, category)}
	}
	r := documents.Review{
		Row:   documents.Row{ID: id, File: file, Kind: documents.Receipt, Shop: "Corner Market", Total: exampleAmount(4210), From: exampleDay(12, 12), To: exampleDay(12, 12), At: exampleDay(12, 20)},
		Today: exampleDay(12, 20), Stamp: "1", CanEdit: true, Currency: "USD", Accounts: exampleAccounts, Categories: exampleCategories,
		Receipt: &documents.ReceiptSheet{Shop: "Corner Market", Day: exampleDay(12, 12), Total: exampleUSD(4210), Rest: exampleUSD(312), Lines: []documents.ReceiptLine{
			item(1, "Bread, eggs and milk", 1649, "food"), item(2, "Laundry detergent", 1450, ""), item(3, "Sandwich to go", 799, "eating"),
		}},
	}
	r.Lines.Need = []documents.Line{{
		ID: id + "-1", Number: 1, Raw: "Corner Market 42.10", Day: exampleDay(12, 12), Text: "Corner Market", Amount: exampleAmount(-4210), State: documents.StateNeed, Doubt: documents.DoubtPayment,
		PaidFrom: exampleAccounts,
		Others: []documents.Other{
			{TransactionID: "a", Name: "Corner Market", Day: exampleDay(12, 12), Amount: exampleUSD(-4210), Account: "Everyday Checking", Category: "Groceries", Source: imported, File: "June.csv"},
			{TransactionID: "b", Name: "Cornerstone Cafe", Day: exampleDay(12, 13), Amount: exampleUSD(-4210), Account: "Sapphire Card", Source: byHand},
		},
	}}
	return r
}

// exampleImports are three unfinished imports and some finished ones, one of them from before lines
// were kept.
func exampleImports() []*sample {
	orders := exampleReview("orders", "Orders 2026 from the big online shop.csv", "card")
	orders.Kind, orders.Questions, orders.Columns, orders.Check, orders.Sums = documents.Orders, nil, nil, nil, documents.Sums{}
	orders.Lines = documents.Lines{Need: orders.Lines.Need[1:2], New: orders.Lines.New[1:]}
	orders.Lines.Need[0].Doubt, orders.Lines.Need[0].PaidFrom = documents.DoubtPayment, exampleAccounts
	photo := documents.Review{Row: documents.Row{ID: "photo", File: "receipt.jpg", Kind: documents.Receipt, At: exampleDay(12, 19), Unread: true}, Today: exampleDay(12, 20), CanEdit: true}
	out := []*sample{{Review: exampleReview("june", "June.csv", "checking")}, {Review: photo}, {Review: orders}, {Review: exampleReceipt("receipt", "receipt-corner-market.png")}}

	may := &sample{Review: exampleReview("may", "May.pdf", "card"), done: true, detail: documents.Details{Changed: 3, Ticked: 1, CanTakeBack: true, FileID: "copy"}}
	may.From, may.To, may.At, may.Off = exampleDay(4, 5), exampleDay(5, 4), exampleDay(5, 6), exampleAmount(-1240)
	may.Check = &documents.Check{Start: exampleAmount(120450), End: exampleAmount(249110), Off: may.Off, From: may.From, To: may.To, Line: 4}
	may.Lines.Left, may.Lines.Need = may.Lines.Need[:1], nil
	old := &sample{Review: documents.Review{Row: documents.Row{ID: "old", Kind: documents.Statement, At: exampleDay(2, 3), Counts: documents.Counts{Lines: 212, New: 212}}}, done: true, detail: documents.Details{NoLines: true}}
	back := &sample{Review: exampleReview("back", "Umsaetze-Reisekonto-2026-03-31-Kontoauszug-komplett.csv", "euro"), done: true, detail: documents.Details{TakenBackAt: exampleDay(4, 2)}}
	back.TakenBack, back.At, back.Lines.Need, back.From, back.To = true, exampleDay(4, 1), nil, exampleDay(3, 1), exampleDay(3, 31)
	waits := &sample{Review: exampleReceipt("waits", "photo-2026-12-01.jpg"), done: true, detail: documents.Details{CanTakeBack: true}}
	waits.Waits, waits.At, waits.Lines = true, exampleDay(12, 1), documents.Lines{New: waits.Lines.Need}
	out = append(out, waits, may, back, old)
	for _, s := range out {
		s.count()
	}
	return out
}
