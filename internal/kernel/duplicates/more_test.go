// SPDX-License-Identifier: MIT

package duplicates_test

import (
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func cleared(t *domain.Transaction) { t.Cleared, t.ClearedAt = true, day(13) }

func TestAConfirmedBalanceIsNotChangedWithoutAWord(t *testing.T) { // #583
	f, api := household(t, with(typed("typed", 10), cleared), with(filed("filed", 10), cleared), typed("old", 2))
	checking := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(100_00),
		BalanceAsOf: day(12).Add(15 * time.Hour), Reconciliations: []domain.Reconciliation{{At: day(14), StatementDate: day(11), StatementBalance: usd(76_00)}}}
	kerneltest.Seed(t, f, kernel.Accounts, checking)
	c := compare(t, api, "typed")
	if c.Why != duplicates.WhyMatched || c.Likely || !c.Statement.Equal(day(11)) || !c.Copies[0].Statement.Equal(day(11)) || !c.Copies[1].Cleared {
		t.Errorf("got %+v", c)
	}
	if e := c.Effects[0]; !e.Reopens.Equal(day(11)) || !e.SetByHand.Equal(day(12)) {
		t.Errorf("does not say what happens to the balance: %+v", e)
	}
}

func TestACorrectionOfTheBalance(t *testing.T) { // #583
	at := func(d int) *kerneltest.Fixture {
		set := with(typed("set", d), func(t *domain.Transaction) { t.Amount, t.BalanceCheckpointAt = usd(5_00), day(d) })
		f, _ := household(t, typed("typed", 10), filed("filed", 10), set)
		return f
	}
	if got := compare(t, duplicates.New(at(9).Kernel), "typed").Effects; len(got) != 1 || !got[0].SetByHand.IsZero() {
		t.Errorf("a balance typed in before both: %+v", got)
	}
	// One of that day or later had the payment in it once. It stays what somebody said, so nothing changes.
	for _, d := range []int{10, 15} {
		if got := compare(t, duplicates.New(at(d).Kernel), "typed").Effects; len(got) != 0 {
			t.Errorf("a balance typed in on %d: %+v", d, got)
		}
	}
	// A balance that a match confirmed was not typed in.
	// It is dated by the moment of the match in older books and by the last day of the statement since.
	for _, asOf := range []time.Time{day(14), day(1)} {
		f := at(9)
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Class: domain.ClassAsset, Currency: "USD", BalanceAsOf: asOf,
			Reconciliations: []domain.Reconciliation{{At: day(14), StatementDate: day(1), StatementBalance: usd(0)}}})
		if e := compare(t, duplicates.New(f.Kernel), "typed").Effects[0]; !e.SetByHand.IsZero() || !e.Reopens.IsZero() {
			t.Errorf("confirmed as of %v: got %+v", asOf, e)
		}
	}
}

// A balance is stored with a day or with a moment. The day is the same everywhere, and a moment is on
// the day the household had then.
func TestTheDayABalanceWasTypedIn(t *testing.T) { // #583
	west, east := time.FixedZone("west", -5*60*60), time.FixedZone("east", 9*60*60)
	for _, tt := range []struct {
		name string
		zone *time.Location
		at   time.Time
		want time.Time
	}{
		{"a day, west", west, day(12), day(12)},
		{"a day, east", east, day(12), day(12)},
		{"ten in the evening, west", west, time.Date(2026, time.March, 12, 22, 0, 0, 0, west), day(12)},
		{"five in the morning, east", east, time.Date(2026, time.March, 13, 5, 0, 0, 0, east), day(13)},
	} {
		// The first day counts with the entries of that very day, so it must not be a day early.
		f, api := household(t, typed("typed", 12), filed("filed", 12))
		f.Clock.Set(f.Clock.Now().In(tt.zone))
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(100_00), BalanceAsOf: tt.at.UTC()})
		if got := compare(t, api, "typed").Effects[0].SetByHand; !got.Equal(tt.want) {
			t.Errorf("%s: the balance is of %v, want %v", tt.name, got, tt.want)
		}
		set := with(typed("set", 12), func(t *domain.Transaction) {
			t.Payee, t.Amount, t.BalanceCheckpointAt = "Correction", usd(5_00), tt.at.UTC()
		})
		// Both were typed in, so they came on top of what was said on that day, and one of them can go.
		f, api = household(t, typed("typed", 12), typed("again", 12), set)
		f.Clock.Set(f.Clock.Now().In(tt.zone))
		if got := compare(t, api, "typed").Effects[0].SetByHand; !got.Equal(tt.want) {
			t.Errorf("%s: the correction is of %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestAFundGetsBackWhatItPaidTwice(t *testing.T) { // #582
	food := func(t *domain.Transaction) { t.CategoryID = "food" }
	f, api := household(t, with(typed("typed", 10), food), with(filed("filed", 10), food))
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "dinner", Name: "Dinners", IsSinkingFund: true, CategoryID: "food", TargetAmount: usd(100_00), CurrentAmount: usd(26_00),
		Spent: []domain.GoalSpending{{TransactionID: "typed", Amount: usd(12_00)}, {TransactionID: "filed", Amount: usd(12_00)}}},
		domain.Goal{ID: "other", Name: "Other", TargetAmount: usd(100_00), CurrentAmount: usd(26_00)})
	funds := compare(t, api, "typed").Funds
	if want := []duplicates.Fund{{GoalID: "dinner", Name: "Dinners", Back: usd(12_00)}}; !slices.Equal(funds, want) {
		t.Errorf("got %+v, want %+v", funds, want)
	}
}

