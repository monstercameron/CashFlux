// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"maps"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// oldDebts has a card on which everything is certain, a loan with an entry that is not, and a debt
// that has always had the one sign.
func oldDebts(t *testing.T) (*kerneltest.Fixture, accounts.API) {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions = accounts.Reactions() })
	card := debt("card", "Card", domain.TypeCreditCard, domain.LiabilityPositiveOwed)
	loan := debt("loan", "A loan", domain.TypeLoan, domain.LiabilityPositiveOwed)
	fine := debt("fine", "Fine", domain.TypeCreditCard, domain.LiabilityNegativeOwed)
	card.OpeningBalance, loan.OpeningBalance, fine.OpeningBalance = usd(1000_00), usd(500_00), usd(-10_00)
	kerneltest.Seed(t, f, kernel.Accounts, card, loan, fine)
	kerneltest.Seed(t, f, kernel.BalanceSnapshots, domain.BalanceSnapshot{ID: "start", AccountID: "card", BalanceMinor: 1000_00, Currency: "USD", AsOf: day(1)},
		domain.BalanceSnapshot{ID: "other", AccountID: "fine", BalanceMinor: -10_00, Currency: "USD", AsOf: day(1)})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "typed", AccountID: "card", Date: day(2), Desc: "Shop", Amount: usd(-50_00), Source: domain.TxnSourceManual},
		domain.Transaction{ID: "read", AccountID: "card", Date: day(3), Desc: "Cinema", Amount: usd(12_00), Source: domain.TxnSourceScanned},
		domain.Transaction{ID: "unclear", AccountID: "loan", Date: day(3), Desc: "Fee", Payee: "Bank", Amount: usd(-5_00)},
	)
	return f, accounts.New(f.Kernel)
}

func repairs(t *testing.T, api accounts.API) map[string]accounts.DebtRepairRow {
	t.Helper()
	got, err := api.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.AllDebts})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]accounts.DebtRepairRow{}
	for _, row := range got.Rows {
		out[row.AccountID] = row
	}
	return out
}

func TestADebtIsConvertedAndReported(t *testing.T) {
	f, api := oldDebts(t)
	ready := repairs(t, api)
	if len(ready) != 2 || ready["card"].State != accounts.DebtReady || ready["card"].Before != usd(-962_00) || ready["card"].After != usd(-1062_00) {
		t.Fatalf("before: %+v", ready)
	}
	before := f.Store.Dump()
	if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: " "}); !slices.Equal(problemCodes(t, err), []string{"copy=" + accounts.ProblemNoCopy}) {
		t.Fatalf("without a copy: %v", err)
	}
	wrong := usd(1)
	if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c1", Expected: &wrong}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("another balance than the one that was shown: %v", err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatal("a refused conversion changed something")
	}
	if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c1"}); err != nil {
		t.Fatal(err)
	}
	if got := record(t, f, kernel.BalanceSnapshots, "start").BalanceMinor; got != -1000_00 {
		t.Errorf("the recorded balance is %d", got)
	}
	want := accounts.DebtRepairRow{AccountID: "card", Account: "Card", State: accounts.DebtDone, Before: usd(-962_00), After: usd(-1062_00),
		On: kerneltest.Now, Copy: "c1", Entries: 1, Months: []accounts.DebtRepairMonth{{Month: day(1),
			SpentBefore: usd(50_00), SpentAfter: usd(62_00), EarnedBefore: usd(12_00), EarnedAfter: usd(0)}}}
	got := repairs(t, api)["card"]
	if !got.On.Equal(want.On) {
		t.Errorf("converted on %v", got.On)
	}
	if want.On = got.On; !reflect.DeepEqual(got, want) {
		t.Errorf("report:\n got %+v\nwant %+v", got, want)
	}
	again, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c2"})
	if err != nil || again.Changed() {
		t.Errorf("converting twice: changed %v, %v", again.Changed(), err)
	}
	if fine, err := api.RepairDebt(t.Context(), "fine", accounts.DebtRepair{}); err != nil || fine.Changed() {
		t.Errorf("a debt that was right all along: changed %v, %v", fine.Changed(), err)
	}
}

