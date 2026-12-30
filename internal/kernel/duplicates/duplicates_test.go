// SPDX-License-Identifier: MIT

package duplicates_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func day(d int) time.Time         { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }
func usd(minor int64) money.Money { return money.New(minor, "USD") }

// pay is $12.00 at a shop from the checking account.
func pay(id string, d int, source domain.TxnSource, doc string) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "chk", Payee: "Shop", Date: day(d), Amount: usd(-12_00), Source: source, SourceDocID: doc}
}

func typed(id string, d int) domain.Transaction { return pay(id, d, domain.TxnSourceManual, "") }
func filed(id string, d int) domain.Transaction {
	return pay(id, d, domain.TxnSourceImported, "march")
}

func with(t domain.Transaction, change func(*domain.Transaction)) domain.Transaction {
	change(&t)
	return t
}

// moved is a transfer of $12.00 from checking to savings.
func moved(id string, d int, group string) []domain.Transaction {
	from, to := typed(id+"-out", d), typed(id+"-in", d)
	from.TransferAccountID, to.AccountID, to.TransferAccountID, to.Amount = "sav", "sav", "chk", usd(12_00)
	from.TransferGroupID, to.TransferGroupID = group, group
	return []domain.Transaction{from, to}
}

// household has a checking account with $100.00 and savings. What other areas do after a merge is tested
// in internal/kernel/apphost.
func household(t *testing.T, rows ...domain.Transaction) (*kerneltest.Fixture, duplicates.API) {
	t.Helper()
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(100_00)},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: usd(0)})
	kerneltest.Seed(t, f, kernel.Documents, domain.Document{ID: "march", Filename: "March.csv"}, domain.Document{ID: "april", Filename: "April.csv"})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, f, kernel.Transactions, rows...)
	return f, duplicates.New(f.Kernel)
}

func compare(t *testing.T, api duplicates.API, id string, ticked ...string) duplicates.Comparison {
	t.Helper()
	c, err := api.Compare(t.Context(), id, ticked)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// merge merges a group with the given answers and returns what is stored after it.
func merge(t *testing.T, f *kerneltest.Fixture, api duplicates.API, id string, right map[duplicates.Field]string, ticked ...string) (map[string]domain.Transaction, kernel.Receipt) {
	t.Helper()
	c := compare(t, api, id, ticked...)
	receipt, err := api.Merge(t.Context(), duplicates.Merge{Group: c.Entries, TickedIDs: c.Ticked, Right: right})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]domain.Transaction{}
	for _, row := range kerneltest.All(t, f, kernel.Transactions) {
		out[row.ID] = row
	}
	return out, receipt
}

func wantRows(t *testing.T, rows map[string]domain.Transaction, ids ...string) {
	t.Helper()
	var got []string
	for id := range rows {
		got = append(got, id)
	}
	slices.Sort(got)
	slices.Sort(ids)
	if !slices.Equal(got, ids) {
		t.Fatalf("left are %v, want %v", got, ids)
	}
}

func TestMergeKeepsWhatEitherKnew(t *testing.T) { // #579
	split := []domain.CategorySplit{{CategoryID: "food", Amount: usd(-7_00)}, {CategoryID: "home", Amount: usd(-5_00)}}
	hand := with(typed("typed", 10), func(t *domain.Transaction) {
		t.Splits, t.Tags, t.Note, t.MemberIDs = split, []string{"work"}, "with Ben", []string{"ana", "ben"}
		t.Attachments = []domain.AttachmentRef{{ArtifactID: "receipt"}}
	})
	bank := with(filed("filed", 12), func(t *domain.Transaction) {
		t.Tags, t.Note, t.Cleared, t.ClearedAt = []string{"Work", "bank"}, "Card 1234", true, day(13)
		t.Attachments = []domain.AttachmentRef{{ArtifactID: "receipt"}, {ArtifactID: "invoice"}}
		t.GoalID, t.ExcludeFromReports, t.Custom = "trip", true, map[string]any{"trip": "Lisbon"}
	})
	f, api := household(t, hand, bank)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(500_00), CurrentAmount: usd(0)})
	kerneltest.Seed(t, f, kernel.CustomFields, customfields.Def{ID: "f1", EntityType: "transaction", Key: "trip", Label: "Trip", Type: customfields.TypeText})

	c := compare(t, api, "typed")
	var asked []duplicates.Field
	for _, q := range c.Questions {
		asked = append(asked, q.Field)
	}
	if want := []duplicates.Field{duplicates.FieldDay, duplicates.FieldReports}; !slices.Equal(asked, want) {
		t.Errorf("asks for %v, want %v", asked, want)
	}
	if got, want := kinds(c), "value:category:typed value:members:typed value:goal:filed value:custom:f1:filed note:typed note:filed tag:filed receipts:typed receipts:filed cleared:filed"; got != want {
		t.Errorf("carries\n %s\nwant\n %s", got, want)
	}
	if v := c.Carried[0].Value; !v.Split || !slices.Equal(v.Names, []string{"Food", "Home"}) {
		t.Errorf("shows the split as %+v", v)
	}

	rows, _ := merge(t, f, api, "filed", nil)
	wantRows(t, rows, "typed")
	want := hand
	want.Date, want.Tags, want.Note = day(12), []string{"work", "bank"}, "with Ben\nCard 1234"
	want.Attachments = append(want.Attachments, domain.AttachmentRef{ArtifactID: "invoice"})
	want.Cleared, want.ClearedAt, want.SourceDocID, want.GoalID, want.Custom = true, day(13), "march", "trip", map[string]any{"trip": "Lisbon"}
	if got := rows["typed"]; !reflect.DeepEqual(got, want) {
		t.Errorf("got\n %+v\nwant\n %+v", got, want)
	}
}

