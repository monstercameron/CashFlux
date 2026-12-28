// SPDX-License-Identifier: MIT

package documents

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

const till = "CORNER MARKET\n06/14/2026\nBread 3.20\nMilk 1.10\nTax 0.20\nTOTAL 4.50\nVISA 4.50\n"

// receipt reads a pasted receipt.
func (h home) receipt(id, text string, file File) Review {
	h.Helper()
	file.Data = []byte(text)
	if _, err := h.s.Read(h.Context(), id, file); err != nil {
		h.Fatal(err)
	}
	return h.review(id)
}

func (h home) transaction(id string) domain.Transaction {
	h.Helper()
	for _, t := range kerneltest.All(h, h.Fixture, kernel.Transactions) {
		if t.ID == id {
			return t
		}
	}
	h.Fatalf("there is no transaction %q", id)
	return domain.Transaction{}
}

func split2(t domain.Transaction) map[string]int64 {
	out := map[string]int64{}
	for _, s := range t.Splits {
		out[s.CategoryID] += s.Amount.Amount
	}
	return out
}

func TestAReceiptDividesItsPayment(t *testing.T) {
	h := newHome(t)
	h.typed("payment", on(time.June, 16), "SQ *CORNER", -4_50)
	h.typed("other", on(time.June, 16), "Something else", -4_51)
	before := h.transaction("payment")
	r := h.receipt("till", till, File{})
	if r.Kind != Receipt || r.Counts != (Counts{Lines: 1, Need: 1}) || r.Lines.Need[0].Doubt != DoubtPayment || len(r.Lines.Need[0].Others) != 1 ||
		r.Lines.Need[0].Others[0].TransactionID != "payment" {
		t.Fatalf("got %+v", r.Lines)
	}
	sheet := r.Receipt
	if sheet.Shop != "CORNER MARKET" || !sheet.Day.Equal(on(time.June, 14)) || sheet.Total.Amount != 4_50 || !sheet.Rest.IsZero() || len(sheet.Lines) != 3 {
		t.Fatalf("got %+v", sheet)
	}
	h.ok(h.s.Categorize(t.Context(), "till", "food", sheet.Lines[0].ID, sheet.Lines[1].ID))
	h.ok(h.s.Categorize(t.Context(), "till", "home", sheet.Lines[2].ID))
	if r = h.decide("till", Decision{Kind: Same}, "1"); r.Counts != (Counts{Lines: 1, Here: 1}) {
		t.Fatalf("got %+v", r.Counts)
	}
	h.add("till")
	after := h.transaction("payment")
	if got := split2(after); !reflect.DeepEqual(got, map[string]int64{"food": -4_30, "home": -20}) || after.Payee != "CORNER MARKET" || !after.SplitsReconcile() {
		t.Errorf("got %+v", after)
	}
	if d := h.details("till"); d.Lines.Here[0].TransactionID != "payment" || d.Account != "Checking" || d.Waits {
		t.Errorf("got %+v", d)
	}
	// The same receipt again, as a photo would tell it, is there.
	if r = h.receipt("twice", till+"Thanks", File{}); r.Counts != (Counts{Lines: 1, Here: 1}) {
		t.Errorf("got %+v", r.Counts)
	}
	h.ok(h.s.Discard(t.Context(), "twice"))
	h.ok(h.s.TakeBack(t.Context(), "till", ChangedAsk))
	if got := h.transaction("payment"); !reflect.DeepEqual(got, before) {
		t.Errorf("taken back:\n got %+v\nwant %+v", got, before)
	}
	if r = h.receipt("anew", till, File{}); r.Counts.Need != 1 {
		t.Errorf("got %+v", r.Counts)
	}
}