func TestAPersonChoosesHowToReadADebt(t *testing.T) {
	for reading, want := range map[accounts.DebtReading]struct{ entry, balance int64 }{
		accounts.DebtAsShown: {5_00, -495_00}, accounts.DebtAsTyped: {-5_00, -505_00},
	} {
		f, api := oldDebts(t)
		row := repairs(t, api)["loan"]
		if row.State != accounts.DebtAsks || row.Question != accounts.ProblemDebtUnclear || row.Before != usd(-495_00) || row.After != row.Before ||
			*row.Shown != usd(-495_00) || *row.Typed != usd(-505_00) || len(row.Open) != 1 ||
			row.Open[0] != (accounts.StatementRow{ID: "unclear", Day: day(3), Description: "Fee", Payee: "Bank", Amount: usd(-5_00)}) {
			t.Fatalf("question = %+v", row)
		}
		if _, err := api.RepairDebt(t.Context(), "loan", accounts.DebtRepair{Copy: "c"}); !slices.Equal(problemCodes(t, err), []string{"reading=" + accounts.ProblemDebtUnclear}) {
			t.Fatalf("without an answer: %v", err)
		}
		expected := usd(want.balance)
		if _, err := api.RepairDebt(t.Context(), "loan", accounts.DebtRepair{Copy: "c", Reading: reading, Expected: &expected}); err != nil {
			t.Fatal(err)
		}
		if got := record(t, f, kernel.Transactions, "unclear").Amount; got != usd(want.entry) {
			t.Errorf("%s: the entry is %v", reading, got)
		}
		if now, err := api.Balance(t.Context(), "loan"); err != nil || now.Now != expected {
			t.Errorf("%s: the account reads %v, %v", reading, now.Now, err)
		}
	}
}

// What cannot be converted is listed with the reason, and those with a question come first.
// A name with a small first letter came after every other.
func TestDebtsAreInTheOrderOfTheirNames(t *testing.T) {
	f, api := oldDebts(t)
	for _, name := range []string{"bank loan", "Zebra card"} {
		seeded := debt(name, name, domain.TypeCreditCard, domain.LiabilityPositiveOwed)
		seeded.OpeningBalance = usd(1_00)
		kerneltest.Seed(t, f, kernel.Accounts, seeded)
	}
	got, err := api.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.AllDebts})
	var names []string
	for _, row := range got.Rows {
		names = append(names, row.Account)
	}
	if want := []string{"A loan", "bank loan", "Card", "Zebra card"}; err != nil || !slices.Equal(names, want) { // the first one asks
		t.Errorf("%q, want %q, %v", names, want, err)
	}
}

func TestDebtsWithQuestions(t *testing.T) {
	f, api := oldDebts(t)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "huge", AccountID: "card", Date: day(4), Desc: "Huge", Amount: usd(math.MinInt64), Source: domain.TxnSourceScanned})
	got, err := api.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.AllDebts})
	if err != nil || !got.CanEdit || len(got.Rows) != 2 || got.Rows[0].Account != "A loan" || got.Rows[1].Question != accounts.ProblemDebtRange || got.Rows[1].Shown != nil {
		t.Fatalf("%+v, %v", got, err)
	}

	f, api = oldDebts(t)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "ticked", AccountID: "card", Date: day(4), Desc: "Shop", Amount: usd(-7_00), Source: domain.TxnSourceManual, Cleared: true},
		domain.Transaction{ID: "set", AccountID: "card", Date: day(5), Desc: "Set", Amount: usd(3_00), BalanceCheckpointAt: day(5)},
		domain.Transaction{ID: "reconcile-adjust-1", AccountID: "card", Date: day(6), Desc: "Adjusted", Amount: usd(2_00), Cleared: true})
	if row := repairs(t, api)["card"]; row.Question != accounts.ProblemDebtChecked || row.Shown == nil || row.Typed != nil {
		t.Errorf("a checked balance that would not stay: %+v", row)
	}
	if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c", Reading: accounts.DebtAsTyped}); !slices.Equal(problemCodes(t, err), []string{"reading=" + accounts.ProblemDebtChecked}) {
		t.Errorf("a reading that changes a checked balance: %v", err)
	}
}

