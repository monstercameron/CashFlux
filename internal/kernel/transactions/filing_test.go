// SPDX-License-Identifier: MIT

package transactions_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
	"github.com/monstercameron/CashFlux/internal/rules"
)

var everything = transactions.View{Time: allDays, Review: transactions.AllWaiting}

func review(t testing.TB, api transactions.API, view transactions.View) transactions.Review {
	t.Helper()
	out, err := api.Review(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func filing(t testing.TB, api transactions.API, id string, view transactions.View) transactions.Filing {
	t.Helper()
	out, err := api.Filing(t.Context(), id, view)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestReview(t *testing.T) {
	f, api := household(t)
	broken := record(t, f, kernel.Transactions, "split")
	broken.ID, broken.Amount = "broken", usd(-101_00)
	kerneltest.Seed(t, f, kernel.Transactions, broken, spent("cafe-2", "Cafe Paris", "", day(15), 4_00), spent("cafe-3", "Cafe Paris", "", day(16), 5_00))
	f.Broken("the review has to show a split that does not add up", integrity.CheckTransferOrphan, integrity.CheckSplitSum)
	r := review(t, api, everything)
	got := map[transactions.TierKind][]string{}
	for _, tier := range r.Tiers {
		for _, m := range tier.Merchants {
			for _, ref := range m.Transactions {
				got[tier.Kind] = append(got[tier.Kind], ref.ID)
			}
		}
	}
	same(t, "tiers", got, map[transactions.TierKind][]string{
		transactions.TierSure:     {"whole-4"},
		transactions.TierUnsure:   {"cafe-3", "cafe-2"}, // filed there once before
		transactions.TierOpen:     {"card-back", "shoes-back", "mystery"},
		transactions.TierTransfer: {"card-out"},
		transactions.TierBroken:   {"lone", "broken"},
	})
	same(t, "counts", []any{r.Count, r.Ready, r.FirstID, r.CanEdit}, []any{9, 3, "whole-4", true})
	cafe := r.Tiers[1].Merchants[0]
	same(t, "merchant", []any{cafe.Payee, cafe.From, cafe.To, cafe.Total.Amount, cafe.Suggested.Why}, []any{"Cafe Paris", day(15), day(16), usd(-9_00), transactions.WhyBefore})
	transfer := r.Tiers[3].Merchants[0]
	same(t, "transfer", transfer.Account, "Visa")
	same(t, "broken", []bool{r.Tiers[4].Merchants[0].Unpaired, r.Tiers[4].Merchants[1].Unbalanced}, []bool{true, true})
	same(t, "transfers only", review(t, api, transactions.View{Review: transactions.TransfersOnly}).Count, 1)

	drawer := filing(t, api, "cafe-3", everything)
	same(t, "drawer", []any{drawer.Place, drawer.Of, drawer.NextID, len(drawer.Same), drawer.CanRule, len(drawer.Categories)}, []any{2, 8, "cafe-2", 1, true, 3})
	same(t, "the last wraps", filing(t, api, "broken", everything).NextID, "whole-4")
	same(t, "outside", filing(t, api, "cafe-3", transactions.View{}).Place, 0)
	same(t, "money back", len(filing(t, api, "shoes-back", transactions.View{}).Categories), 4)
}

func TestReviewCategorizedWaitingRowMetadata(t *testing.T) {
	f, api := household(t)
	c1 := spent("bb-1", "Blue Bottle", "food", day(1), 6_00)
	c2 := spent("bb-2", "Blue Bottle", "food", day(2), 6_00)
	c3 := spent("bb-3", "Blue Bottle", "food", day(3), 6_00)
	high := spent("bb-high", "Blue Bottle", "food", day(10), 54_00)
	high.Tags = []string{reviewqueue.ReviewTag}
	flagged := spent("park", "City Parking", "food", day(11), 14_00)
	flagged.Tags = []string{reviewqueue.ReviewTag}
	self := spent("self", "Corner Cafe", "food", day(12), 8_00)
	self.Filing = domain.FiledByApp
	self.Reviewed = false
	self.Tags = []string{reviewqueue.ReviewTag}
	kerneltest.Seed(t, f, kernel.Transactions, c1, c2, c3, high, flagged, self)

	r := review(t, api, everything)
	byID := map[string]transactions.ReviewRow{}
	for _, row := range r.Rows {
		byID[row.Transactions[0].ID] = row
	}
	same(t, "tiers", []transactions.TierKind{byID["bb-high"].Tier, byID["park"].Tier, byID["self"].Tier, byID["mystery"].Tier},
		[]transactions.TierKind{transactions.TierCheck, transactions.TierCheck, transactions.TierCheck, transactions.TierOpen})
	var order []transactions.TierKind
	for _, tier := range r.Tiers {
		order = append(order, tier.Kind)
	}
	same(t, "order", order, []transactions.TierKind{
		transactions.TierSure, transactions.TierCheck, transactions.TierOpen, transactions.TierTransfer, transactions.TierBroken,
	})
	same(t, "high", []any{byID["bb-high"].Category, byID["bb-high"].Times, byID["bb-high"].ByItself, byID["bb-high"].CanAccept}, []any{"Eating", 9, false, true})
	same(t, "flagged", []any{byID["park"].Category, byID["park"].Times, byID["park"].ByItself, byID["park"].CanAccept}, []any{"Eating", 0, false, true})
	same(t, "self", []any{byID["self"].Category, byID["self"].Times, byID["self"].ByItself, byID["self"].CanAccept}, []any{"Eating", 0, true, true})
	same(t, "uncategorized cannot accept", byID["mystery"].CanAccept, false)
}

func TestFilingSingleItemHasNoNext(t *testing.T) {
	f, api := household(t)
	all := review(t, api, everything)
	var ids []string
	for _, tier := range all.Tiers {
		for _, m := range tier.Merchants {
			for _, ref := range m.Transactions {
				ids = append(ids, ref.ID)
			}
		}
	}
	if len(ids) < 2 {
		t.Fatalf("need at least 2 waiting items, got %v", ids)
	}
	last := filing(t, api, ids[len(ids)-1], everything)
	same(t, "last wraps to first", last.NextID, ids[0])
	done(t)(api.Snooze(t.Context(), refs(t, api, ids[:len(ids)-1]...)))
	only := filing(t, api, ids[len(ids)-1], everything)
	same(t, "single waiting item", []any{only.Place, only.Of, only.NextID}, []any{0, 0, ""})
	_ = f
}

func TestCategorize(t *testing.T) {
	f, api := household(t)
	tagged := spent("tagged", "XJ99", "fun", day(3), 1_00)
	tagged.Tags = []string{reviewqueue.ReviewTag}
	kerneltest.Seed(t, f, kernel.Transactions, tagged)
	choice := transactions.Categorized{Transactions: refs(t, api, "mystery", "tagged", "mystery", "split"), CategoryID: "food", RuleID: "rule"}
	receipt := done(t)(api.Categorize(t.Context(), choice))
	for _, id := range []string{"mystery", "tagged", "split"} {
		got := record(t, f, kernel.Transactions, id)
		same(t, id, []any{got.CategoryID, got.Reviewed, len(got.Splits)}, []any{"food", true, 0})
	}
	same(t, "tag", record(t, f, kernel.Transactions, "tagged").Tags, []string(nil))
	same(t, "rule", record(t, f, kernel.Rules, "rule").SetCategoryID, "food")
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	same(t, "undone", []bool{exists(t, f, kernel.Rules, "rule"), record(t, f, kernel.Transactions, "split").HasSplits()}, []bool{false, true})

	refused(t, transactions.ProblemTransferCategory)(api.Categorize(t.Context(), transactions.Categorized{Transactions: refs(t, api, "mystery", "out"), CategoryID: "food"}))
	refused(t, transactions.ProblemCategory)(api.Categorize(t.Context(), transactions.Categorized{Transactions: refs(t, api, "mystery")}))
	refused(t, transactions.ProblemDirection)(api.Categorize(t.Context(), transactions.Categorized{Transactions: refs(t, api, "mystery"), CategoryID: "pay"}))
	refused(t, transactions.ProblemNothingChosen)(api.Categorize(t.Context(), transactions.Categorized{CategoryID: "pay"}))
	refused(t, transactions.ProblemNothingChosen)(api.CategorizeAll(t.Context(), nil))
	done(t)(api.Categorize(t.Context(), transactions.Categorized{Transactions: refs(t, api, "shoes-back"), CategoryID: "fun"}))
	same(t, "money back", record(t, f, kernel.Transactions, "shoes-back").CategoryID, "fun")
	stale := []transactions.Ref{{ID: "mystery", Stamp: "old"}}
	if _, err := api.Categorize(t.Context(), transactions.Categorized{Transactions: stale, CategoryID: "food"}); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("a transaction that changed: %v", err)
	}
	done(t)(api.CategorizeAll(t.Context(), []transactions.Categorized{
		{Transactions: refs(t, api, "mystery"), CategoryID: "fun"}, {Transactions: refs(t, api, "whole-4"), CategoryID: "groceries"}}))
	same(t, "both", []string{record(t, f, kernel.Transactions, "mystery").CategoryID, record(t, f, kernel.Transactions, "whole-4").CategoryID}, []string{"fun", "groceries"})
}

// What the drawer lists can be chosen, also for money back that is linked with its purchase as well as marked.
func TestTheDrawerListsWhatCanBeChosen(t *testing.T) {
	f, api := household(t)
	back := spent("marked-back", "Shop", "", day(9), -3_00)
	back.MoneyBack = true
	kerneltest.Seed(t, f, kernel.Transactions, back)
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.RefundLink("mystery", back.ID, day(9)))
	for _, id := range []string{back.ID, "shoes-back", "mystery"} {
		choices := filing(t, api, id, transactions.View{}).Categories
		if len(choices) == 0 {
			t.Errorf("%s: no category is listed", id)
		}
		for _, c := range choices {
			if _, err := api.Categorize(t.Context(), transactions.Categorized{Transactions: refs(t, api, id), CategoryID: c.ID}); err != nil {
				t.Errorf("%s is listed for %s and refused: %v", c.ID, id, err)
			}
		}
	}
}

// A page that is still open offers a rule that another device has added by now.
func TestARuleThatIsThereIsNotAddedAgain(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Rules, rules.Rule{ID: "there", Match: "xj99", SetCategoryID: "fun"})
	done(t)(api.Categorize(t.Context(), transactions.Categorized{Transactions: refs(t, api, "mystery"), CategoryID: "fun", RuleID: "again"}))
	same(t, "the rule, and the category", []any{exists(t, f, kernel.Rules, "again"), record(t, f, kernel.Transactions, "mystery").CategoryID}, []any{false, "fun"})
}

