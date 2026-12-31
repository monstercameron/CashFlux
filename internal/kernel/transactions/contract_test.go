// SPDX-License-Identifier: MIT

package transactions_test

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// asked is a query and how it answers. An answer that says whether the member may edit returns that by
// itself, so that the rest can be compared.
type asked struct {
	name string
	// one says that it is about one transaction, which can be gone.
	one bool
	run func(api transactions.API, id string) (answer any, canEdit bool, err error)
}

// queries are all of transactions.API but Refs, which reads nothing except the transactions it is asked for.
func queries(t *testing.T) []asked {
	ctx := t.Context()
	return []asked{
		{"Page", false, func(api transactions.API, _ string) (any, bool, error) {
			out, err := api.Page(ctx, transactions.View{})
			can := out.CanEdit
			out.CanEdit = false
			return out, can, err
		}},
		{"Review", false, func(api transactions.API, _ string) (any, bool, error) {
			out, err := api.Review(ctx, everything)
			can := out.CanEdit
			out.CanEdit = false
			return out, can, err
		}},
		{"Calendar", false, func(api transactions.API, _ string) (any, bool, error) {
			out, err := api.Calendar(ctx, transactions.View{Days: []time.Time{day(5)}})
			return out, false, err
		}},
		{"Export", false, func(api transactions.API, _ string) (any, bool, error) {
			out, err := api.Export(ctx, everything, nil)
			return out, false, err
		}},
		{"Read", false, func(api transactions.API, _ string) (any, bool, error) {
			out, err := api.Read(ctx, "42 Kiosk yesterday")
			return out, false, err
		}},
		{"Form for a new one", false, func(api transactions.API, _ string) (any, bool, error) {
			out, err := api.Form(ctx, "", transactions.Seed{AccountID: "checking"})
			return out, false, err
		}},
		{"PreviewChange", false, func(api transactions.API, id string) (any, bool, error) {
			fun := "fun"
			out, err := api.PreviewChange(ctx, transactions.Change{Transactions: []transactions.Ref{{ID: id}}, CategoryID: &fun})
			return out, false, err
		}},
		{"Templates", false, func(api transactions.API, _ string) (any, bool, error) {
			out, err := api.Templates(ctx)
			return out, false, err
		}},
		{"SavedAnswers", false, func(api transactions.API, _ string) (any, bool, error) {
			out, err := api.SavedAnswers(ctx, []string{"v"}, "")
			return out, false, err
		}},
		{"Transaction", true, func(api transactions.API, id string) (any, bool, error) {
			out, err := api.Transaction(ctx, id)
			can := out.CanEdit
			out.CanEdit = false
			return out, can, err
		}},
		{"Form", true, func(api transactions.API, id string) (any, bool, error) {
			out, err := api.Form(ctx, id, transactions.Seed{})
			return out, false, err
		}},
		{"Filing", true, func(api transactions.API, id string) (any, bool, error) {
			out, err := api.Filing(ctx, id, everything)
			can := out.CanEdit
			out.CanEdit = false
			return out, can, err
		}},
		{"SplitForm", true, func(api transactions.API, id string) (any, bool, error) {
			out, err := api.SplitForm(ctx, id)
			can := out.CanEdit
			out.CanEdit = false
			return out, can, err
		}},
		{"CheckSplit", true, func(api transactions.API, id string) (any, bool, error) {
			out, err := api.CheckSplit(ctx, transactions.Split{Ref: transactions.Ref{ID: id}, Lines: []transactions.SplitLine{{ID: "a", CategoryID: "fun"}}})
			return out, false, err
		}},
		{"Counterparts", true, func(api transactions.API, id string) (any, bool, error) {
			out, err := api.Counterparts(ctx, id)
			can := out.CanEdit
			out.CanEdit = false
			return out, can, err
		}},
		{"LinkOffer", true, func(api transactions.API, id string) (any, bool, error) {
			out, err := api.LinkOffer(ctx, id, "")
			return out, false, err
		}},
	}
}

// saysCanEdit are the queries whose answer has CanEdit.
var saysCanEdit = map[string]bool{"Page": true, "Review": true, "Transaction": true, "Filing": true, "SplitForm": true, "Counterparts": true}