// Entries made on a converted debt say so. One that comes from a device that had not converted yet
// does not, and is converted when the app looks again.
func TestWhatComesAfterwards(t *testing.T) {
	f, api := oldDebts(t)
	if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c"}); err != nil {
		t.Fatal(err)
	}
	put := func(name string, plan func(*kernel.Tx) error) {
		t.Helper()
		if _, err := f.Kernel.Do(t.Context(), kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: plan}); err != nil {
			t.Fatal(err)
		}
	}
	put("test.add", func(tx *kernel.Tx) error {
		if err := kernel.Create(tx, kernel.BalanceSnapshots, domain.BalanceSnapshot{ID: "later", AccountID: "card", BalanceMinor: -1, AsOf: day(9)}); err != nil {
			return err
		}
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{ID: "new", AccountID: "card", Date: day(9), Desc: "Shop", Amount: usd(-9_00)})
	})
	put("test.remove", func(tx *kernel.Tx) error {
		if _, err := kernel.Delete(tx, kernel.BalanceSnapshots, "start"); err != nil {
			return err
		}
		_, err := kernel.Delete(tx, kernel.Transactions, "typed")
		return err
	})
	if row := repairs(t, api)["card"]; row.State != accounts.DebtDone {
		t.Fatalf("new entries are to be converted: %+v", row)
	}
	if entry, history := record(t, f, kernel.Transactions, "new"), record(t, f, kernel.BalanceSnapshots, "later"); entry.DebtMark.Read != domain.DebtNew || history.DebtMark.Read != domain.DebtNew {
		t.Errorf("marks: %+v, %+v", entry.DebtMark, history.DebtMark)
	}

	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "late", AccountID: "card", Date: day(8), Desc: "Cinema", Amount: usd(3_00), Source: domain.TxnSourceScanned},
		domain.Transaction{ID: "late-unclear", AccountID: "card", Date: day(8), Desc: "?", Amount: usd(4_00)})
	if row := repairs(t, api)["card"]; row.State != accounts.DebtReady {
		t.Fatalf("an entry that came in: %+v", row)
	}
	if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c2"}); err != nil {
		t.Fatal(err)
	}
	if got := record(t, f, kernel.Transactions, "late").Amount; got != usd(-3_00) {
		t.Errorf("the entry that came in is %v", got)
	}
	if row := repairs(t, api)["card"]; row.State != accounts.DebtAsks || len(row.Open) != 1 || row.Copy != "c" || row.Shown == nil || row.Typed == nil || row.Shown.Amount-row.Typed.Amount != -8_00 {
		t.Errorf("what is left: %+v", row)
	}
}

func TestUnreadableDebts(t *testing.T) {
	for _, table := range []string{"accounts", "transactions", "balance_snapshots"} {
		f, api := oldDebts(t)
		f.Store.Write(t, table, "broken", "{")
		if _, err := api.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.AllDebts}); err == nil {
			t.Errorf("%s: an unreadable record was hidden", table)
		}
		if _, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c"}); err == nil && table != "accounts" {
			t.Errorf("%s: converted past an unreadable record", table)
		}
		f.Store.Write(t, table, "broken", nil)
	}
	_, api := oldDebts(t)
	if _, err := api.RepairDebt(t.Context(), "gone", accounts.DebtRepair{Copy: "c"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a debt that is not there: %v", err)
	}
}

// The promises of every command, see TestCommandPromises.
func TestRepairDebtKeepsThePromises(t *testing.T) {
	f, api := oldDebts(t)
	before := f.Store.Dump()
	repair := func() (kernel.Receipt, error) {
		return api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c"})
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := repair(); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer got %v", err)
	}
	f.Identity.Become(domain.RoleOwner)
	f.Store.FailCommits(errors.New("disk full"))
	if _, err := repair(); err == nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Errorf("a write that failed: %v, or it left something behind", err)
	}
	f.Store.FailCommits(nil)
	receipt, err := repair()
	if err != nil {
		t.Fatal(err)
	}
	// The app would convert again at the next change, so the way back is the copy.
	after := f.Store.Dump()
	undone, err := f.Kernel.Undo(t.Context(), receipt)
	if got := withoutHistory(f.Store.Dump()); err != nil || !reflect.DeepEqual(got, withoutHistory(before)) {
		t.Fatalf("undo: %v, or it is not exact", err)
	}
	// What somebody took back stays so until a person asks for it again.
	if row := repairs(t, api)["card"]; row.State != accounts.DebtLeft || row.After != usd(-1062_00) {
		t.Errorf("after the undo: %+v", row)
	}
	if _, err := f.Kernel.Undo(t.Context(), undone); err != nil || !reflect.DeepEqual(withoutHistory(f.Store.Dump()), withoutHistory(after)) {
		t.Errorf("redo: %v, or it is not exact", err)
	}
	if row := repairs(t, api)["card"]; row.State != accounts.DebtDone {
		t.Errorf("after the redo: %+v", row)
	}
	if _, err := f.Kernel.Reverse(t.Context(), receipt.EntryID, agreed); err != nil || record(t, f, kernel.Accounts, "card").DebtRepair != nil {
		t.Errorf("undo from the history: %v", err)
	}
	if _, err := repair(); err != nil || repairs(t, api)["card"].State != accounts.DebtDone {
		t.Errorf("asked for again: %v", err)
	}
}

