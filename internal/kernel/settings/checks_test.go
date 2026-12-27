// SPDX-License-Identifier: MIT

package settings_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

var missingFile = settings.Finding{ID: "file:lease", Kind: settings.FindingNoFile, Name: "Lease", Count: 1, Href: "/artifacts"}

func (h *host) Safety(context.Context) (settings.Safety, error) {
	return settings.Safety{Household: "Home", Sample: true}, h.err("safety")
}

func (h *host) Checks(context.Context) ([]settings.Finding, error) {
	return append([]settings.Finding{missingFile}, h.calm...), h.err("checks")
}

func (h *host) Accept(_ context.Context, id string) (*settings.Copy, error) {
	h.question = "accept " + id
	return &settings.Copy{ID: "kept"}, nil
}

func (h *host) GoBack(_ context.Context, id string) (settings.Copy, error) {
	h.question = "back " + id
	return settings.Copy{ID: "kept"}, nil
}

func (h *host) StartSample(context.Context) (*settings.Copy, error) {
	h.question = "sample"
	return &settings.Copy{ID: "kept"}, nil
}

// Files on another device are in the look through the records, and are not counted as something to put right.
func TestCalmFindingsAreNotCounted(t *testing.T) {
	_, api, h := household(t)
	h.calm = []settings.Finding{{ID: "files:elsewhere", Kind: settings.FindingElsewhere, Count: 24}, {ID: "files:notHere", Kind: settings.FindingNotHere, Count: 1}}
	if found := must(t, api.Checks); len(found) != 3 {
		t.Errorf("the look finds %+v", found)
	}
	if got := must(t, api.Safety).Findings; got != 1 {
		t.Errorf("%d findings are counted", got)
	}
}

func TestChecksOfSoundRecords(t *testing.T) {
	_, api, h := household(t)
	if found := must(t, api.Checks); !reflect.DeepEqual(found, []settings.Finding{missingFile}) {
		t.Errorf("sound records: %+v", found)
	}
	want := settings.Safety{Household: "Home", Sample: true, Today: today, CanEdit: true, Findings: 1}
	if got := must(t, api.Safety); !reflect.DeepEqual(got, want) {
		t.Errorf("safety: %+v, want %+v", got, want)
	}
	for _, query := range []string{"safety", "checks"} {
		h.fails = query
		if _, err := api.Safety(t.Context()); !errors.Is(err, errDevice) {
			t.Errorf("safety while %s fails: %v", query, err)
		}
	}
}

func TestChecksNameWhatIsWrong(t *testing.T) {
	f, api, _ := household(t)
	f.Broken("the checks are about such records", integrity.CheckOrphanAccount, integrity.CheckTransferOrphan)
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	earlier := day(time.January, 12)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "dollars", Date: earlier, Payee: " Corner shop ", CategoryID: "old", Amount: usd(-500), MemberID: "sam"},
		domain.Transaction{ID: "t2", AccountID: "dollars", Date: today, Desc: "Bakery", CategoryID: "old", Amount: usd(-300), MemberIDs: []string{"sam", "kim"}},
		domain.Transaction{ID: "t3", AccountID: "closed", Date: today, Desc: "Cinema", Amount: usd(-900), MemberID: domain.GroupOwnerID,
			Splits: []domain.CategorySplit{{CategoryID: "food", Amount: usd(-400)}, {CategoryID: "old", Amount: usd(-500)}}},
		domain.Transaction{ID: "t4", AccountID: "dollars", TransferAccountID: "euros", Date: earlier, Desc: "To savings", Amount: usd(-2500)})
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "nameless", Name: " ", Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeCash, OwnerID: "kim", OpeningBalance: usd(0),
	})
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "empty", Name: "Hobbies", Period: domain.PeriodMonthly, Limit: usd(100), CategoryID: "old"},
		domain.Budget{ID: "both", Name: "Both", Period: domain.PeriodMonthly, Limit: usd(100), CategoryIDs: []string{"old", "food"}},
		domain.Budget{ID: "tags", Name: "Tagged", Period: domain.PeriodMonthly, Limit: usd(100), TrackedTags: []string{"trip"}})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "goal", TargetAmount: usd(100), CurrentAmount: usd(0)})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "blank", Kind: domain.KindExpense})

	got := make(map[string]settings.Finding)
	for _, finding := range must(t, api.Checks) {
		got[finding.ID] = finding
	}
	delete(got, missingFile.ID)
	want := make(map[string]settings.Finding)
	for _, finding := range []struct {
		kind       settings.FindingKind
		what, name string
		count      int
		href       string
	}{
		{settings.FindingNoCategory, "old", "Corner shop", 3, "/transactions?month=2026-01&open=t1"},
		{settings.FindingNoMember, "kim", "Bakery", 2, "/transactions?month=2026-03&open=t2"},
		{settings.FindingNoAccount, "closed", "Cinema", 1, "/transactions?month=2026-03&open=t3"},
		{settings.FindingHalf, "t4", "To savings", 1, "/transactions?month=2026-01&open=t4"},
		{settings.FindingEmptyBudget, "empty", "Hobbies", 1, "/budgets?open=empty"},
		{settings.FindingUnnamed, "nameless", "", 1, "/accounts?open=nameless"},
		{settings.FindingUnnamed, "goal", "", 1, "/goals?open=goal"},
		{settings.FindingUnnamed, "blank", "", 1, "/categories?open=blank"},
	} {
		id := string(finding.kind) + ":" + finding.what
		want[id] = settings.Finding{ID: id, Kind: finding.kind, Name: finding.name, Count: finding.count, Href: finding.href}
	}
	for id, finding := range want {
		if got[id] != finding {
			t.Errorf("%s: %+v, want %+v", id, got[id], finding)
		}
		delete(got, id)
	}
	if len(got) > 0 {
		t.Errorf("found too much: %+v", got)
	}
}