func TestRuleSuggestions(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Rules, rules.Rule{ID: "r", Match: "XJ99", SetCategoryID: "fun"},
		rules.Rule{ID: "c", Conditions: []rules.RuleCondition{{Field: rules.ConditionFieldDescription, Op: rules.ConditionOpContains, Value: "wholefds"}}, SetCategoryID: "groceries"})
	got := filing(t, api, "mystery", transactions.View{})
	same(t, "suggested", *got.Suggested, transactions.Suggestion{CategoryID: "fun", Category: "Fun", Why: transactions.WhyRule, Text: "XJ99", Sure: true})
	same(t, "no second rule", got.CanRule, false)
	details, err := api.Transaction(t.Context(), "whole-1")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "filed by", details.RuleID, "c")
}

func TestAcceptAndSnooze(t *testing.T) {
	f, api := household(t)
	done(t)(api.Accept(t.Context(), refs(t, api, "card-out", "lone")))
	same(t, "looked at", record(t, f, kernel.Transactions, "card-out").Reviewed, true)
	same(t, "accepted", review(t, api, everything).Count, 5) // one is no transfer, and still needs a category
	same(t, "no transfer", review(t, api, transactions.View{Review: transactions.TransfersOnly}).Count, 0)
	done(t)(api.Snooze(t.Context(), refs(t, api, "whole-4")))
	same(t, "put off", review(t, api, everything).Count, 4)
	f.Clock.Set(f.Clock.Now().Add(6 * 24 * time.Hour))
	if r := review(t, api, everything); r.Count != 4 {
		t.Errorf("after six days: %+v", r.Tiers)
	}
	f.Clock.Set(f.Clock.Now().Add(24 * time.Hour))
	same(t, "after seven days", review(t, api, everything).Count, 5)
	refused(t, transactions.ProblemNothingChosen)(api.Accept(t.Context(), nil))
	refused(t, transactions.ProblemNothingChosen)(api.Snooze(t.Context(), nil))

	// Deleting a transaction forgets that it was put off.
	aside := func(id string) bool {
		return strings.Contains(f.Store.Dump()["settingskv"]["cashflux:review-resolutions"], id)
	}
	done(t)(api.Snooze(t.Context(), refs(t, api, "card-out")))
	same(t, "kept", aside("card-out"), true)
	done(t)(api.Remove(t.Context(), refs(t, api, "card-out")))
	same(t, "forgotten", []bool{aside("card-out"), aside("lone")}, []bool{false, true})
}