// kinds writes what is carried as "kind:field:entries".
func kinds(c duplicates.Comparison) string {
	var out []string
	for _, k := range c.Carried {
		words := []string{string(k.Kind)}
		if k.Field != "" {
			words = append(words, string(k.Field))
		}
		out = append(out, strings.Join(append(words, k.TransactionIDs...), ":"))
	}
	return strings.Join(out, " ")
}

func TestMergeMovesEveryLink(t *testing.T) { // #579
	refund := with(typed("refund", 14), func(t *domain.Transaction) { t.Amount = usd(5_00) })
	box, other := with(typed("box", 9), func(t *domain.Transaction) { t.Amount = usd(-3_00) }), with(typed("other", 9), func(t *domain.Transaction) { t.Amount = usd(-4_00) })
	f, api := household(t, typed("typed", 10), filed("filed", 12), refund, box, other)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "loan", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: usd(-500_00)})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-12_00), Cadence: domain.CadenceMonthly, NextDue: day(11)})
	kerneltest.Seed(t, f, kernel.Events, domain.Event{ID: "trip", Name: "Lisbon", Start: day(1), End: day(20)})
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.BillLink("rent", day(11), "filed", day(12)),
		domain.EventLink("trip", "filed", day(12)), domain.EventLink("trip", "typed", day(12)),
		domain.RefundLink("filed", "refund", day(14)),
		domain.TxnLink{ID: "order", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"filed", "box"}, CreatedAt: day(12)},
		domain.TxnLink{ID: "order2", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"typed", "other"}, CreatedAt: day(12)})
	kerneltest.Seed(t, f, kernel.DebtPayments, domain.DebtPaymentLink{ID: "paid", TransactionIDs: []string{"filed"}, DebtAccountID: "loan", Currency: "USD", PrincipalMinor: 12_00})
	kerneltest.Seed(t, f, kernel.Tasks, domain.Task{ID: "ask", Title: "Ask", Status: domain.StatusOpen, RelatedType: domain.RelatedTransaction, RelatedID: "filed"})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "bike", Name: "Bike", TargetAmount: usd(500_00), CurrentAmount: usd(12_00), Contributions: []domain.GoalContribution{{Amount: usd(12_00), TxnID: "filed", At: day(12)}}})
	f.Store.Write(t, "appkv", "regularSpendOverrides.v1", `{"oneOffTransactionIds":["filed","box"]}`)
	before := f.Store.Dump()

	if got, want := kinds(compare(t, api, "typed")), "billPaid:filed debt:filed refund:filed"; got != want {
		t.Errorf("carries %q, want %q", got, want)
	}
	rows, receipt := merge(t, f, api, "typed", nil)
	wantRows(t, rows, "typed", "refund", "box", "other")
	var links []string
	for _, link := range kerneltest.All(t, f, kernel.TxnLinks) {
		links = append(links, link.ID+" "+strings.Join(link.TxnIDs, ","))
	}
	if want := []string{"billmatch-" + domain.OccurrenceKey("rent", day(11)) + " typed", "event-trip-typed typed", "order typed,box,other", "refund-refund typed,refund"}; !slices.Equal(links, want) {
		t.Errorf("links are %q, want %q", links, want)
	}
	if paid := kerneltest.All(t, f, kernel.DebtPayments); len(paid) != 1 || !slices.Equal(paid[0].TransactionIDs, []string{"typed"}) {
		t.Errorf("debt payments are %+v", paid)
	}
	if task := kerneltest.All(t, f, kernel.Tasks)[0]; task.RelatedID != "typed" {
		t.Errorf("the task is about %q", task.RelatedID)
	}
	if goal := kerneltest.All(t, f, kernel.Goals)[0]; goal.Contributions[0].TxnID != "typed" || goal.CurrentAmount != usd(12_00) {
		t.Errorf("the goal is %+v", goal)
	}
	values := f.Store.Dump()["appkv"]
	if got := values["regularSpendOverrides.v1"]; !strings.Contains(got, "typed") || strings.Contains(got, "filed") || !strings.Contains(got, "box") {
		t.Errorf("one-offs are %s", got)
	}
	if got := values[importtrail.Name("filed")]; !strings.Contains(got, "typed") {
		t.Errorf("nothing says where the entry of the file went: %s", got)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if after := f.Store.Dump(); !reflect.DeepEqual(after, before) {
		t.Errorf("undo left\n%v\nwant\n%v", after, before)
	}
}