func TestTransfersThatAreThereTwice(t *testing.T) {
	first, second := moved("a", 10, "one"), moved("b", 12, "two")
	first[1].Note, second[1].Note, second[1].Date = "to the pot", "arrived", day(13)
	for i := range second {
		second[i].Source, second[i].SourceDocID = domain.TxnSourceImported, "march"
	}
	f, api := household(t, slices.Concat(first, second)...)
	c := compare(t, api, "b-in")
	if c.Why != duplicates.WhyTransfers || c.Name != "" || c.To != "Savings" || c.Amount != usd(12_00) || !c.Copies[0].Transfer || c.Copies[1].File != "March.csv" {
		t.Errorf("got %+v", c.Group)
	}
	if got, want := told(c.Effects), "Checking holds 7600 8800 1200 higher, Savings holds 2400 1200 1200 lower"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	rows, _ := merge(t, f, api, "a-out", nil)
	wantRows(t, rows, "a-out", "a-in")
	if !rows["a-out"].Date.Equal(day(12)) || !rows["a-in"].Date.Equal(day(13)) || rows["a-in"].Note != "to the pot\narrived" {
		t.Errorf("got %+v", rows)
	}
}

func TestATransferAndTheLineOfTheBank(t *testing.T) {
	line := with(filed("line", 12), func(t *domain.Transaction) {
		t.AccountID, t.Payee, t.Amount, t.Cleared = "sav", "DEPOSIT", usd(12_00), true
	})
	f, api := household(t, append(moved("a", 10, ""), line)...)
	c := compare(t, api, "line")
	if c.Why != duplicates.WhyTransferAndFile || c.File != "March.csv" || c.AccountID != "sav" || told(c.Effects) != "Savings holds 2400 1200 1200 lower" {
		t.Errorf("got %+v", c)
	}
	rows, _ := merge(t, f, api, "line", nil)
	wantRows(t, rows, "a-out", "a-in")
	in, out := rows["a-in"], rows["a-out"]
	if !in.Date.Equal(day(12)) || !out.Date.Equal(day(12)) || in.SourceDocID != "march" || !in.Cleared || out.Cleared || in.TransferGroupID == "" || in.TransferGroupID != out.TransferGroupID {
		t.Errorf("got\n%+v\n%+v", in, out)
	}
}

func TestMergingATransferWithAFileLineDropsPaymentExtras(t *testing.T) {
	line := with(filed("line", 12), func(t *domain.Transaction) {
		t.AccountID, t.Payee, t.Amount, t.Cleared = "sav", "DEPOSIT", usd(12_00), true
		t.CategoryID, t.MoneyBack, t.BillAccountID, t.SubscriptionName = "food", true, "card", "Club"
	})
	f, api := household(t, append(moved("a", 10, ""), line)...)
	rows, _ := merge(t, f, api, "line", nil)
	wantRows(t, rows, "a-out", "a-in")
	for _, id := range []string{"a-out", "a-in"} {
		if rows[id].HasTransferExtras() {
			t.Errorf("transfer side %s kept payment extras after merge: %+v", id, rows[id])
		}
	}
}