// Whoever may only look sees what the owner sees, and is told that nothing can be changed.
func TestAViewerSeesTheSame(t *testing.T) {
	f, api := household(t)
	done(t)(api.SaveView(t.Context(), "v", "Fun", transactions.View{CategoryIDs: []string{"fun"}}))
	done(t)(api.SaveTemplate(t.Context(), "t", "pay"))
	before := f.Store.Dump()
	for _, q := range queries(t) {
		t.Run(q.name, func(t *testing.T) {
			f.Identity.Become(domain.RoleOwner)
			want, can, err := q.run(api, "mystery")
			if err != nil || can != saysCanEdit[q.name] {
				t.Fatalf("the owner: may edit %v, %v", can, err)
			}
			f.Identity.Become(domain.RoleViewer)
			got, can, err := q.run(api, "mystery")
			if err != nil || can {
				t.Fatalf("a viewer: may edit %v, %v", can, err)
			}
			same(t, "what a viewer sees", got, want)
		})
	}
	f.Identity.Become(domain.RoleViewer)
	same(t, "a viewer finds", len(refs(t, api, "mystery", "out")), 2)
	same(t, "asking changes nothing", f.Store.Dump(), before)
}

// No query makes something up when a record it counts with cannot be read.
func TestEveryQuerySaysWhatIsDamaged(t *testing.T) {
	for _, table := range []string{"transactions", "accounts", "categories", "members"} {
		f, api := household(t)
		f.Unreadable("a damaged record has to be an error")
		done(t)(api.SaveView(t.Context(), "v", "Fun", transactions.View{}))
		f.Store.Write(t, table, "damaged", 7)
		for _, q := range queries(t) {
			if _, _, err := q.run(api, "mystery"); err == nil {
				t.Errorf("%s says nothing about a damaged record in %s", q.name, table)
			}
		}
	}
}

// change is a command on a transaction as somebody saw it.
type change struct {
	name string
	run  func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error)
}

func changes(t *testing.T) []change {
	ctx, fun, yes := t.Context(), "fun", true
	return []change{
		{"Edit", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.Edit(ctx, transactions.Edit{Stamp: ref.Stamp, Draft: transactions.Draft{ID: ref.ID, Amount: size(1), Payee: "x", CategoryID: "fun", AccountID: "checking", Day: day(1)}})
		}},
		{"Remove", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.Remove(ctx, []transactions.Ref{ref})
		}},
		{"Categorize", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.Categorize(ctx, transactions.Categorized{Transactions: []transactions.Ref{ref}, CategoryID: "fun"})
		}},
		{"CategorizeAll", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.CategorizeAll(ctx, []transactions.Categorized{{Transactions: []transactions.Ref{ref}, CategoryID: "fun"}})
		}},
		{"Accept", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.Accept(ctx, []transactions.Ref{ref})
		}},
		{"Unfile", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.Unfile(ctx, []transactions.Ref{ref})
		}},
		{"Snooze", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.Snooze(ctx, []transactions.Ref{ref})
		}},
		{"Split", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.Split(ctx, transactions.Split{Ref: ref})
		}},
		{"MakeTransfer", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.MakeTransfer(ctx, transactions.Pairing{Transaction: ref, NewID: "new", AccountID: "savings"})
		}},
		{"MakeTransfers", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.MakeTransfers(ctx, []transactions.Pairing{{Transaction: ref, NewID: "new", AccountID: "savings"}})
		}},
		{"EndTransfer", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.EndTransfer(ctx, ref)
		}},
		{"Link", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.Link(ctx, transactions.Link{Transaction: ref, Kind: transactions.LinkDebt, RecordID: "card"})
		}},
		{"Unlink", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.Unlink(ctx, transactions.Link{Transaction: ref, Kind: transactions.LinkDebt, RecordID: "card"})
		}},
		{"Group", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.Group(ctx, "g", []transactions.Ref{ref, ref})
		}},
		{"Change", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.Change(ctx, transactions.Change{Transactions: []transactions.Ref{ref}, CategoryID: &fun, Cleared: &yes})
		}},
		{"SetLeftOut", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.SetLeftOut(ctx, ref, true)
		}},
		{"SetMoneyBack", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.SetMoneyBack(ctx, ref, true)
		}},
		{"SetAdjustment", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.SetAdjustment(ctx, ref, true)
		}},
	}
}