// Records saved in a broken shape by an older version are named by Checks and left untouched
// (ADR 0002, rule 11).
func TestChecksNameBrokenRecordShapesWithoutChangingThem(t *testing.T) {
	f, api, _ := household(t)
	f.Broken("legacy saved records with broken shapes are named, not silently edited",
		integrity.CheckTransferExtras, integrity.CheckSplitCategory,
		integrity.CheckCategoryDirection, integrity.CheckMoneyBackCategory)
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	mar10 := day(time.March, 10)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
		domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "tr-out", AccountID: "dollars", TransferAccountID: "euros", TransferGroupID: "g1", Date: mar10, Desc: "Move", Amount: usd(-1000)},
		domain.Transaction{ID: "tr-in", AccountID: "euros", TransferAccountID: "dollars", TransferGroupID: "g1", Date: mar10, Desc: "Move", Amount: money.New(900, "EUR"), MoneyBack: true},
		domain.Transaction{ID: "sp-stale", AccountID: "dollars", Date: mar10, Payee: "Market", Amount: usd(-1000), CategoryID: "food",
			Splits: []domain.CategorySplit{{CategoryID: "food", Amount: usd(-600)}, {CategoryID: "home", Amount: usd(-400)}}},
		domain.Transaction{ID: "exp-inc", AccountID: "dollars", Date: mar10, Payee: "Shop", Amount: usd(-500), CategoryID: "salary"},
		domain.Transaction{ID: "mb-inc", AccountID: "dollars", Date: mar10, Payee: "Refund", Amount: usd(300), CategoryID: "salary", MoneyBack: true},
	)
	before := f.Store.Dump()

	got := make(map[string]settings.Finding)
	for _, finding := range must(t, api.Checks) {
		got[finding.ID] = finding
	}
	for _, want := range []settings.Finding{
		{ID: "transferExtras:tr-in", Kind: settings.FindingTransferExtras, Name: "Move", Count: 1, Href: "/transactions?month=2026-03&open=tr-in"},
		{ID: "splitCategory:sp-stale", Kind: settings.FindingSplitCategory, Name: "Market", Count: 1, Href: "/transactions?month=2026-03&open=sp-stale"},
		{ID: "categoryDirection:exp-inc", Kind: settings.FindingCategoryDirection, Name: "Shop", Count: 1, Href: "/transactions?month=2026-03&open=exp-inc"},
		{ID: "moneyBackCategory:mb-inc", Kind: settings.FindingMoneyBackCategory, Name: "Refund", Count: 1, Href: "/transactions?month=2026-03&open=mb-inc"},
	} {
		if got[want.ID] != want {
			t.Errorf("%s = %+v, want %+v", want.ID, got[want.ID], want)
		}
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatal("Checks modified saved records")
	}
}

