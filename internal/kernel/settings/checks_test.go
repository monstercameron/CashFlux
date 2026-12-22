// SPDX-License-Identifier: MIT

package settings_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

var missingFile = settings.Finding{ID: "file:lease", Kind: settings.FindingNoFile, Name: "Lease", Count: 1, Href: "/artifacts"}

func (h *host) Safety(context.Context) (settings.Safety, error) {
	return settings.Safety{Household: "Home", Sample: true}, h.err("safety")
}

func (h *host) Checks(context.Context) ([]settings.Finding, error) {
	return []settings.Finding{missingFile}, h.err("checks")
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
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "dollars", Date: today, Payee: " Corner shop ", CategoryID: "old", Amount: usd(-500), MemberID: "sam"},
		domain.Transaction{ID: "t2", AccountID: "dollars", Date: today, Desc: "Bakery", CategoryID: "old", Amount: usd(-300), MemberIDs: []string{"sam", "kim"}},
		domain.Transaction{ID: "t3", AccountID: "closed", Date: today, Desc: "Cinema", Amount: usd(-900), MemberID: domain.GroupOwnerID,
			Splits: []domain.CategorySplit{{CategoryID: "food", Amount: usd(-400)}, {CategoryID: "old", Amount: usd(-500)}}},
		domain.Transaction{ID: "t4", AccountID: "dollars", TransferAccountID: "euros", Date: today, Desc: "To savings", Amount: usd(-2500)})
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
		{settings.FindingNoCategory, "old", "Corner shop", 3, "/transactions"},
		{settings.FindingNoMember, "kim", "Bakery", 2, "/transactions"},
		{settings.FindingNoAccount, "closed", "Cinema", 1, "/transactions"},
		{settings.FindingHalf, "t4", "To savings", 1, "/transactions"},
		{settings.FindingEmptyBudget, "empty", "Hobbies", 1, "/budgets"},
		{settings.FindingUnnamed, "nameless", "", 1, "/accounts"},
		{settings.FindingUnnamed, "goal", "", 1, "/goals"},
		{settings.FindingUnnamed, "blank", "", 1, "/categories"},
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