// byID are the commands on something that is named by its id alone.
func byID(t *testing.T) []change {
	ctx := t.Context()
	return []change{
		{"AttachReceipt", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.AttachReceipt(ctx, ref.ID, transactions.Receipt{FileID: "file"})
		}},
		{"TakeOffReceipt", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.TakeOffReceipt(ctx, ref.ID, "file")
		}},
		{"SaveTemplate", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.SaveTemplate(ctx, "t", ref.ID)
		}},
		{"RemoveTemplate", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.RemoveTemplate(ctx, ref.ID)
		}},
		{"ForgetView", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.ForgetView(ctx, ref.ID)
		}},
		{"RemoveLimit", func(api transactions.API, ref transactions.Ref) (kernel.Receipt, error) {
			return api.RemoveLimit(ctx, ref.ID)
		}},
	}
}

// A command on what somebody else changed or deleted meanwhile is refused and changes nothing.
func TestCommandsOnWhatIsNotThereAnyMore(t *testing.T) {
	f, api := household(t)
	before := f.Store.Dump()
	for _, c := range changes(t) {
		if _, err := c.run(api, transactions.Ref{ID: "mystery", Stamp: "stale"}); !errors.Is(err, kernel.ErrConflict) {
			t.Errorf("%s on a changed one: %v", c.name, err)
		}
	}
	for _, c := range append(changes(t), byID(t)...) {
		if _, err := c.run(api, transactions.Ref{ID: "gone", Stamp: "stale"}); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s on one that is gone: %v", c.name, err)
		}
	}
	same(t, "nothing saved", f.Store.Dump(), before)
}

func TestAnEmptyHousehold(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions = transactions.Reactions() })
	api, ctx, before := transactions.New(f.Kernel), t.Context(), f.Store.Dump()

	for _, q := range queries(t) {
		if _, _, err := q.run(api, "gone"); q.one != errors.Is(err, kernel.ErrNotFound) || !q.one && err != nil {
			t.Errorf("%s: %v", q.name, err)
		}
	}
	p := page(t, api, transactions.View{})
	same(t, "page", []any{p.Empty, p.CanEdit, p.Currency, p.Count, len(p.Groups), len(p.Concerns), len(p.Views), p.Answer.Case},
		[]any{true, true, "USD", 0, 0, 0, 0, transactions.NothingListed})
	same(t, "review", review(t, api, everything).Count, 0)
	blank := form(t, api, "")
	same(t, "form", []any{len(blank.Accounts), len(blank.Payees), blank.HasTemplates}, []any{0, 0, false})

	refused(t, transactions.ProblemAccount)(api.Add(ctx, transactions.Draft{ID: "new", Amount: size(1), Payee: "x", AccountID: "gone", Day: day(1)}))
	refused(t, transactions.ProblemAccount)(api.AddLine(ctx, "new", "3 Kiosk", false))
	refused(t, transactions.ProblemNoAmount)(api.AddLine(ctx, "new", "Kiosk", false))
	for _, c := range append(changes(t), byID(t)...) {
		if _, err := c.run(api, transactions.Ref{ID: "gone", Stamp: "stale"}); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	same(t, "nothing saved", f.Store.Dump(), before)

	saved := done(t)(api.SaveView(ctx, "v", "All", transactions.View{}))
	if _, err := f.Undo(ctx, saved); err != nil {
		t.Fatal(err)
	}
	same(t, "a view, undone", f.Store.Dump(), before)
}