func TestWhatTheLenderSaidStays(t *testing.T) {
	f, api := household(t, typed("typed", 10), filed("filed", 10))
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "loan", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: usd(-500_00)})
	kerneltest.Seed(t, f, kernel.DebtPayments,
		domain.DebtPaymentLink{ID: "guess", TransactionIDs: []string{"typed"}, DebtAccountID: "loan", Currency: "USD", PrincipalMinor: 12_00, Estimated: true},
		domain.DebtPaymentLink{ID: "known", TransactionIDs: []string{"filed"}, DebtAccountID: "loan", Currency: "USD", PrincipalMinor: 10_00, InterestMinor: 2_00})
	merge(t, f, api, "typed", nil)
	if paid := kerneltest.All(t, f, kernel.DebtPayments); len(paid) != 1 || paid[0].ID != "known" || !slices.Equal(paid[0].TransactionIDs, []string{"typed"}) {
		t.Errorf("got %+v", paid)
	}
}

func TestKeepingBoth(t *testing.T) {
	f, api := household(t, typed("typed", 10), filed("filed", 10))
	c := compare(t, api, "typed")
	before := f.Store.Dump()
	for range 2 {
		if _, err := api.KeepApart(t.Context(), c.Entries); err != nil {
			t.Fatal(err)
		}
	}
	page := pageOf(t, api, "")
	if len(page.Likely) != 0 || len(page.Kept) != 1 || page.Answer.Case != duplicates.Settled || !compare(t, api, "typed").Kept {
		t.Errorf("got %+v", page)
	}
	// One more makes it ask again.
	kerneltest.Seed(t, f, kernel.Transactions, pay("third", 10, domain.TxnSourceImported, "april"))
	if page := pageOf(t, api, ""); len(page.Likely)+len(page.Unclear) != 1 || len(page.Kept) != 0 {
		t.Errorf("a third entry does not ask again: %+v", page)
	}
	if _, err := api.AskAgain(t.Context(), "filed"); err != nil {
		t.Fatal(err)
	}
	if after := f.Store.Dump()["appkv"]; len(after) != len(before["appkv"]) {
		t.Errorf("left are %v", after)
	}
	if _, err := api.AskAgain(t.Context(), "nothing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestWhatIsNotTickedStays(t *testing.T) {
	f, api := household(t, typed("typed", 10), filed("filed", 10), filed("filed2", 10))
	c := compare(t, api, "filed2")
	if !slices.Equal(c.Ticked, []string{"typed", "filed"}) || c.Why != duplicates.WhyMixed {
		t.Errorf("ticked are %v, %s", c.Ticked, c.Why)
	}
	rows, _ := merge(t, f, api, "typed", nil)
	wantRows(t, rows, "typed", "filed2")
	if page := pageOf(t, api, ""); len(page.Kept) != 1 || len(page.Likely)+len(page.Unclear) != 0 {
		t.Errorf("the page asks about them again: %+v", page)
	}
	_, api = household(t, typed("a", 10), typed("b", 10), typed("c", 10))
	if c := compare(t, api, "a"); len(c.Ticked) != 3 {
		t.Errorf("ticked are %v", c.Ticked)
	}
}

func TestWhatWasSaidAboutAMergedEntryStaysTrue(t *testing.T) {
	f, api := household(t, typed("a", 10), typed("b", 10))
	if _, err := api.KeepApart(t.Context(), compare(t, api, "a").Entries); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Transactions, filed("c", 10))
	merge(t, f, api, "a", nil, "b", "c")
	page := pageOf(t, api, "")
	if len(page.Kept) != 1 || len(page.Likely)+len(page.Unclear) != 0 {
		t.Errorf("got %+v", page)
	}
}