func TestEntriesThatDisagree(t *testing.T) {
	a := with(typed("typed", 12), func(t *domain.Transaction) {
		t.CategoryID, t.MemberIDs, t.SubscriptionName, t.Custom = "food", []string{"ana"}, "Paper", map[string]any{"n": 2.5, "ok": true, "on": "2026-03-01"}
	})
	b := with(filed("filed", 12), func(t *domain.Transaction) {
		t.CategoryID, t.MemberIDs, t.SubscriptionName, t.Desc = "home", []string{"ben"}, "Radio", "Shop 0042"
		t.Payee, t.Custom = "", map[string]any{"n": 3.0, "ok": false, "on": "2026-03-02"}
	})
	b.Desc = "Shop"
	f, api := household(t, a, b)
	for _, def := range []customfields.Def{{ID: "1", Key: "n", Label: "Pages", Type: customfields.TypeNumber}, {ID: "2", Key: "ok", Label: "Paid back", Type: customfields.TypeBool}, {ID: "3", Key: "on", Label: "Sent", Type: customfields.TypeDate}} {
		def.EntityType = "transaction"
		kerneltest.Seed(t, f, kernel.CustomFields, def)
	}
	var said []string
	for _, q := range compare(t, api, "filed").Questions {
		words := []string{string(q.Field), q.Label, q.Chosen}
		for _, o := range q.Options {
			on := ""
			if o.Value.On != nil {
				on = fmt.Sprint(*o.Value.On)
			}
			shown := ""
			if !o.Value.Day.IsZero() {
				shown = o.Value.Day.Format("Jan 2")
			}
			words = append(words, o.TransactionIDs[0]+"="+o.Value.Text+strings.Join(o.Value.Names, "+")+on+shown)
		}
		said = append(said, strings.Join(words, "|"))
	}
	want := []string{
		"category||typed|typed=Food|filed=Home", "members||typed|typed=Ana|filed=Ben", "bill||typed|typed=Paper|filed=Radio",
		"custom:1|Pages|typed|typed=2.5|filed=3", "custom:2|Paid back|typed|typed=true|filed=false", "custom:3|Sent|typed|typed=Mar 1|filed=Mar 2",
	}
	if !slices.Equal(said, want) {
		t.Errorf("asks\n%s\nwant\n%s", strings.Join(said, "\n"), strings.Join(want, "\n"))
	}
	rows, _ := merge(t, f, api, "filed", map[duplicates.Field]string{duplicates.FieldCategory: "filed", duplicates.FieldBill: "filed", "custom:1": "filed"})
	got := rows["typed"]
	if got.CategoryID != "home" || got.SubscriptionName != "Radio" || !slices.Equal(got.MemberIDs, []string{"ana"}) || got.Custom["n"] != 3.0 || got.Custom["ok"] != true {
		t.Errorf("got %+v", got)
	}
}

func TestADueDateIsPaidOnce(t *testing.T) {
	f, api := household(t, typed("typed", 10), filed("filed", 12))
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-12_00), Cadence: domain.CadenceMonthly, NextDue: day(11)},
		domain.Recurring{ID: "gym", Label: "Gym", Amount: usd(-12_00), Cadence: domain.CadenceMonthly, NextDue: day(11)})
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.BillLink("rent", day(11), "filed", day(12)), domain.BillLink("gym", day(11), "typed", day(12)))
	merge(t, f, api, "typed", map[duplicates.Field]string{duplicates.FieldBill: "filed"})
	links := kerneltest.All(t, f, kernel.TxnLinks)
	if len(links) != 1 || links[0].RecurringID != "rent" || links[0].Primary() != "typed" {
		t.Errorf("links are %+v", links)
	}
}