// These need something to be there first, which TestEveryCommand does not have.
func TestEveryOtherCommand(t *testing.T) {
	ids := map[string]string{"AttachReceipt": "whole-1", "TakeOffReceipt": "shoes", "RemoveTemplate": "t", "ForgetView": "v", "RemoveLimit": "limit"}
	var commands []change
	for _, c := range byID(t) {
		if ids[c.name] != "" {
			commands = append(commands, c)
		}
	}
	commands = append(commands, change{"CategorizeAll", func(api transactions.API, _ transactions.Ref) (kernel.Receipt, error) {
		return api.CategorizeAll(t.Context(), []transactions.Categorized{
			{Transactions: refs(t, api, "mystery"), CategoryID: "fun", RuleID: "r"}, {Transactions: refs(t, api, "whole-4", "split"), CategoryID: "food"}})
	}})
	same(t, "commands", len(commands), len(ids)+1)
	for _, c := range commands {
		t.Run(c.name, func(t *testing.T) {
			f, api := household(t)
			kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{ID: "file", Name: "receipt.png", Kind: "image", MIME: "image/png"})
			f.Store.Write(t, "settingskv", "cashflux:saved-txn-views", "{"+
				`"limit":`+quote(`{"id":"limit","name":"limit","criteria":{"text":"whole"},"threshold":10000}`)+"}")
			done(t)(api.AttachReceipt(t.Context(), "shoes", transactions.Receipt{FileID: "file"}))
			done(t)(api.SaveTemplate(t.Context(), "t", "pay"))
			done(t)(api.SaveView(t.Context(), "v", "Fun", transactions.View{CategoryIDs: []string{"fun"}}))
			ref, before := transactions.Ref{ID: ids[c.name]}, f.Store.Dump()

			f.Identity.Become(domain.RoleViewer)
			if _, err := c.run(api, ref); !errors.Is(err, kernel.ErrForbidden) {
				t.Errorf("a viewer: %v", err)
			}
			f.Identity.Become(domain.RoleOwner)
			broken := errors.New("the disk is full")
			f.Store.FailCommits(broken)
			if _, err := c.run(api, ref); !errors.Is(err, broken) {
				t.Errorf("a failed save: %v", err)
			}
			f.Store.FailCommits(nil)
			same(t, "nothing saved", f.Store.Dump(), before)
			receipt := done(t)(c.run(api, ref))
			if !receipt.Changed() {
				t.Fatal("changed nothing")
			}
			if _, err := f.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			same(t, "undone", f.Store.Dump(), before)
		})
	}
}

// A saved list that nobody can read stays as it is until somebody changes that very list.
func TestDamagedListsStayUntilTheyAreChanged(t *testing.T) {
	f, api := household(t)
	f.Store.Write(t, "settingskv", "cashflux:saved-txn-views", "{")
	f.Store.Write(t, "settingskv", "cashflux:review-resolutions", "{")
	f.Store.Write(t, "appkv", "cashflux:txntemplates", "{")
	before, ctx := f.Store.Dump(), t.Context()
	waits := refs(t, api, "mystery")
	if saved, err := api.Templates(ctx); err != nil || len(saved) != 0 {
		t.Errorf("templates: %+v, %v", saved, err)
	}
	for name, err := range map[string]error{
		"ForgetView": second(api.ForgetView(ctx, "v")), "RemoveLimit": second(api.RemoveLimit(ctx, "v")), "RemoveTemplate": second(api.RemoveTemplate(ctx, "t")),
	} {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	same(t, "nothing saved", f.Store.Dump(), before)
	lists := func() (out []any) {
		now := f.Store.Dump()
		return append(out, now["settingskv"]["cashflux:saved-txn-views"], now["settingskv"]["cashflux:review-resolutions"], now["appkv"]["cashflux:txntemplates"])
	}
	was := lists()
	done(t)(api.Categorize(ctx, transactions.Categorized{Transactions: waits, CategoryID: "fun"}))
	same(t, "the lists after filing a payment", lists(), was)
	for name, change := range map[string]func() (kernel.Receipt, error){
		"SaveView":     func() (kernel.Receipt, error) { return api.SaveView(ctx, "v", "View", transactions.View{}) },
		"SaveTemplate": func() (kernel.Receipt, error) { return api.SaveTemplate(ctx, "t", "pay") },
	} {
		receipt := done(t)(change())
		if !receipt.Changed() {
			t.Errorf("%s saved nothing", name)
		}
		if _, err := f.Undo(ctx, receipt); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		same(t, name+" undone", lists(), was)
	}
}