func TestRefusals(t *testing.T) {
	f, api := household(t, typed("typed", 10), filed("filed", 10), filed("filed2", 10))
	c := compare(t, api, "typed")
	before := f.Store.Dump()
	for _, tt := range []struct {
		name  string
		merge duplicates.Merge
		code  string
		is    error
	}{
		{"one", duplicates.Merge{Group: c.Entries, TickedIDs: []string{"typed", "typed"}}, duplicates.ProblemFew, nil},
		{"an answer that is not ticked", duplicates.Merge{Group: c.Entries, TickedIDs: c.Ticked, Right: map[duplicates.Field]string{duplicates.FieldDay: "filed2"}}, duplicates.ProblemRight, nil},
		{"nobody named", duplicates.Merge{}, "", kernel.ErrConflict},
		{"not all named", duplicates.Merge{Group: c.Entries[:2], TickedIDs: c.Ticked}, "", kernel.ErrConflict},
		{"an old stamp", duplicates.Merge{Group: []duplicates.Entry{c.Entries[0], c.Entries[1], {TransactionID: "filed2", Stamp: "old"}}, TickedIDs: c.Ticked}, "", kernel.ErrConflict},
		{"one that is gone", duplicates.Merge{Group: []duplicates.Entry{{TransactionID: "gone"}}, TickedIDs: c.Ticked}, "", kernel.ErrConflict},
	} {
		_, err := api.Merge(t.Context(), tt.merge)
		var problems *kernel.InvalidError
		if tt.is != nil && !errors.Is(err, tt.is) || tt.code != "" && (!errors.As(err, &problems) || problems.Problems[0].Code != tt.code) || err == nil {
			t.Errorf("%s: got %v", tt.name, err)
		}
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.Merge(t.Context(), duplicates.Merge{Group: c.Entries, TickedIDs: c.Ticked}); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("got %v", err)
	}
	if compare(t, api, "typed").CanEdit {
		t.Error("a viewer may edit")
	}
	if len(f.Store.Dump()["transactions"]) != len(before["transactions"]) {
		t.Error("something was merged")
	}
	if _, err := api.Compare(t.Context(), "nothing", nil); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	f.Identity.Become(domain.RoleOwner)
	merge(t, f, api, "typed", nil, "typed", "filed", "filed2")
	kerneltest.Seed(t, f, kernel.Transactions, filed("filed", 1))
	if _, err := api.KeepApart(t.Context(), c.Entries); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("a group that is settled: got %v", err)
	}
}

func TestAnAccountWhoseBalanceIsNotKnown(t *testing.T) {
	huge := with(typed("huge", 3), func(t *domain.Transaction) { t.Amount = usd(math.MaxInt64) })
	f, api := household(t, typed("typed", 10), filed("filed", 10), huge)
	f.Broken("a sum that is larger than any number", integrity.CheckBalance)
	if got := told(compare(t, api, "typed").Effects); got != "Checking unknown 0 0 1200 higher" {
		t.Errorf("got %q", got)
	}
}

func TestAmountsThatDoNotFit(t *testing.T) {
	huge := func(t *domain.Transaction) { t.Amount = usd(math.MinInt64 + 1) }
	f, api := household(t, with(typed("typed", 10), huge), with(filed("filed", 10), huge), with(filed("filed2", 10), huge))
	f.Broken("the balance does not fit", integrity.CheckBalance)
	if _, err := api.Compare(t.Context(), "typed", []string{"typed", "filed", "filed2"}); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("got %v", err)
	}
}