// A receipt divided a payment, and something else in the same command filed it. Taking the receipt back
// still gives the payment back what it was (#805).
func TestAReceiptIsTakenBackThoughTheSameCommandFiledItsPayment(t *testing.T) {
	h := newHome(t)
	h.typed("payment", on(time.June, 16), "SQ *CORNER", -4_50)
	before := h.transaction("payment")
	files := kernel.Hook{Name: "test.file", Tables: []string{kernel.Documents.Table()}, Run: func(tx *kernel.Tx) error {
		rows, err := kernel.Deltas(tx, kernel.Transactions)
		for _, d := range rows {
			if err == nil && len(d.After.Splits) > 0 {
				d.After.CategoryID, d.After.Splits = "home", nil
				err = kernel.Put(tx, kernel.Transactions, *d.After)
			}
		}
		return err
	}}
	k, err := kernel.New(kernel.Config{Storage: h.Store, Clock: h.Clock, Identity: h.Identity,
		Reactions: append([]kernel.Hook{files}, Reactions()...), Invariants: Invariants(), VerifyReads: true})
	if err != nil {
		t.Fatal(err)
	}
	h.Kernel, h.s = k, newService(k, nil)
	r := h.receipt("till", till, File{TransactionID: "payment"})
	h.ok(h.s.Categorize(t.Context(), "till", "food", r.Receipt.Lines[0].ID, r.Receipt.Lines[1].ID))
	h.ok(h.s.Categorize(t.Context(), "till", "home", r.Receipt.Lines[2].ID))
	h.add("till")
	if got := h.transaction("payment"); got.CategoryID != "home" || len(got.Splits) != 0 {
		t.Fatalf("nothing filed it: %+v", got)
	}
	h.ok(h.s.TakeBack(t.Context(), "till", ChangedAsk))
	if got := h.transaction("payment"); !reflect.DeepEqual(got, before) {
		t.Errorf("got %+v, want %+v", got, before)
	}
}

// A receipt that comes before its bank line waits, and is not booked a second time (#617).
func TestAReceiptWaitsForItsPayment(t *testing.T) {
	h := newHome(t)
	r := h.receipt("till", till, File{})
	_, err := h.s.Add(t.Context(), "till", r.Stamp)
	refused(t, err, ProblemOpen)
	if r = h.decide("till", Decision{Kind: Wait}, "1"); r.Counts != (Counts{Lines: 1, Left: 1}) {
		t.Fatalf("got %+v", r.Counts)
	}
	h.ok(h.s.Categorize(t.Context(), "till", "food", "1.1"))
	h.add("till")
	h.want()
	if d := h.details("till"); !d.Waits {
		t.Errorf("got %+v", d.Row)
	}
	h.Clock.Set(on(time.July, 16))
	page := h.page(View{})
	if len(page.Concerns) != 1 || page.Concerns[0].Kind != ConcernReceipt || page.Concerns[0].Name != "CORNER MARKET" || page.Concerns[0].Amount.Amount != 4_50 {
		t.Errorf("got %+v", page.Concerns)
	}
	if page.Answer.Case != Receipts || page.Answer.Count != 1 {
		t.Errorf("got %+v", page.Answer)
	}

	bank := "06/16/2026,SQ *CORNER,-4.50\n06/17/2026,SQ *CORNER,-4.50\n"
	if r = h.read("june", "checking", bank); r.Counts != (Counts{Lines: 2, New: 1, Need: 1}) || r.Lines.Need[0].Doubt != DoubtReceipt {
		t.Fatalf("got %+v", r.Lines)
	}
	if o := r.Lines.Need[0].Others[0]; o.Shop != "CORNER MARKET" || o.WaitingFrom != "till" || o.Amount.Amount != -4_50 {
		t.Errorf("got %+v", o)
	}
	if r = h.decide("june", Decision{Kind: Separate}, r.Lines.Need[0].ID); r.Counts.New != 1 || r.Counts.Need != 1 {
		t.Errorf("when it is another payment the next line is asked about: %+v", r.Counts)
	}
	r = h.decide("june", Decision{Kind: Again}, "2")
	if r = h.decide("june", Decision{Kind: Same}, "2"); r.Counts.New != 2 {
		t.Fatalf("got %+v", r.Counts)
	}
	h.add("june")
	h.want("checking 06-16 SQ *CORNER -4.50", "checking 06-17 SQ *CORNER -4.50")
	d := h.details("till")
	if d.Waits || d.Counts != (Counts{Lines: 1, Here: 1}) || split2(h.transaction(d.Lines.Here[0].TransactionID))["food"] != -3_20 {
		t.Errorf("got %+v", d)
	}
	// Without its payment it waits again.
	h.ok(h.s.TakeBack(t.Context(), "june", ChangedAsk))
	h.want()
	if d = h.details("till"); !d.Waits || d.Counts.Left != 1 {
		t.Errorf("got %+v", d.Row)
	}
}