func TestBalancesBeforeAndAfter(t *testing.T) {
	card := func(opening int64, sign domain.LiabilitySign) domain.Account {
		return domain.Account{ID: "chk", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: usd(opening), LiabilitySign: sign}
	}
	for _, tt := range []struct {
		name    string
		account *domain.Account
		rows    []domain.Transaction
		want    string
	}{
		{"money", nil, []domain.Transaction{typed("a", 10), filed("b", 10)}, "Checking holds 7600 8800 1200 higher"},
		{"income", nil, []domain.Transaction{with(typed("a", 10), positive), with(filed("b", 10), positive)}, "Checking holds 12400 11200 1200 lower"},
		{"a card", ptr(card(-50_00, domain.LiabilityNegativeOwed)), []domain.Transaction{typed("a", 10), filed("b", 10)}, "Card owes 7400 6200 1200 higher"},
		{"a card kept as what is owed", ptr(card(50_00, domain.LiabilityPositiveOwed)), []domain.Transaction{with(typed("a", 10), positive), with(filed("b", 10), positive)}, "Card owes 7400 6200 1200 higher"},
		{"a card that is paid", ptr(card(12_00, domain.LiabilityNegativeOwed)), []domain.Transaction{typed("a", 10), filed("b", 10)}, "Card owes 1200 0 1200 higher"},
		{"from owing to having", ptr(card(20_00, domain.LiabilityNegativeOwed)), []domain.Transaction{typed("a", 10), filed("b", 10)}, "Card turns -400 800 1200 higher"},
		{"later", nil, []domain.Transaction{typed("a", 25), filed("b", 27)}, "Checking planned 10000 10000 1200 higher from 25"},
		{"one today and one later", nil, []domain.Transaction{typed("a", 18), filed("b", 20)}, "Checking holds 8800 10000 1200 higher"},
		{"three", nil, []domain.Transaction{typed("a", 10), filed("b", 10), pay("c", 10, domain.TxnSourceImported, "april")}, "Checking holds 6400 8800 2400 higher"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, api := household(t, tt.rows...)
			if tt.account != nil {
				kerneltest.Seed(t, f, kernel.Accounts, *tt.account)
			}
			c := compare(t, api, "a")
			if got := told(c.Effects); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
			if one := compare(t, api, "a", "a"); len(one.Effects)+len(one.Questions)+len(one.Carried) != 0 {
				t.Errorf("one entry alone changes %+v", one)
			}
			merge(t, f, api, "a", nil)
		})
	}
}

func positive(t *domain.Transaction) { t.Amount = usd(12_00) }
func ptr[T any](v T) *T              { return &v }

func TestScannedReceiptsNotSameFile(t *testing.T) {
	for _, tt := range []struct {
		name string
		docA string
		docB string
	}{
		{"same doc", "receipt-1", "receipt-1"},
		{"different docs", "receipt-1", "receipt-2"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := domain.Transaction{ID: "scan-1", AccountID: "chk", Payee: "Corner Shop", Date: day(10), Amount: usd(-20_00), Source: domain.TxnSourceScanned, SourceDocID: tt.docA}
			b := domain.Transaction{ID: "scan-2", AccountID: "chk", Payee: "Corner Shop", Date: day(10), Amount: usd(-20_00), Source: domain.TxnSourceScanned, SourceDocID: tt.docB}
			f, api := household(t, a, b)
			kerneltest.Seed(t, f, kernel.Documents,
				domain.Document{ID: "receipt-1", Filename: "Receipt1.pdf"},
				domain.Document{ID: "receipt-2", Filename: "Receipt2.pdf"})

			page, err := api.Page(t.Context(), duplicates.View{})
			if err != nil {
				t.Fatal(err)
			}
			if len(page.Likely) != 0 || len(page.Unclear) != 1 {
				t.Fatalf("got likely=%d unclear=%d, want 0 and 1", len(page.Likely), len(page.Unclear))
			}
			g := page.Unclear[0]
			if g.Why != duplicates.WhyUnknown {
				t.Errorf("got why=%q, want %q", g.Why, duplicates.WhyUnknown)
			}
			if g.File != "" || g.OtherFile != "" {
				t.Errorf("got files=(%q, %q), want empty", g.File, g.OtherFile)
			}
			c := compare(t, api, "scan-1")
			if len(c.Copies) != 2 || c.Copies[0].Source != domain.TxnSourceScanned || c.Copies[1].Source != domain.TxnSourceScanned {
				t.Errorf("expected both copies to have scanned source, got %+v", c.Copies)
			}
		})
	}
}

func told(effects []duplicates.Effect) string {
	var out []string
	for _, e := range effects {
		text := fmt.Sprintf("%s %s %d %d %d lower", e.Account, e.Case, e.Before.Amount, e.After.Amount, e.Change.Amount)
		if e.Higher {
			text = strings.Replace(text, "lower", "higher", 1)
		}
		if !e.From.IsZero() {
			text += fmt.Sprintf(" from %d", e.From.Day())
		}
		out = append(out, text)
	}
	return strings.Join(out, ", ")
}