func pageOf(t *testing.T, api duplicates.API, documentID string) duplicates.Page {
	t.Helper()
	page, err := api.Page(t.Context(), duplicates.View{DocumentID: documentID})
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestPage(t *testing.T) {
	other := func(id string, d int, payee string, minor int64, source domain.TxnSource, doc string) domain.Transaction {
		out := pay(id, d, source, doc)
		out.Payee, out.Amount = payee, usd(minor)
		return out
	}
	f, api := household(t, typed("typed", 10), filed("filed", 10),
		other("x1", 10, "Big", -50_00, domain.TxnSourceManual, ""), other("x2", 10, "Big", -50_00, domain.TxnSourceImported, "april"),
		other("y1", 12, "Cafe", -5_00, domain.TxnSourceManual, ""), other("y2", 14, "Cafe", -5_00, domain.TxnSourceImported, "april"),
		other("z1", 16, "Bakery", -5_00, domain.TxnSourceManual, ""), other("z2", 16, "Bakery", -5_00, domain.TxnSourceManual, ""))
	page := pageOf(t, api, "")
	names := func(groups []duplicates.Group) (out []string) {
		for _, g := range groups {
			out = append(out, g.Name)
		}
		return out
	}
	if !slices.Equal(names(page.Likely), []string{"Big", "Shop"}) || !slices.Equal(names(page.Unclear), []string{"Bakery", "Cafe"}) || !page.CanEdit || !page.Today.Equal(day(18)) {
		t.Errorf("got %v and %v", names(page.Likely), names(page.Unclear))
	}
	a := page.Answer
	if a.Case != duplicates.Likely || a.Count != 2 || a.First.Name != "Big" || a.Extra.Off != duplicates.TooLow || a.Extra.Total.Amount != usd(62_00) {
		t.Errorf("answers %+v", a)
	}
	if cafe := page.Unclear[1]; !cafe.Day.Equal(day(12)) || !cafe.LastDay.Equal(day(14)) || cafe.File != "April.csv" || cafe.Amount != usd(-5_00) {
		t.Errorf("got %+v", cafe)
	}
	if one := pageOf(t, api, "march"); one.File != "March.csv" || one.Others != 3 || len(one.Likely) != 1 {
		t.Errorf("one file has %+v", one)
	}
	if none := pageOf(t, api, "gone"); none.Answer.Case != duplicates.None || none.Others != 4 {
		t.Errorf("a file that is gone has %+v", none)
	}
	merge(t, f, api, "typed", nil)
	merge(t, f, api, "x1", nil)
	if page := pageOf(t, api, ""); page.Answer.Case != duplicates.Unclear || page.Answer.Count != 2 {
		t.Errorf("answers %+v", page.Answer)
	}
}

func TestAGroupHasTheNamesOfBoth(t *testing.T) {
	bill := with(pay("bill", 10, domain.TxnSourceRecurring, ""), func(t *domain.Transaction) { t.Payee, t.Desc = "", "Internet" })
	other := with(filed("filed", 11), func(t *domain.Transaction) { t.Payee, t.Desc = "", "CARD 0231" })
	_, api := household(t, bill, other, with(typed("one", 14), func(t *domain.Transaction) { t.Payee = "Cafe" }),
		with(filed("two", 14), func(t *domain.Transaction) { t.Payee = "CAFE" }))
	names := func(g duplicates.Group) []string { return []string{g.Name, g.OtherName} }
	page := pageOf(t, api, "")
	if len(page.Unclear) != 1 || len(page.Likely) != 1 {
		t.Fatalf("got %+v", page)
	}
	if got := names(page.Unclear[0]); !slices.Contains(got, "Internet") || !slices.Contains(got, "Card") {
		t.Errorf("got %q", got)
	}
	if got := page.Likely[0].OtherName; got != "" {
		t.Errorf("the same payee is there as %q too", got)
	}
}

func TestTwoNamesAreAskedAboutOnce(t *testing.T) {
	called := func(name string, x domain.Transaction) domain.Transaction { x.Payee = name; return x }
	f, api := household(t, called("Fiberline", pay("bill1", 1, domain.TxnSourceRecurring, "")), called("Shell", filed("gas1", 2)),
		called("Fiberline", pay("bill2", 11, domain.TxnSourceRecurring, "")), called("Shell", filed("gas2", 12)),
		called("Fiberline", typed("typed", 16)), called("Fiberline", filed("same", 16)))
	before := len(f.Store.Dump()["appkv"])
	count := func(unclear, kept int) {
		t.Helper()
		if page := pageOf(t, api, ""); len(page.Unclear) != unclear || len(page.Kept) != kept || len(page.Likely) != 1 || page.Likely[0].Remembers {
			t.Fatalf("got %+v", page)
		}
	}
	count(2, 0)
	c := compare(t, api, "gas1")
	if !c.Remembers {
		t.Error("the page cannot say that it will not ask again")
	}
	if _, err := api.KeepApart(t.Context(), c.Entries); err != nil {
		t.Fatal(err)
	}
	count(0, 2)
	if _, err := api.AskAgain(t.Context(), "gas2"); err != nil {
		t.Fatal(err)
	}
	count(1, 1) // a person said it of the first pair itself
	if _, err := api.AskAgain(t.Context(), "gas1"); err != nil {
		t.Fatal(err)
	}
	count(2, 0)
	if after := len(f.Store.Dump()["appkv"]); after != before {
		t.Errorf("%d values are left, not %d", after, before)
	}
	// A pair that is merged later says that the names can be one payee.
	if _, err := api.KeepApart(t.Context(), c.Entries); err != nil {
		t.Fatal(err)
	}
	merge(t, f, api, "gas2", nil)
	if text, _ := f.Store.Dump()["appkv"][dedupe.ApartNamesName("shell")]; len(text) != 0 {
		t.Errorf("the names are still kept: %s", text)
	}
}

// The bank's file brought a bill a day after CashFlux booked it. Both are counted until they are merged.
func TestABillTheBankBookedLaterIsLikely(t *testing.T) {
	f, api := household(t, pay("bill", 10, domain.TxnSourceRecurring, ""), filed("filed", 11))
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "net", Label: "Shop", Cadence: domain.CadenceMonthly, NextDue: day(10).AddDate(0, 1, 0)})
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.BillLink("net", day(10), "bill", day(10)))
	page := pageOf(t, api, "")
	if len(page.Likely) != 1 || page.Likely[0].Why != duplicates.WhyBillDays || !page.Likely[0].LastDay.Equal(day(11)) ||
		page.Answer.Case != duplicates.Likely || page.Answer.Extra.Off != duplicates.TooLow || page.Answer.Extra.Total.Amount != usd(12_00) {
		t.Fatalf("got %+v", page)
	}
	if c := compare(t, api, "bill"); !c.Likely || c.Why != duplicates.WhyBillDays {
		t.Errorf("got %+v", c.Group)
	}
	merge(t, f, api, "bill", nil)
	if page = pageOf(t, api, ""); page.Answer.Case != duplicates.None {
		t.Errorf("got %+v", page)
	}
}