func TestChange(t *testing.T) {
	f, api := household(t)
	fun, yes, no := "fun", true, false
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "check", AccountID: "checking", Date: day(1), Amount: usd(0), BalanceCheckpointAt: day(1), Desc: "Balance"})
	change := transactions.Change{Transactions: refs(t, api, "mystery", "pay", "out", "split", "shoes-back"), CategoryID: &fun, AddTags: []string{"new", "gifts"},
		MemberIDs: []string{"ana"}, Cleared: &yes, LeftOut: &no}
	preview, err := api.PreviewChange(t.Context(), change)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "preview", []int{preview.Of, preview.Changed, preview.Transfers, preview.Direction, preview.Splits, preview.Matched}, []int{5, 5, 1, 1, 1, 0})
	receipt := done(t)(api.Change(t.Context(), change))
	same(t, "notice", []any{receipt.Notices[0].Code, receipt.Notices[0].Args}, []any{transactions.NoticeSkipped, []any{2}})
	got := record(t, f, kernel.Transactions, "mystery")
	same(t, "changed", []any{got.CategoryID, got.Tags, got.Owners(), got.Cleared}, []any{"fun", []string{"Gifts", "new"}, []string{"ana"}, true})
	same(t, "the other side", []any{record(t, f, kernel.Transactions, "in").Cleared, record(t, f, kernel.Transactions, "in").Owners()}, []any{true, []string{"ana"}})
	same(t, "salary", record(t, f, kernel.Transactions, "pay").CategoryID, "pay")

	food := "food"
	done(t)(api.Change(t.Context(), transactions.Change{Transactions: refs(t, api, "mystery", "check"), CategoryID: &food, MemberIDs: []string{}, LeftOut: &yes}))
	got = record(t, f, kernel.Transactions, "mystery")
	same(t, "emptied", []any{got.CategoryID, len(got.Owners()), got.ExcludeFromReports}, []any{"food", 0, true})
	same(t, "a correction", record(t, f, kernel.Transactions, "check").CategoryID, "")
	gone := "gone"
	refused(t, transactions.ProblemCategory, transactions.ProblemMember)(api.Change(t.Context(), transactions.Change{Transactions: refs(t, api, "mystery"), CategoryID: &gone, MemberIDs: []string{"gone"}}))
	refused(t, transactions.ProblemNothingChosen)(api.Change(t.Context(), transactions.Change{}))

	done(t)(api.SetLeftOut(t.Context(), refs(t, api, "in")[0], true))
	same(t, "both sides left out", []bool{record(t, f, kernel.Transactions, "in").ExcludeFromReports, record(t, f, kernel.Transactions, "out").ExcludeFromReports}, []bool{true, true})
}