// When one device books a recurring due date and another matches the bank's payment to it before
// syncing, Checks reports it without changing or deleting any transaction.
func TestChecksFindDueDatesPaidTwice(t *testing.T) {
	f, api, _ := household(t)
	f.Broken("two devices both paid the same due dates before syncing", integrity.CheckPaidTwice)
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	bookedID := func(itemID string, due time.Time) string {
		return transfer.RowID(bills.BookingID(itemID, due), "transaction")
	}
	mar1, mar8, apr1 := day(time.March, 1), day(time.March, 8), day(time.April, 1)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "gym", Label: "Gym", AccountID: "dollars", CategoryID: "food", Amount: usd(-3010), Cadence: domain.CadenceWeekly, Autopost: true},
		domain.Recurring{ID: "rent", Label: "Rent", AccountID: "dollars", CategoryID: "food", Amount: usd(-100000), Cadence: domain.CadenceMonthly, Autopost: true},
		domain.Recurring{ID: "water", Label: "Water", AccountID: "dollars", CategoryID: "food", Amount: usd(-4500), Cadence: domain.CadenceMonthly},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: bookedID("gym", mar1), AccountID: "dollars", Date: mar1, Desc: "Gym", CategoryID: "food", Amount: usd(-3010), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "bank-gym-1", AccountID: "dollars", Date: day(time.March, 2), Payee: "GYM", CategoryID: "food", Amount: usd(-3010), Source: domain.TxnSourceImported},
		domain.Transaction{ID: bookedID("gym", mar8), AccountID: "dollars", Date: mar8, Desc: "Gym", CategoryID: "food", Amount: usd(-3010), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "bank-gym-2", AccountID: "dollars", Date: day(time.March, 9), Payee: "GYM", CategoryID: "food", Amount: usd(-3010), Source: domain.TxnSourceImported},
		domain.Transaction{ID: bookedID("rent", mar1), AccountID: "dollars", Date: mar1, Desc: "Rent", CategoryID: "food", Amount: usd(-100000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "bank-rent-1", AccountID: "dollars", Date: day(time.March, 2), Payee: "RENT", CategoryID: "food", Amount: usd(-100000), Source: domain.TxnSourceImported},
		domain.Transaction{ID: bookedID("rent", apr1), AccountID: "dollars", Date: apr1, Desc: "Rent", CategoryID: "food", Amount: usd(-100000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "bank-water-1", AccountID: "dollars", Date: day(time.March, 2), Payee: "WATER", CategoryID: "food", Amount: usd(-4500), Source: domain.TxnSourceImported},
	)
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.TxnLink{ID: "m-gym-1", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{"bank-gym-1"}, RecurringID: "gym", OccurrenceDate: mar1},
		domain.TxnLink{ID: "m-gym-2", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{"bank-gym-2"}, RecurringID: "gym", OccurrenceDate: mar8},
		domain.TxnLink{ID: "m-rent-1", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{"bank-rent-1"}, RecurringID: "rent", OccurrenceDate: mar1},
		domain.TxnLink{ID: "m-water-1", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{"bank-water-1"}, RecurringID: "water", OccurrenceDate: mar1},
	)
	f.Store.Write(t, "appkv", bills.PaidKey, `{"recurring:gym|2026-03-01":1772323200,"recurring:gym|2026-03-08":1772928000,"recurring:rent|2026-03-01":1772323200,"recurring:rent|2026-04-01":1775001600}`)

	before := records(f)
	got := make(map[string]settings.Finding)
	for _, finding := range must(t, api.Checks) {
		got[finding.ID] = finding
	}
	delete(got, missingFile.ID)
	want := map[string]settings.Finding{
		"paidTwice:gym":  {ID: "paidTwice:gym", Kind: settings.FindingPaidTwice, Name: "Gym", Count: 2, Href: "/recurring?open=gym"},
		"paidTwice:rent": {ID: "paidTwice:rent", Kind: settings.FindingPaidTwice, Name: "Rent", Count: 1, Href: "/recurring?open=rent"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("checks: %+v, want %+v", got, want)
	}
	if safety := must(t, api.Safety); safety.Findings != 3 {
		t.Errorf("safety findings: %d, want 3", safety.Findings)
	}
	if !reflect.DeepEqual(before, records(f)) {
		t.Error("Checks changed or deleted records")
	}
}

// Whoever may only look cannot replace the household, and the device is not even asked.
func TestReplacingTakesTheRight(t *testing.T) {
	f, api, h := household(t)
	replace := map[string]func() (string, error){
		"accept file": func() (string, error) {
			kept, err := api.Accept(t.Context(), "file")
			return idOf(kept), err
		},
		"back copy": func() (string, error) {
			kept, err := api.GoBack(t.Context(), "copy")
			return kept.ID, err
		},
		"sample": func() (string, error) {
			kept, err := api.StartSample(t.Context())
			return idOf(kept), err
		},
	}
	for asked, do := range replace {
		if kept, err := do(); err != nil || kept != "kept" || h.question != asked {
			t.Errorf("%s: kept %q, asked %q, %v", asked, kept, h.question, err)
		}
	}
	f.Identity.Become(domain.RoleViewer)
	h.question = ""
	for asked, do := range replace {
		if kept, err := do(); !errors.Is(err, kernel.ErrForbidden) || kept != "" || h.question != "" {
			t.Errorf("%s by a viewer: kept %q, asked %q, %v", asked, kept, h.question, err)
		}
	}
	if safety := must(t, api.Safety); safety.CanEdit {
		t.Error("a viewer may edit")
	}
}

func idOf(kept *settings.Copy) string {
	if kept == nil {
		return ""
	}
	return kept.ID
}