func TestHowFarOffTheBalancesAre(t *testing.T) {
	in := func(id string, d int, currency string, minor int64, source domain.TxnSource) domain.Transaction {
		out := pay(id, d, source, "")
		out.AccountID, out.Amount = currency, money.New(minor, currency)
		return out
	}
	twice := func(id string, d int, currency string, minor int64) []domain.Transaction {
		return []domain.Transaction{in(id, d, currency, minor, domain.TxnSourceManual), in(id+"2", d, currency, minor, domain.TxnSourceImported)}
	}
	for _, tt := range []struct {
		name string
		rows []domain.Transaction
		off  duplicates.Off
		size int64
		left []string
	}{
		{"income", twice("a", 10, "USD", 9_00), duplicates.TooHigh, 9_00, nil},
		{"both ways", append(twice("a", 10, "USD", 9_00), twice("b", 11, "USD", -9_00)...), duplicates.Even, 0, nil},
		{"later", twice("a", 25, "USD", 9_00), duplicates.Even, 0, nil},
		{"no rate", twice("a", 10, "JPY", -900), duplicates.Unknown, 0, []string{"JPY"}},
		{"one without a rate", append(twice("a", 10, "JPY", -900), twice("b", 10, "EUR", -9_00)...), duplicates.TooLow, 18_00, []string{"JPY"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, api := household(t, tt.rows...)
			if _, err := f.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2})})
			}}); err != nil {
				t.Fatal(err)
			}
			for _, currency := range []string{"USD", "EUR", "JPY"} {
				kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: currency, Name: currency, Class: domain.ClassAsset, Currency: currency, OpeningBalance: money.Zero(currency)})
			}
			got := pageOf(t, api, "").Answer.Extra
			if got.Off != tt.off || got.Total.Amount != usd(tt.size) || !slices.Equal(got.Total.Missing, tt.left) {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestDamagedRecordsAreAnError(t *testing.T) {
	for _, table := range []string{"transactions", "accounts", "txnlinks", "documents", "payeealiases", "goals", "debt_payment_links", "recurring", "events", "customfielddefs", "members", "categories", "holdings"} {
		f, api := household(t, typed("typed", 10), filed("filed", 10))
		f.Unreadable("a record is damaged")
		f.Store.Write(t, table, "damaged", 7)
		if _, err := api.Compare(t.Context(), "typed", nil); err == nil {
			t.Errorf("a damaged record of %s was passed over", table)
		}
	}
	f, api := household(t, typed("typed", 10), filed("filed", 10))
	c := compare(t, api, "typed")
	all := duplicates.Merge{Group: c.Entries, TickedIDs: c.Ticked}
	for name, text := range map[string]string{dedupe.ApartName("typed"): "{", "regularSpendOverrides.v1": "{"} {
		f.Store.Write(t, "appkv", name, text)
		if _, err := api.Merge(t.Context(), all); err == nil {
			t.Errorf("a damaged value %s was passed over", name)
		}
		f.Store.Write(t, "appkv", name, "")
	}
	f.Store.Write(t, "tasks", "damaged", 7)
	if _, err := api.Merge(t.Context(), all); err == nil {
		t.Error("a damaged task was passed over")
	}
	f.Unreadable("a task is damaged")
	f.Store.FailCommits(errors.New("full"))
	if _, err := api.KeepApart(t.Context(), c.Entries); err == nil {
		t.Error("a full disk was passed over")
	}
}