// withoutHistory leaves out what every command adds to.
func withoutHistory(dump map[string]map[string]string) map[string]map[string]string {
	out := maps.Clone(dump)
	delete(out, kernel.History.Table())
	return out
}

// An entry from after the conversion has the one sign. While it is there the debt does not go back to the old
// one, and without it the conversion can still be undone.
func TestAnUndoOfTheConversionWithLaterEntries(t *testing.T) {
	f, api := oldCard(t, expense("shop", 3, 50_00))
	kerneltest.Seed(t, f, kernel.BalanceSnapshots, domain.BalanceSnapshot{ID: "start", AccountID: "card", BalanceMinor: 1000_00, Currency: "USD", AsOf: day(1)},
		domain.BalanceSnapshot{ID: "elsewhere", AccountID: "card2", BalanceMinor: -1_00, Currency: "USD", AsOf: day(1)})
	receipt, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c"})
	if err != nil {
		t.Fatal(err)
	}
	for name, add := range map[string]func(tx *kernel.Tx) error{
		"an entry": func(tx *kernel.Tx) error {
			return kernel.Create(tx, kernel.Transactions, domain.Transaction{ID: "new", AccountID: "card", Date: day(9), Desc: "Shop", Amount: usd(-9_00)})
		},
		"a balance": func(tx *kernel.Tx) error {
			return kernel.Create(tx, kernel.BalanceSnapshots, domain.BalanceSnapshot{ID: "later", AccountID: "card", BalanceMinor: -1, AsOf: day(9)})
		},
	} {
		f.Clock.Set(f.Clock.Now().Add(time.Hour))
		added, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.add", Needs: kernel.EditRecords, Plan: add})
		if err != nil {
			t.Fatal(err)
		}
		before := f.Store.Dump()
		if _, err := f.Kernel.Reverse(t.Context(), receipt.EntryID, agreed); !slices.Equal(problemCodes(t, err), []string{"=" + accounts.ProblemDebtBooked}) || !reflect.DeepEqual(f.Store.Dump(), before) {
			t.Errorf("with %s: %v", name, err)
		}
		if _, err := f.Kernel.Undo(t.Context(), added); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.Kernel.Reverse(t.Context(), receipt.EntryID, agreed); err != nil {
		t.Errorf("without them: %v", err)
	}
}

// An entry that came in after the conversion still has the old sign, so the debt can go back to it, also when somebody
// has given that entry another name meanwhile.
func TestAConversionCanBeUndoneWithAnEntryThatIsNotConverted(t *testing.T) {
	f, api := oldCard(t, expense("shop", 3, 50_00))
	receipt, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c"})
	if err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(f.Clock.Now().Add(time.Hour))
	kerneltest.Seed(t, f, kernel.Transactions, expense("late", 5, 7_00))
	if _, err := change(t, f, "late", func(t *domain.Transaction) { t.Desc = "Bakery" }); err != nil {
		t.Fatal(err)
	}
	if err := back(t, f, receipt.EntryID); err != nil {
		t.Fatal(err)
	}
	if card := record(t, f, kernel.Accounts, "card"); card.DebtRepair != nil || card.LiabilitySign != domain.LiabilityPositiveOwed {
		t.Errorf("the card is %+v", card)
	}
}

// RepairDebt only drops an income category from entries that turned from positive into spending;
// entries that stay positive keep their income category.
func TestRepairDebtUnfilesOnlyEntriesTurnedIntoSpending(t *testing.T) {
	f, api := oldDebts(t)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "pay", Name: "Income", Kind: domain.KindIncome})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "kept-pos", AccountID: "card", Date: day(4), Desc: "Refund", Amount: usd(20_00), CategoryID: "pay", Source: domain.TxnSourceImported},
		domain.Transaction{ID: "flipped", AccountID: "card", Date: day(5), Desc: "Tickets", Amount: usd(15_00), CategoryID: "pay", Source: domain.TxnSourceScanned},
	)
	receipt, err := api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c", Reading: accounts.DebtAsTyped})
	if err != nil {
		t.Fatal(err)
	}
	if len(receipt.Notices) != 1 || receipt.Notices[0].Code != accounts.NoticeDebtUnfiled {
		t.Errorf("notices = %+v, want one %s", receipt.Notices, accounts.NoticeDebtUnfiled)
	}
	if got := record(t, f, kernel.Transactions, "kept-pos").CategoryID; got != "pay" {
		t.Errorf("entry kept positive lost category: %q", got)
	}
	if got := record(t, f, kernel.Transactions, "flipped").CategoryID; got != "" {
		t.Errorf("entry flipped to spending kept income category: %q", got)
	}
}