func TestAReceiptPaidInCashIsBooked(t *testing.T) {
	h := newHome(t)
	h.receipt("till", till, File{})
	h.ok(h.s.Categorize(t.Context(), "till", "food", "1.1", "1.2"))
	_, err := h.s.Decide(t.Context(), "till", Decision{Kind: Paid, AccountID: "nobody"}, "1")
	refused(t, err, ProblemDecision)
	r := h.decide("till", Decision{Kind: Paid, AccountID: "savings"}, "1")
	if r.Counts.New != 1 || r.Sums.Out.Amount != 4_50 || r.Sums.After.Amount != -4_50 || r.AccountID != "savings" {
		t.Fatalf("got %+v, %+v", r.Counts, r.Sums)
	}
	h.add("till")
	h.want("savings 06-14 CORNER MARKET -4.50")
	paid := h.transaction(h.details("till").Lines.New[0].TransactionID)
	if split2(paid)["food"] != -4_30 || paid.Source != domain.TxnSourceScanned {
		t.Errorf("got %+v", paid)
	}
	// When the bank tells of it too, two days later, it is asked about and not added.
	if r = h.read("bank", "savings", "06/16/2026,CORNER MKT,-4.50\n"); r.Counts.Need != 1 || r.Lines.Need[0].Doubt != DoubtSame {
		t.Errorf("got %+v", r.Lines)
	}
	h.ok(h.s.TakeBack(t.Context(), "till", ChangedAsk))
	h.want()
}

func TestCorrectingAReceipt(t *testing.T) {
	h := newHome(t)
	r := h.receipt("till", "Shop\nBread 3.20\nTotal 5.00", File{})
	if r.Lines.Need[0].Problem != UnreadableDay || r.Receipt.Rest.Amount != 1_80 {
		t.Fatalf("got %+v, %+v", r.Lines, r.Receipt)
	}
	_, err := h.s.Decide(t.Context(), "till", Decision{Kind: Wait}, "1")
	refused(t, err, ProblemDecision)
	h.ok(h.s.EditLine(t.Context(), "till", LineEdit{ID: "1", Day: on(time.June, 14), Text: "The  shop", Amount: usd(-5_50)}))
	h.ok(h.s.EditLine(t.Context(), "till", LineEdit{ID: "milk", Text: "Milk", Amount: usd(1_10), CategoryID: "food"}))
	h.ok(h.s.EditLine(t.Context(), "till", LineEdit{ID: "1.1", Text: "Bread", Amount: usd(3_00)}))
	h.ok(h.s.FileRest(t.Context(), "till", "home"))
	h.ok(h.s.FileRest(t.Context(), "till", "home")) // There is nothing left.
	r = h.review("till")
	if s := r.Receipt; s.Shop != "The shop" || s.Total.Amount != 5_50 || !s.Rest.IsZero() || len(s.Lines) != 3 || s.Lines[2].Amount.Amount != 1_40 || s.Lines[2].Category != "Home" {
		t.Errorf("got %+v", s)
	}
	for code, edit := range map[string]LineEdit{
		ProblemAmount:   {ID: "1", Day: on(time.June, 14), Text: "Shop", Amount: usd(5_50)},
		ProblemDay:      {ID: "1", Text: "Shop", Amount: usd(-5_50)},
		ProblemText:     {ID: "1.1", Amount: usd(5)},
		ProblemCategory: {ID: "1.1", Text: "Bread", Amount: usd(5), CategoryID: "none"},
	} {
		_, err := h.s.EditLine(t.Context(), "till", edit)
		refused(t, err, code)
	}
	if _, err := h.s.EditLine(t.Context(), "till", LineEdit{Text: "Bread", Amount: usd(5)}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("without an id: %v", err)
	}
	_, err = h.s.FileRest(t.Context(), "till", "none")
	refused(t, err, ProblemCategory)
	_, err = h.s.SetStatement(t.Context(), "till", usd(1), nil)
	refused(t, err, ProblemDecision)
	h.read("june", "checking", june)
	_, err = h.s.FileRest(t.Context(), "june", "home")
	refused(t, err, ProblemDecision)
}

