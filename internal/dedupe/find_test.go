// SPDX-License-Identifier: MIT

package dedupe

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	manual    = domain.TxnSourceManual
	imported  = domain.TxnSourceImported
	scanned   = domain.TxnSourceScanned
	recurring = domain.TxnSourceRecurring
	assistant = domain.TxnSourceAssistant
)

// entry is a payment of $12.00 on a day of June 2026 from the account "chk".
func entry(id, payee string, onDay int, source domain.TxnSource, doc string) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "chk", Desc: payee, Date: day(2026, time.June, onDay),
		Amount: money.New(-12_00, "USD"), Source: source, SourceDocID: doc}
}

// transfer is $12.00 from "chk" to "sav". Both sides have no group, as in older data.
func transfer(id string, onDay int, source domain.TxnSource, doc string) []domain.Transaction {
	from, to := entry(id+"-out", "To savings", onDay, source, doc), entry(id+"-in", "From checking", onDay, source, doc)
	from.TransferAccountID, to.AccountID, to.TransferAccountID, to.Amount = "sav", "sav", "chk", money.New(12_00, "USD")
	return []domain.Transaction{from, to}
}

// told writes groups as "reason a b", with "likely" and "apart" in front.
func told(groups []Copies) []string {
	out := []string{}
	for _, g := range groups {
		words := []string{string(g.Reason)}
		if g.Likely {
			words = append([]string{"likely"}, words...)
		}
		if g.Apart {
			words = append([]string{"apart"}, words...)
		}
		for _, e := range g.Entries {
			words = append(words, e.ID())
		}
		out = append(out, strings.Join(words, " "))
	}
	return out
}