func TestAReceiptForACertainPayment(t *testing.T) {
	h := newHome(t)
	h.typed("dinner", on(time.June, 1), "BISTRO", -6_00) // with a tip, two weeks before
	r := h.receipt("till", till, File{TransactionID: "dinner"})
	if r.Counts.Here != 1 || r.Lines.Here[0].TransactionID != "dinner" {
		t.Fatalf("got %+v", r.Lines)
	}
	h.ok(h.s.Categorize(t.Context(), "till", "food", "1.1", "1.2"))
	h.add("till")
	if got := split2(h.transaction("dinner")); !reflect.DeepEqual(got, map[string]int64{"food": -4_30, "": -1_70}) {
		t.Errorf("got %v", got)
	}
	_, err := h.s.Read(t.Context(), "no", File{TransactionID: "dinner", Data: []byte("Date,Description,Amount\n" + june)})
	refused(t, err, ProblemKind)
	if _, err := h.s.Read(t.Context(), "no", File{TransactionID: "gone", Data: []byte(till)}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestATextCanBeOneReceipt(t *testing.T) {
	h := newHome(t)
	text := "06/14/2026 Bread 3.20\n06/14/2026 Milk 1.10\n"
	r := h.receipt("text", text, File{AccountID: "checking"})
	if r.Kind != Statement || r.Counts.Lines != 2 {
		t.Fatalf("got %+v", r.Row)
	}
	h.ok(h.s.Answer(t.Context(), "text", QuestionReceipt, Yes))
	h.ok(h.s.Answer(t.Context(), "text", QuestionReceipt, Yes))
	r = h.review("text")
	if r.Kind != Receipt || r.Counts.Lines != 1 || r.Receipt.Total.Amount != 4_30 || len(r.Questions) != 1 || r.Questions[0].Chosen != Yes {
		t.Errorf("got %+v, %+v", r.Row, r.Receipt)
	}
	h.ok(h.s.Answer(t.Context(), "text", QuestionReceipt, No))
	if r = h.review("text"); r.Kind != Statement || r.Counts.Lines != 2 || r.Receipt != nil {
		t.Errorf("got %+v", r.Row)
	}
}

const orders = `Order ID,Order Date,Product Name,Unit Price,Quantity,Total Owed
A-1,2026-06-10,Lamp,20.00,1,20.00
A-2,2026-06-10,Cable,5.00,2,30.00
A-2,2026-06-10,Desk,20.00,1,30.00
A-3,2026-06-20,Chair,99.00,1,99.00
A-4,2026-06-20,Mat,x,1,x
`

func TestOrdersFindTheirPayments(t *testing.T) {
	h := newHome(t)
	h.typed("lamp", on(time.June, 11), "AMZN", -20_00)
	h.typed("one", on(time.June, 12), "AMZN", -10_00)
	h.typed("two", on(time.June, 13), "AMZN", -20_00)
	h.typed("coffee", on(time.June, 20), "Coffee", -5_00) // It is near the chair, and nothing like it (#618).
	r := h.receipt("shop", orders, File{Name: "orders.csv"})
	if r.Kind != Orders || r.Counts != (Counts{Lines: 4, Need: 4}) || len(r.SameIDs) != 2 {
		t.Fatalf("got %+v, %v", r.Row, r.SameIDs)
	}
	for _, l := range r.Lines.Need {
		if want := map[string]int{"1": 1, "2": 2, "3": 0, "4": 0}[l.ID]; len(l.Others) != want {
			t.Errorf("%s: got %+v", l.Text, l.Others)
		}
	}
	h.ok(h.s.Categorize(t.Context(), "shop", "home", "1.1"))
	h.decide("shop", Decision{Kind: Same}, r.SameIDs...)
	h.decide("shop", Decision{Kind: Wait}, "3")
	if r = h.decide("shop", Decision{Kind: Leave}, "4"); r.Counts != (Counts{Lines: 4, Here: 2, Left: 2}) {
		t.Fatalf("got %+v", r.Counts)
	}
	h.add("shop")
	if got := h.transaction("lamp"); got.CategoryID != "home" || got.HasSplits() {
		t.Errorf("got %+v", got)
	}
	links := kerneltest.All(t, h.Fixture, kernel.TxnLinks)
	if len(links) != 1 || links[0].Kind != domain.TxnLinkOrderGroup || !reflect.DeepEqual(links[0].TxnIDs, []string{"one", "two"}) || links[0].EnteredTotal.Amount != 30_00 {
		t.Errorf("got %+v", links)
	}
	// The same orders again, with a new one.
	r = h.receipt("later", orders+"A-5,2026-06-29,Pen,1.00,1,1.00\n", File{Name: "later.csv"})
	if r.Counts != (Counts{Lines: 5, Here: 2, Left: 2, Need: 1}) {
		t.Errorf("got %+v", r.Counts)
	}
	h.ok(h.s.Discard(t.Context(), "later"))
	h.ok(h.s.TakeBack(t.Context(), "shop", ChangedAsk))
	if got := h.transaction("lamp"); got.CategoryID != "" || len(kerneltest.All(t, h.Fixture, kernel.TxnLinks)) != 0 {
		t.Errorf("got %+v", got)
	}
}

// Discounts on a receipt, other currencies, comma decimals, yen orders and per-item order totals (#618).
func TestReceiptDiscountsCurrenciesAndForeignOrders(t *testing.T) {
	t.Run("receipt discount lowers its category and keeps the split balanced", func(t *testing.T) {
		h := newHome(t)
		h.typed("pay", on(time.June, 14), "MARKET", -25_00)
		text := "MARKET\n06/14/2026\nGroceries 18.00\nHousehold 12.00\nDiscount -5.00\nTOTAL 25.00\n"
		r := h.receipt("disc", text, File{})
		if r.Receipt == nil || r.Receipt.Total.Amount != 25_00 || !r.Receipt.Rest.IsZero() || len(r.Receipt.Lines) != 3 || r.Receipt.Lines[2].Amount.Amount != -5_00 {
			t.Fatalf("got %+v", r.Receipt)
		}
		h.ok(h.s.Categorize(t.Context(), "disc", "food", r.Receipt.Lines[0].ID, r.Receipt.Lines[2].ID))
		h.ok(h.s.Categorize(t.Context(), "disc", "home", r.Receipt.Lines[1].ID))
		h.decide("disc", Decision{Kind: Same}, "1")
		h.add("disc")
		after := h.transaction("pay")
		if got := split2(after); !reflect.DeepEqual(got, map[string]int64{"food": -13_00, "home": -12_00}) || !after.SplitsReconcile() {
			t.Errorf("got %+v", after)
		}
	})

	t.Run("a dollar receipt is not offered for a euro payment", func(t *testing.T) {
		h := newHome(t)
		euroAcct := account("euro", "Euro", domain.TypeChecking, 0)
		euroAcct.Currency, euroAcct.OpeningBalance.Currency = "EUR", "EUR"
		kerneltest.Seed(t, h.Fixture, kernel.Accounts, euroAcct)
		h.change("eurpay", func(x *domain.Transaction) {
			x.AccountID, x.Date, x.Desc, x.Amount, x.Source = "euro", on(time.June, 14), "MARKET", money.New(-25_00, "EUR"), domain.TxnSourceManual
		})
		r := h.receipt("usdrec", "MARKET\n06/14/2026\nGroceries 25.00\nTOTAL 25.00\n", File{AccountID: "checking"})
		if len(r.Lines.Need) != 1 || len(r.Lines.Need[0].Others) != 0 {
			t.Errorf("offered a euro payment for a dollar receipt: %+v", r.Lines.Need)
		}
	})

	t.Run("orders in euros with a comma, in yen, and with per-item totals", func(t *testing.T) {
		h := newHome(t)
		eurAcct := account("euro", "Euro", domain.TypeChecking, 0)
		eurAcct.Currency, eurAcct.OpeningBalance.Currency = "EUR", "EUR"
		jpyAcct := account("yen", "Yen", domain.TypeChecking, 0)
		jpyAcct.Currency, jpyAcct.OpeningBalance.Currency = "JPY", "JPY"
		kerneltest.Seed(t, h.Fixture, kernel.Accounts, eurAcct, jpyAcct)
		h.change("eurorder", func(x *domain.Transaction) {
			x.AccountID, x.Date, x.Desc, x.Amount, x.Source = "euro", on(time.June, 10), "SHOP", money.New(-45_99, "EUR"), domain.TxnSourceManual
		})
		h.change("jpyorder", func(x *domain.Transaction) {
			x.AccountID, x.Date, x.Desc, x.Amount, x.Source = "yen", on(time.June, 10), "SHOP", money.New(-4599, "JPY"), domain.TxnSourceManual
		})
		h.typed("multi", on(time.June, 10), "SHOP", -19_43)

		csv := "Order ID,Order Date,Product Name,Quantity,Unit Price,Total Owed,Currency\n" +
			"E-1,2026-06-10,Book,1,\"45,99\",\"45,99\",EUR\n" +
			"J-1,2026-06-10,Tea,1,\"¥4,599\",\"¥4,599\",JPY\n" +
			"U-1,2026-06-10,Cable,2,5.99,12.95,USD\n" +
			"U-1,2026-06-10,Case,1,6.00,6.48,USD\n"
		r := h.receipt("foreign", csv, File{Name: "orders.csv"})
		if len(r.Lines.Need) != 3 {
			t.Fatalf("got %+v", r.Lines)
		}
		want := map[string]struct {
			amount int64
			code   string
			txnID  string
		}{
			"1": {-45_99, "EUR", "eurorder"},
			"2": {-4599, "JPY", "jpyorder"},
			"3": {-19_43, "USD", "multi"},
		}
		for _, l := range r.Lines.Need {
			w := want[l.ID]
			if l.Amount == nil || l.Amount.Amount != w.amount || l.Amount.Currency != w.code || len(l.Others) != 1 || l.Others[0].TransactionID != w.txnID {
				t.Errorf("line %s: amount=%+v others=%+v, want %+v", l.ID, l.Amount, l.Others, w)
			}
		}
	})

	t.Run("orders without an order number stay in review as unreadable (#620)", func(t *testing.T) {
		h := newHome(t)
		csv := "Order ID,Order Date,Product Name,Unit Price,Quantity,Total Owed\n" +
			"A-1,2026-06-10,Lamp,20.00,1,20.00\n" +
			",2026-06-11,Mystery Gift,15.00,1,15.00\n"
		r := h.receipt("noorder", csv, File{Name: "orders.csv"})
		if r.Counts != (Counts{Lines: 2, Need: 2}) {
			t.Fatalf("got %+v", r.Counts)
		}
		if r.Lines.Need[0].Doubt != DoubtUnreadable || r.Lines.Need[0].Problem != UnreadableText || r.Lines.Need[1].Doubt != DoubtPayment {
			t.Errorf("got need %+v", r.Lines.Need)
		}
	})

	t.Run("receipt splitting a categorized payment clears its stale CategoryID", func(t *testing.T) {
		h := newHome(t)
		kerneltest.Seed(t, h.Fixture, kernel.Categories, domain.Category{ID: "temp", Name: "Temporary", Kind: domain.KindExpense})
		h.change("pay", func(x *domain.Transaction) {
			x.AccountID, x.Date, x.Desc, x.Amount, x.CategoryID, x.Source = "checking", on(time.June, 14), "SUPERMART", money.New(-100_00, "USD"), "temp", domain.TxnSourceManual
		})
		r := h.receipt("split-rec", "SUPERMART\n06/14/2026\nApples 60.00\nSoap 40.00\nTOTAL 100.00\n", File{TransactionID: "pay"})
		h.ok(h.s.Categorize(t.Context(), "split-rec", "food", r.Receipt.Lines[0].ID))
		h.ok(h.s.Categorize(t.Context(), "split-rec", "home", r.Receipt.Lines[1].ID))
		h.add("split-rec")

		after := h.transaction("pay")
		if !after.HasSplits() || after.CategoryID != "" || after.HasStaleSplitCategory() {
			t.Fatalf("receipt split kept stale CategoryID: %+v", after)
		}
		h.ok(h.s.TakeBack(t.Context(), "split-rec", ChangedAsk))
		restored := h.transaction("pay")
		if restored.HasSplits() || restored.CategoryID != "temp" {
			t.Fatalf("TakeBack did not restore original category: %+v", restored)
		}
	})
}

// Somebody files a payment anew after a receipt divided it. Taking the receipt back leaves that, and says so.
func TestTakingAReceiptBackSaysWhatStays(t *testing.T) {
	h := newHome(t)
	h.typed("payment", on(time.June, 16), "SQ *CORNER", -4_50)
	h.receipt("till", till, File{})
	h.decide("till", Decision{Kind: Same}, "1")
	h.add("till")
	h.change("payment", func(x *domain.Transaction) { x.SetCategory("home") })
	r, err := h.s.TakeBack(t.Context(), "till", ChangedAsk)
	h.ok(r, err)
	if x := h.transaction("payment"); x.CategoryID != "home" || len(r.Notices) != 1 || r.Notices[0].Code != noticeKept || r.Notices[0].Args[0] != 1 {
		t.Errorf("got %+v, %+v", x, r.Notices)
	}
}

// Only accounts in the currency of a receipt can have paid for it. An account in another one is not offered, because
// the answer would be refused.
func TestOnlyAccountsThatCanHavePaidAreOffered(t *testing.T) {
	h := newHome(t)
	euros, old := account("reise", "Reisekonto", domain.TypeChecking, 0), account("old", "Old wallet", domain.TypeCash, 0)
	euros.Currency, euros.OpeningBalance.Currency, old.Archived = "EUR", "EUR", true
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, euros, old)
	for text, want := range map[string]string{
		till: "card checking savings",
		strings.NewReplacer("3.20", "€3.20", "1.10", "€1.10", "0.20", "€0.20", "4.50", "€4.50").Replace(till): "reise",
		strings.NewReplacer("3.20", "£3.20", "1.10", "£1.10", "0.20", "£0.20", "4.50", "£4.50").Replace(till): "",
	} {
		id := "till " + want
		line := h.receipt(id, text, File{}).Lines.Need[0]
		var ids []string
		for _, a := range line.PaidFrom {
			ids = append(ids, a.ID)
		}
		if got := strings.Join(ids, " "); got != want || line.Doubt != DoubtPayment {
			t.Errorf("in %s: offered %q, want %q", line.Amount.Currency, got, want)
		}
		for _, a := range h.review(id).Accounts {
			_, err := h.s.Decide(t.Context(), id, Decision{Kind: Paid, AccountID: a.ID}, line.ID)
			if offered := slices.Contains(ids, a.ID); offered != (err == nil) {
				t.Errorf("in %s: %s is offered: %v, and the answer is %v", line.Amount.Currency, a.ID, offered, err)
			}
		}
	}
	// A payment to a card comes from another account in its currency.
	var from []string
	for _, a := range h.read("june", "card", "06/16/2026,PAYMENT,4.50\n").OtherAccounts {
		from = append(from, a.ID)
	}
	if got := strings.Join(from, " "); got != "checking savings" {
		t.Errorf("a payment to the card can come from %q", got)
	}
}