func find(t *testing.T, b Books) []Copies {
	t.Helper()
	b.Rates = currency.Rates{Base: "USD"}
	if b.Accounts == nil {
		b.Accounts = []domain.Account{{ID: "chk", Currency: "USD"}, {ID: "sav", Currency: "USD"}}
	}
	got, err := Find(b)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestFind(t *testing.T) {
	other := func(t domain.Transaction, change func(*domain.Transaction)) domain.Transaction { change(&t); return t }
	corrected := func(t *domain.Transaction) { t.BalanceCheckpointAt = t.Date }
	for _, tt := range []struct {
		name string
		rows []domain.Transaction
		want []string
	}{
		{"typed in and in a file", []domain.Transaction{entry("f", "SHOP", 2, imported, "june"), entry("t", " shop ", 2, manual, "")}, []string{"likely typedAndFile t f"}},
		{"two files", []domain.Transaction{entry("a", "Shop", 2, imported, "june"), entry("b", "Shop", 2, imported, "july")}, []string{"likely twoFiles a b"}},
		{"a scanned receipt and a file", []domain.Transaction{entry("a", "Shop", 2, scanned, "photo"), entry("b", "Shop", 2, imported, "july")}, []string{"likely twoFiles a b"}},
		{"two scanned receipts, same doc", []domain.Transaction{entry("a", "Shop", 2, scanned, "photo"), entry("b", "Shop", 2, scanned, "photo")}, []string{"unknown a b"}},
		{"two scanned receipts, different docs", []domain.Transaction{entry("a", "Shop", 2, scanned, "photo-1"), entry("b", "Shop", 2, scanned, "photo-2")}, []string{"unknown a b"}},
		{"three scanned receipts, same doc", []domain.Transaction{entry("a", "Shop", 2, scanned, "photo"), entry("b", "Shop", 2, scanned, "photo"), entry("c", "Shop", 2, scanned, "photo")}, []string{"unknown a b c"}},
		{"a bill and a file", []domain.Transaction{entry("a", "Shop", 2, recurring, ""), entry("b", "Shop", 2, imported, "june")}, []string{"likely billAndFile a b"}},
		{"a bill and typed in", []domain.Transaction{entry("a", "Shop", 2, recurring, ""), entry("b", "Shop", 2, manual, "")}, []string{"likely billAndTyped a b"}},
		{"the assistant", []domain.Transaction{entry("a", "Shop", 2, assistant, ""), entry("b", "Shop", 2, manual, "")}, []string{"likely assistant a b"}},
		{"one file", []domain.Transaction{entry("a", "Shop", 2, imported, "june"), entry("b", "Shop", 2, imported, "june")}, []string{"sameFile a b"}},
		{"both typed in", []domain.Transaction{entry("a", "Shop", 2, manual, ""), entry("b", "Shop", 2, manual, "")}, []string{"typed a b"}},
		{"nobody noted how", []domain.Transaction{entry("a", "Shop", 2, "", ""), entry("b", "Shop", 2, manual, "")}, []string{"unknown a b"}},
		{"twice by the assistant", []domain.Transaction{entry("a", "Shop", 2, assistant, ""), entry("b", "Shop", 2, assistant, "")}, []string{"unknown a b"}},
		{"three in two ways", []domain.Transaction{entry("a", "Shop", 2, imported, "june"), entry("b", "Shop", 2, imported, "june"), entry("c", "Shop", 2, manual, "")}, []string{"mixed c a b"}},
		{"three by a bill", []domain.Transaction{entry("a", "Shop", 2, recurring, ""), entry("b", "Shop", 2, recurring, ""), entry("c", "Shop", 2, recurring, "")}, []string{"unknown a b c"}},
		{"another payee, account, amount or currency", []domain.Transaction{entry("a", "Shop", 2, manual, ""), entry("b", "Cafe", 2, imported, "june"),
			other(entry("c", "Shop", 2, imported, "june"), func(t *domain.Transaction) { t.AccountID = "sav" }),
			other(entry("d", "Shop", 2, imported, "june"), func(t *domain.Transaction) { t.Amount.Amount = 12_00 }),
			other(entry("e", "Shop", 2, imported, "june"), func(t *domain.Transaction) { t.Amount.Currency = "EUR" })}, []string{"otherName a b"}},

		{"booked five days later", []domain.Transaction{entry("a", "Shop", 2, manual, ""), entry("b", "Shop", 7, imported, "june")}, []string{"days a b"}},
		{"booked six days later", []domain.Transaction{entry("a", "Shop", 2, manual, ""), entry("b", "Shop", 8, imported, "june")}, []string{}},
		{"booked the day before", []domain.Transaction{entry("a", "Shop", 2, manual, ""), entry("b", "Shop", 1, imported, "june")}, []string{"days b a"}},
		{"a coffee every morning", []domain.Transaction{entry("a", "Cafe", 1, imported, "june"), entry("b", "Cafe", 2, imported, "june"), entry("c", "Cafe", 3, imported, "july"),
			entry("d", "Tea", 1, manual, ""), entry("e", "Tea", 2, manual, "")}, []string{"otherName e b", "otherName d a"}},
		{"each with the nearest one", []domain.Transaction{entry("t1", "Cafe", 1, manual, ""), entry("t4", "Cafe", 4, manual, ""), entry("f2", "Cafe", 2, imported, "june"), entry("f5", "Cafe", 5, imported, "june"), entry("f9", "Cafe", 9, imported, "june")},
			[]string{"days t4 f5", "days t1 f2"}},
		{"the same day comes before the next", []domain.Transaction{entry("t", "Cafe", 2, manual, ""), entry("f2", "Cafe", 2, imported, "june"), entry("f3", "Cafe", 3, imported, "june")}, []string{"likely typedAndFile t f2"}},
		{"merged with the entry of a file before", []domain.Transaction{entry("t", "Cafe", 2, manual, "june"), entry("f3", "Cafe", 3, imported, "june")}, []string{}},
		{"nobody noted how, on two days", []domain.Transaction{entry("t", "Cafe", 2, "", ""), entry("f3", "Cafe", 3, imported, "june")}, []string{}},

		{"a bill with another name", []domain.Transaction{entry("b", "Rent", 1, recurring, ""), entry("f", "ACME PROPERTY", 1, imported, "june")}, []string{"billDays b f"}},
		{"a bill with another name, later", []domain.Transaction{entry("b", "Rent", 1, recurring, ""), entry("f", "ACME PROPERTY", 4, imported, "june")}, []string{"billDays b f"}},
		{"a bill with its name, later", []domain.Transaction{entry("b", "Rent", 1, recurring, ""), entry("f", "RENT", 4, imported, "june"), entry("g", "ACME", 1, imported, "june")}, []string{"billDays b f"}},
		{"typed in with another name", []domain.Transaction{entry("b", "Rent", 1, manual, ""), entry("f", "ACME PROPERTY", 1, imported, "june")}, []string{"otherName b f"}},
		{"typed in with another name, six days later", []domain.Transaction{entry("b", "Rent", 1, manual, ""), entry("f", "ACME PROPERTY", 7, imported, "june")}, []string{}},
		{"a bill and typed in with another name", []domain.Transaction{entry("b", "Rent", 1, recurring, ""), entry("t", "Landlord", 3, manual, "")}, []string{"billTyped b t"}},
		{"a bill and typed in with its name, later", []domain.Transaction{entry("b", "Rent", 1, recurring, ""), entry("t", "Rent", 3, manual, "")}, []string{"billTyped b t"}},
		{"a bill, typed in, and a file", []domain.Transaction{entry("b", "Rent", 1, recurring, ""), entry("t", "Landlord", 1, manual, ""), entry("f", "ACME PROPERTY", 1, imported, "june")}, []string{"billDays b f"}},

		{"one transfer", transfer("a", 1, manual, ""), []string{}},
		{"two transfers on one day", slices.Concat(transfer("a", 1, manual, ""), transfer("b", 1, manual, "")), []string{"transfers a-out b-out"}},
		{"two transfers on two days", slices.Concat(transfer("a", 1, manual, ""), transfer("b", 6, imported, "june")), []string{"transfers a-out b-out"}},
		{"two transfers in a week", slices.Concat(transfer("a", 1, manual, ""), transfer("b", 7, imported, "june")), []string{}},
		{"two transfers the bank listed", slices.Concat(transfer("a", 1, imported, "june"), transfer("b", 2, imported, "june")), []string{}},
		{"a transfer and its line in the file of one account", append(transfer("a", 1, manual, ""), entry("f", "ONLINE TRANSFER", 3, imported, "june")), []string{"transferAndFile a-out f"}},
		{"a transfer and its line in the file of the other", append(transfer("a", 1, manual, ""), other(entry("f", "DEPOSIT", 3, imported, "june"),
			func(t *domain.Transaction) { t.AccountID, t.Amount.Amount = "sav", 12_00 })), []string{"transferAndFile a-out f"}},
		{"a transfer the bank listed, and a payment", append(transfer("a", 1, imported, "june"), entry("f", "SHOP", 3, imported, "june")), []string{}},
		{"a transfer and a typed payment", append(transfer("a", 1, manual, ""), entry("f", "SHOP", 1, manual, "")), []string{}},
		{"sides without the other one", []domain.Transaction{transfer("a", 1, imported, "june")[0], transfer("b", 1, imported, "july")[0]}, []string{"likely twoFiles a-out b-out"}},

		{"balance corrections", []domain.Transaction{other(entry("a", "Correction", 1, manual, ""), corrected), other(entry("b", "Correction", 1, manual, ""), corrected)}, []string{}},
		{"the newest first", []domain.Transaction{entry("a", "Shop", 2, manual, ""), entry("b", "Shop", 2, manual, ""), entry("c", "Shop", 9, manual, ""), entry("d", "Shop", 9, manual, "")}, []string{"typed c d", "typed a b"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := told(find(t, Books{Transactions: tt.rows})); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
			slices.Reverse(tt.rows)
			if got := told(find(t, Books{Transactions: tt.rows})); !slices.Equal(got, tt.want) {
				t.Errorf("the other way round: got %q, want %q", got, tt.want)
			}
		})
	}
}

// A bank that listed both, and two due dates that were paid, speak against a copy.
func TestFindWhatTheBankOrABillKnows(t *testing.T) {
	statement := day(2026, time.June, 30)
	at := statement.AddDate(0, 0, 2)
	chk := domain.Account{ID: "chk", Currency: "USD", Reconciliations: []domain.Reconciliation{
		{At: at.AddDate(0, 1, 0), StatementDate: statement.AddDate(0, 1, 0)}, {At: at, StatementDate: statement}}}
	rows := []domain.Transaction{entry("f", "Shop", 2, imported, "june"), entry("t", "Shop", 2, manual, "")}
	books := Books{Transactions: rows, Accounts: []domain.Account{chk, {ID: "sav", Currency: "USD"}}}

	rows[0] = rows[0].MarkCleared(true, at.Add(-time.Hour))
	if got := told(find(t, books)); !slices.Equal(got, []string{"likely typedAndFile t f"}) {
		t.Errorf("one was matched: %q", got)
	}
	rows[1] = rows[1].MarkCleared(true, at.Add(time.Hour))
	if got := told(find(t, books)); !slices.Equal(got, []string{"likely typedAndFile t f"}) {
		t.Errorf("the other one was matched a month later: %q", got)
	}
	rows[1].ClearedAt = at.Add(-time.Minute)
	got := find(t, books)
	if !slices.Equal(told(got), []string{"matched t f"}) || !got[0].Statement.Equal(statement) || !got[0].Has("f") || got[0].Has("x") {
		t.Errorf("both were matched: %+v", got)
	}

	books.Accounts = nil
	books.Links = []domain.TxnLink{domain.BillLink("rent", day(2026, 6, 1), "f", at), domain.BillLink("rent", day(2026, 7, 1), "t", at)}
	if got := told(find(t, books)); !slices.Equal(got, []string{"bills t f"}) {
		t.Errorf("two due dates: %q", got)
	}
	books.Links = books.Links[:1]
	if got := told(find(t, books)); !slices.Equal(got, []string{"likely typedAndFile t f"}) {
		t.Errorf("one due date: %q", got)
	}
}

// What a person said of two names holds for every bill and entry of a file that are called so.
func TestFindTwoNamesThatWereKeptApart(t *testing.T) {
	named := func(t domain.Transaction, payee string) domain.Transaction { t.Payee = payee; return t }
	rows := []domain.Transaction{named(entry("b1", "Internet", 1, recurring, ""), "Fiberline"), named(entry("f1", "CARD", 2, imported, "june"), "SHELL Inc"),
		named(entry("b2", "Internet", 20, recurring, ""), "Fiberline"), named(entry("f2", "CARD", 21, imported, "june"), "Shell")}
	books := Books{Transactions: rows, Name: func(payee string) string { return strings.TrimSuffix(payee, " Inc") }}
	got := find(t, books)
	if !slices.Equal(told(got), []string{"billDays b2 f2", "billDays b1 f1"}) || !slices.Equal(got[1].Names, []string{"fiberline", "shell"}) {
		t.Fatalf("got %+v", got)
	}
	books.ApartNames = keeps("fiberline shell")
	if got := told(find(t, books)); !slices.Equal(got, []string{"apart billDays b2 f2", "apart billDays b1 f1"}) {
		t.Errorf("got %q", got)
	}
	// Another name is still asked about, before the one that is settled.
	books.Transactions = append(rows, named(entry("f3", "CARD", 4, imported, "june"), "FL Telecom"))
	if got := told(find(t, books)); !slices.Equal(got, []string{"apart billDays b2 f2", "billDays b1 f3"}) {
		t.Errorf("got %q", got)
	}
	// The names say nothing about entries that came in another way, or are called the same.
	for source, want := range map[domain.TxnSource]string{manual: "otherName b f", recurring: "billDays b f"} {
		pair := []domain.Transaction{named(entry("b", "", 1, source, ""), "Shell"), named(entry("f", "", 2, imported, "june"), "SHELL Inc")}
		got := find(t, Books{Transactions: pair, Name: books.Name, ApartNames: func(string, string) (bool, error) { return true, nil }})
		if strings.Join(told(got), "") != want || len(got) == 1 && got[0].Names != nil {
			t.Errorf("%s: got %+v", source, got)
		}
	}
	broken := errors.New("unreadable")
	books.ApartNames = func(string, string) (bool, error) { return false, broken }
	if _, err := Find(books); !errors.Is(err, broken) {
		t.Errorf("got %v", err)
	}
}

// CashFlux booked a bill and the bank's file brought the payment on another day.
func TestFindABillThatTheBankBookedLater(t *testing.T) {
	june := func(d int) time.Time { return day(2026, time.June, d) }
	item := func(id string, cadence domain.RecurringCadence, next time.Time) domain.Recurring {
		return domain.Recurring{ID: id, Cadence: cadence, NextDue: next}
	}
	monthly := item("net", domain.CadenceMonthly, day(2028, time.January, 9))
	moved := func(r domain.Recurring, from, to time.Time) []domain.Recurring {
		r.Moves = []domain.DueMove{{From: from, To: to}}
		return []domain.Recurring{r}
	}
	pays := func(id string, due time.Time) domain.TxnLink { return domain.BillLink("net", due, id, due) }
	for _, tt := range []struct {
		name  string
		payee string // of the entry from the file
		day   int    // of the entry from the file; the bill was booked on June 9
		items []domain.Recurring
		links []domain.TxnLink
		want  string
	}{
		{"a day later", "FIBERLINE", 10, []domain.Recurring{monthly}, []domain.TxnLink{pays("b", june(9))}, "likely billDays b f"},
		{"five days later", "Fiberline", 14, []domain.Recurring{monthly}, []domain.TxnLink{pays("b", june(9))}, "likely billDays b f"},
		{"the day before", "Fiberline", 8, []domain.Recurring{monthly}, []domain.TxnLink{pays("b", june(9))}, "likely billDays f b"},
		{"another name", "FL Telecom", 10, []domain.Recurring{monthly}, []domain.TxnLink{pays("b", june(9))}, "billDays b f"},
		{"no due date was paid", "Fiberline", 10, []domain.Recurring{monthly}, nil, "billDays b f"},
		{"the bill is gone", "Fiberline", 10, nil, []domain.TxnLink{pays("b", june(9))}, "billDays b f"},
		{"each paid one", "Fiberline", 10, []domain.Recurring{monthly}, []domain.TxnLink{pays("b", june(9)), pays("f", day(2026, time.July, 9))}, "bills b f"},
		{"both paid the same one", "Fiberline", 10, []domain.Recurring{monthly}, []domain.TxnLink{pays("b", june(9)), pays("f", june(9))}, "billDays b f"},
		{"every week, a day later", "Fiberline", 10, []domain.Recurring{item("net", domain.CadenceWeekly, june(16))}, []domain.TxnLink{pays("b", june(9))}, "likely billDays b f"},
		{"every week, nearer to the next", "Fiberline", 13, []domain.Recurring{item("net", domain.CadenceWeekly, june(16))}, []domain.TxnLink{pays("b", june(9))}, "billDays b f"},
		{"every day", "Fiberline", 10, []domain.Recurring{item("net", domain.CadenceDaily, june(16))}, []domain.TxnLink{pays("b", june(9))}, "billDays b f"},
		{"another rhythm then", "Fiberline", 10, []domain.Recurring{monthly}, []domain.TxnLink{pays("b", june(9)), pays("elsewhere", june(12))}, "billDays b f"},
		{"the next one was moved away", "Fiberline", 13, moved(item("net", domain.CadenceWeekly, june(16)), june(16), june(25)), []domain.TxnLink{pays("b", june(9))}, "likely billDays b f"},
		{"the next one was moved here", "Fiberline", 10, moved(monthly, day(2026, time.July, 9), june(12)), []domain.TxnLink{pays("b", june(9))}, "billDays b f"},
		{"its own day was moved", "Fiberline", 10, moved(monthly, june(9), june(10)), []domain.TxnLink{pays("b", june(9))}, "likely billDays b f"},
		{"another one was paid and had been moved away", "Fiberline", 10, moved(monthly, june(12), june(28)), []domain.TxnLink{pays("b", june(9)), pays("elsewhere", june(12))}, "likely billDays b f"},
	} {
		rows := []domain.Transaction{entry("b", "Fiberline", 9, recurring, ""), entry("f", tt.payee, tt.day, imported, "june")}
		if got := told(find(t, Books{Transactions: rows, Links: tt.links, Recurring: tt.items})); !slices.Equal(got, []string{tt.want}) {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

// Two real payments of one amount to one payee within a few days stay two payments.
func TestFindTwoRealPaymentsWithinAFewDays(t *testing.T) {
	june := func(d int) time.Time { return day(2026, time.June, d) }
	first, second := entry("f1", "Fiberline", 10, imported, "june"), entry("f2", "Fiberline", 12, imported, "june")
	if got := told(find(t, Books{Transactions: []domain.Transaction{first, second}})); len(got) != 0 {
		t.Errorf("two of the bank: %q", got)
	}
	// With a bill of the day before, only the nearer one is proposed to be the bill, and the other one is left alone.
	books := Books{
		Transactions: []domain.Transaction{entry("b", "Fiberline", 9, recurring, ""), second, first},
		Recurring:    []domain.Recurring{{ID: "net", Cadence: domain.CadenceMonthly, NextDue: day(2026, time.July, 9)}},
		Links:        []domain.TxnLink{domain.BillLink("net", june(9), "b", june(9))},
	}
	if got := told(find(t, books)); !slices.Equal(got, []string{"likely billDays b f1"}) {
		t.Errorf("a bill and two of the bank: %q", got)
	}
	// The other one came first and the person said that it is another payment. The bill's own is still found.
	books.Apart = keeps("b f2")
	if got := told(find(t, books)); !slices.Equal(got, []string{"likely billDays b f1"}) {
		t.Errorf("one was kept apart: %q", got)
	}
	books.Transactions = books.Transactions[:2]
	if got := find(t, books); len(got) != 1 || !got[0].Apart {
		t.Errorf("what was kept apart is asked about again: %+v", got)
	}
}

// keeps is the answer of a person who kept entries apart: "a b" stands for the two.
func keeps(pairs ...string) func(a, b string) (bool, error) {
	return func(a, b string) (bool, error) {
		return slices.Contains(pairs, a+" "+b) || slices.Contains(pairs, b+" "+a), nil
	}
}

func TestFindAfterSomebodyKeptThemApart(t *testing.T) {
	three := []domain.Transaction{entry("a", "Shop", 2, manual, ""), entry("b", "Shop", 2, manual, ""), entry("c", "Shop", 2, manual, "")}
	days := []domain.Transaction{entry("t", "Cafe", 1, manual, ""), entry("f2", "Cafe", 2, imported, "june"), entry("f3", "Cafe", 3, imported, "june")}
	coffees := []domain.Transaction{entry("t1", "Cafe", 1, manual, ""), entry("t2", "Cafe", 1, manual, ""), entry("f1", "Cafe", 3, imported, "june"), entry("f2", "Cafe", 3, imported, "june")}
	for _, tt := range []struct {
		name  string
		rows  []domain.Transaction
		apart []string
		want  []string
	}{
		{"two of two", three[:2], []string{"a b"}, []string{"apart typed a b"}},
		{"a third one joins", three, []string{"a b"}, []string{"typed a b c"}},
		{"three of three", three, []string{"a b", "a c", "c b"}, []string{"apart typed a b c"}},
		{"the next one is asked about", days, []string{"t f2"}, []string{"days t f3"}},
		{"none is left", days, []string{"t f2", "t f3"}, []string{"apart days t f2"}},
		{"the bank lists them later", coffees, []string{"t1 t2", "f1 f2"}, []string{"days t1 f1", "days t2 f2"}},
		{"transfers", slices.Concat(transfer("a", 1, manual, ""), transfer("b", 2, manual, "")), []string{"a-out b-out"}, []string{"apart transfers a-out b-out"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := told(find(t, Books{Transactions: tt.rows, Apart: keeps(tt.apart...)})); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
	broken := errors.New("unreadable")
	for _, rows := range [][]domain.Transaction{three, days} {
		if _, err := Find(Books{Transactions: rows, Apart: func(string, string) (bool, error) { return false, broken }}); !errors.Is(err, broken) {
			t.Errorf("got %v", err)
		}
	}
}

// Whatever is in the ledger: the order of its rows does not matter, no transaction is in two groups, a
// group has two entries or more of one amount within a few days, and keeping every group apart comes to
// an end with nothing open.
func TestFindOnAnyLedger(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	sources := []domain.TxnSource{manual, imported, imported, scanned, recurring, assistant, ""}
	for round := range 400 {
		var rows []domain.Transaction
		for i := range 2 + random.IntN(14) {
			source := sources[random.IntN(len(sources))]
			doc := ""
			if source == imported {
				doc = []string{"june", "july", ""}[random.IntN(3)]
			}
			id, on := fmt.Sprintf("%d", i), 1+random.IntN(9)
			if random.IntN(4) == 0 {
				rows = append(rows, transfer(id, on, source, doc)...)
			} else {
				rows = append(rows, entry(id, []string{"Shop", "Cafe"}[random.IntN(2)], on, source, doc))
			}
		}
		apart := map[string]bool{}
		books := Books{Transactions: rows, Apart: func(a, b string) (bool, error) { return apart[min(a, b)+" "+max(a, b)], nil }}
		for step := 0; ; step++ {
			got := find(t, books)
			shuffled := slices.Clone(rows)
			random.Shuffle(len(rows), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
			again := books
			again.Transactions = shuffled
			if other := told(find(t, again)); !slices.Equal(told(got), other) {
				t.Fatalf("round %d: %q in one order, %q in another", round, told(got), other)
			}
			seen := map[string]bool{}
			open := false
			for _, g := range got {
				first := g.Entries[0].From
				for _, e := range g.Entries {
					if len(g.Entries) < 2 || daysApart(first, e.From) > Near || e.From.Amount.Abs() != first.Amount.Abs() {
						t.Fatalf("round %d: %+v", round, g)
					}
					for _, row := range e.Rows() {
						if seen[row.ID] {
							t.Fatalf("round %d: %s is in two groups: %q", round, row.ID, told(got))
						}
						seen[row.ID] = true
					}
					for _, o := range g.Entries {
						apart[min(e.ID(), o.ID())+" "+max(e.ID(), o.ID())] = true
					}
				}
				open = open || !g.Apart
			}
			if !open {
				break
			}
			if step > 200 {
				t.Fatalf("round %d: it goes on asking: %q", round, told(got))
			}
		}
	}
}

func TestApartText(t *testing.T) {
	text, err := ApartText([]string{"b", "a", "b"})
	if err != nil || text != `["a","b"]` {
		t.Errorf("got %q, %v", text, err)
	}
	if ids, err := ReadApart(text); err != nil || !slices.Equal(ids, []string{"a", "b"}) {
		t.Errorf("got %v, %v", ids, err)
	}
	if text, err := ApartText(nil); text != "" || err != nil {
		t.Errorf("nothing is kept: %q, %v", text, err)
	}
	if ids, err := ReadApart(""); ids != nil || err != nil {
		t.Errorf("got %v, %v", ids, err)
	}
	if _, err := ReadApart("{"); err == nil {
		t.Error("broken text was read")
	}
	if ApartName("a") == ApartName("b") {
		t.Error("two entries share a name")
	}
}

func BenchmarkFind(b *testing.B) {
	var rows []domain.Transaction
	for i := range 20_000 {
		t := entry(fmt.Sprintf("%06d", i), fmt.Sprintf("Shop %d", i%300), 1, imported, "file")
		t.Date = t.Date.AddDate(0, 0, i/10)
		t.Amount.Amount = -int64(i%977) - 1
		rows = append(rows, t)
	}
	books := Books{Transactions: rows, Rates: currency.Rates{Base: "USD"}}
	for b.Loop() {
		if _, err := Find(books); err != nil {
			b.Fatal(err)
		}
	}
}

// Two files booked one line of the bank, and one of the two has been moved and renamed since.
func TestFindWhatTwoFilesBooked(t *testing.T) {
	typed := entry("typed", "Landlord", 1, manual, "")
	file := entry("file", "RENT MARKET ST", 28, imported, "ofx")
	from, to := transfer("move", 3, imported, "csv")[0], transfer("move", 3, imported, "csv")[1]
	other := entry("other", "TO SAVINGS", 20, imported, "ofx")
	more := transfer("again", 22, imported, "ofx")
	dearer := entry("dearer", "RENT", 28, imported, "ofx")
	dearer.Amount = money.New(-13_00, "USD")
	for name, c := range map[string]struct {
		rows  []domain.Transaction
		twice [2]string
		want  []string
	}{
		"typed in and confirmed": {[]domain.Transaction{typed, file}, [2]string{"file", "typed"}, []string{"likely typedAndFile typed file"}},
		"both from files":        {[]domain.Transaction{entry("csv", "Rent", 1, imported, "csv"), file}, [2]string{"csv", "file"}, []string{"likely twoFiles csv file"}},
		"nobody noted how":       {[]domain.Transaction{entry("csv", "Rent", 1, "", ""), file}, [2]string{"csv", "file"}, []string{"likely twoFiles csv file"}},
		"one is a transfer":      {[]domain.Transaction{from, to, other}, [2]string{"move-out", "other"}, []string{"transferAndFile move-out other"}},
		"both are":               {append([]domain.Transaction{from, to}, more...), [2]string{"again-in", "move-in"}, []string{"transfers move-out again-out"}},
		"the same transfer":      {[]domain.Transaction{from, to}, [2]string{"move-in", "move-out"}, []string{}},
		"another amount":         {[]domain.Transaction{typed, dearer}, [2]string{"dearer", "typed"}, []string{}},
		"gone":                   {[]domain.Transaction{typed}, [2]string{"file", "typed"}, []string{}},
	} {
		got, err := Find(Books{Transactions: c.rows, Accounts: []domain.Account{{ID: "chk", Currency: "USD"}, {ID: "sav", Currency: "USD"}}, Twice: [][2]string{c.twice}})
		if err != nil || !slices.Equal(told(got), c.want) {
			t.Errorf("%s: got %q, %v, want %q", name, told(got), err, c.want)
		}
	}
}

// Each bank gives a transfer its own day. A file books both sides on the day of its own bank, so the side on the
// other account says nothing about what the bank of that account listed.
func TestFindATransferThatEachBankHas(t *testing.T) {
	fromChecking, fromSavings := transfer("a", 8, imported, "csv"), transfer("b", 6, imported, "ofx")
	line := entry("line", "FROM CHECKING", 6, imported, "ofx")
	line.AccountID, line.Amount = fromChecking[1].AccountID, fromChecking[1].Amount
	of := map[string]string{"csv": "chk", "ofx": "sav"}
	elsewhere := func(x domain.Transaction) (bool, error) { return of[x.SourceDocID] != x.AccountID, nil }
	never := func(domain.Transaction) (bool, error) { return false, nil }
	for name, c := range map[string]struct {
		rows      []domain.Transaction
		elsewhere func(domain.Transaction) (bool, error)
		want      []string
	}{
		"both files made a transfer":      {append(slices.Clone(fromChecking), fromSavings...), elsewhere, []string{"transfers b-out a-out"}},
		"one made a transfer":             {append(slices.Clone(fromChecking), line), elsewhere, []string{"transferAndFile line a-out"}},
		"each account listed both":        {append(slices.Clone(fromChecking), fromSavings...), never, []string{}},
		"its account listed both":         {append(slices.Clone(fromChecking), line), never, []string{}},
		"nobody knows where files are of": {append(slices.Clone(fromChecking), line), nil, []string{}},
	} {
		got, err := Find(Books{Transactions: c.rows, Accounts: []domain.Account{{ID: "chk", Currency: "USD"}, {ID: "sav", Currency: "USD"}}, Elsewhere: c.elsewhere})
		if err != nil || !slices.Equal(told(got), c.want) {
			t.Errorf("%s: got %q, %v, want %q", name, told(got), err, c.want)
		}
	}
	failed := errors.New("not readable")
	for _, rows := range [][]domain.Transaction{append(slices.Clone(fromChecking), fromSavings...), append(slices.Clone(fromChecking), line)} {
		if _, err := Find(Books{Transactions: rows, Elsewhere: func(domain.Transaction) (bool, error) { return false, failed }}); !errors.Is(err, failed) {
			t.Errorf("got %v", err)
		}
	}
}

// Two equal payments on one day, in two files. The first two were joined, and the one that is left of each file
// belongs together.
func TestSuggestedKnowsTheLinesOfTheBank(t *testing.T) {
	joined, two, other := entry("a", "Tea", 1, imported, "ofx"), entry("b", "Tea", 1, imported, "ofx"), entry("c", "Tea", 1, imported, "csv")
	typed := entry("typed", "Tea", 1, manual, "")
	for _, c := range []struct {
		rows []domain.Transaction
		want string
	}{
		{[]domain.Transaction{joined, two, other}, "b c"},
		{[]domain.Transaction{typed, two, other}, "typed b c"},
	} {
		got, err := Find(Books{Transactions: c.rows, Twice: [][2]string{{"b", "gone"}, {"b", "c"}}})
		if err != nil || len(got) != 1 {
			t.Fatalf("got %+v, %v", got, err)
		}
		var ids []string
		for _, e := range got[0].Suggested() {
			ids = append(ids, e.ID())
		}
		if strings.Join(ids, " ") != c.want {
			t.Errorf("suggested %v, want %s", ids, c.want)
		}
	}
}

func TestReadKey(t *testing.T) {
	want := entry("a", "RENT | Market  St", 15, imported, "csv")
	account, on, amount, text, ok := ReadKey(Key(want))
	if !ok || account != "chk" || !on.Equal(want.Date) || amount != -12_00 || text != "rent | market st" {
		t.Errorf("got %q %v %d %q %v", account, on, amount, text, ok)
	}
	for _, bad := range []string{"", "chk|2026-06-15|-1200|USD", "chk|June|-1200|USD|rent", "chk|2026-06-15|twelve|USD|rent"} {
		if _, _, _, _, ok := ReadKey(bad); ok {
			t.Errorf("%q was read", bad)
		}
	}
}

func TestSuggestedTakesOneOfEachOrigin(t *testing.T) {
	typed, one, two, other := entry("typed", "Shop", 1, manual, ""), entry("one", "Shop", 1, imported, "a"), entry("two", "Shop", 1, imported, "a"), entry("other", "Shop", 1, imported, "b")
	for _, tc := range []struct {
		of   []domain.Transaction
		want string
	}{
		{[]domain.Transaction{one, two}, "one two"}, // a person has to look at two in any case
		{[]domain.Transaction{typed, one, two}, "typed one"},
		{[]domain.Transaction{typed, one, two, other}, "typed one other"},
		{[]domain.Transaction{one, two, two}, "one two two"},
	} {
		var group Copies
		for _, row := range tc.of {
			group.Entries = append(group.Entries, Entry{From: row})
		}
		var got []string
		for _, e := range group.Suggested() {
			got = append(got, e.ID())
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("suggested %v, want %s", got, tc.want)
		}
	}
}
