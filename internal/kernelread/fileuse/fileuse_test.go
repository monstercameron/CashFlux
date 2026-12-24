// SPDX-License-Identifier: MIT

package fileuse_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/fileuse"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/tiles"
	"github.com/monstercameron/CashFlux/internal/widgetspec"
)

func day(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

func uses(t *testing.T, f *kerneltest.Fixture) map[string][]fileuse.Use {
	t.Helper()
	out, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (map[string][]fileuse.Use, error) {
		return fileuse.Of(r, kerneltest.Now)
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func picture(t *testing.T, id, title, fileID string) domain.Placement {
	t.Helper()
	record, err := tiles.Tile{ID: id, Title: title, Kind: tiles.Picture, Width: tiles.Half, File: tiles.File{ID: fileID}}.Record()
	if err != nil {
		t.Fatal(err)
	}
	return record
}

// TestEveryUseCounts fails when a place that names a file is forgotten, which would let the file be
// deleted while something shows it.
func TestEveryUseCounts(t *testing.T) {
	f := kerneltest.New(t)
	at := time.Date(2026, time.March, 10, 23, 0, 0, 0, kerneltest.Now.Location())
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "bank", Name: "Checking", Currency: "USD", OwnerID: "ann", DocRefs: []domain.AccountDocRef{
		{ArtifactID: "f", AttachedAt: at, ExpiresAt: day(time.May, 1)}, {ArtifactID: "f"}, {},
	}})
	attached := []domain.AttachmentRef{{ArtifactID: "f"}, {ArtifactID: "f"}}
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "old", AccountID: "bank", Date: day(time.March, 1), Desc: "Market", Amount: money.New(-500, "USD"), Attachments: attached},
		domain.Transaction{ID: "new", AccountID: "bank", Date: day(time.March, 2), Payee: "Baker", Desc: "x", Amount: money.New(-700, "USD"), Attachments: attached})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", OwnerID: "bob", GoalImageArtifactID: "f", TargetAmount: money.New(100, "USD"), CurrentAmount: money.New(0, "USD")})
	kerneltest.Seed(t, f, kernel.Placements, picture(t, "us:a", "On a page", "f"), picture(t, "us:b", "On no page", "f"))
	kerneltest.Seed(t, f, kernel.CustomPages, domain.CustomPage{ID: "shop", Name: "Shop", Slug: "shop-1", Layout: []dashlayout.Item{{ID: "us:a", ColSpan: 2}}, Widgets: []domain.PageWidget{
		{ID: "w", Type: widgetspec.TypeImage, Binding: domain.WidgetBinding{ArtifactID: "g"}},
		{ID: "x", Type: "component", Binding: domain.WidgetBinding{ArtifactID: "h"}},
	}})
	f.Store.Write(t, "appkv", "cashflux:import:may", fmt.Sprintf(`{"id":"may","account":"bank","fileId":"f","begun":%q,"added":%q}`, day(time.March, 1).Format(time.RFC3339), at.Format(time.RFC3339)))
	f.Store.Write(t, "appkv", "cashflux:import-draft:may", `{"head":{"id":"may","fileId":"other"}}`)
	f.Store.Write(t, "appkv", "cashflux:import-draft:june", `{"head":{"id":"june","fileId":"g","begun":"2026-03-04T00:00:00Z"}}`)
	all := uses(t, f)
	var got []string
	for _, u := range all["f"] {
		amount := ""
		if u.Amount != nil {
			amount = fmt.Sprint(u.Amount.Amount)
		}
		got = append(got, fmt.Sprintf("%s %s %q %s %s %s %s", u.Kind, u.RecordID, u.OwnerID, u.Name, u.Slug+u.Account, amount, u.Day.Format("01-02")+"/"+u.Until.Format("01-02")))
	}
	want := []string{
		`transaction new "ann" Baker Checking -700 03-02/01-01`,
		`transaction old "ann" Market Checking -500 03-01/01-01`,
		`account bank "ann" Checking   03-10/05-01`,
		`goal trip "bob" Trip   01-01/01-01`,
		`page shop "" Shop shop-1  01-01/01-01`,
		`tile us:b "" On no page   01-01/01-01`,
		`import may "ann"    03-10/01-01`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	kinds := func(fileID string) (out []fileuse.Kind) {
		for _, u := range all[fileID] {
			out = append(out, u.Kind)
		}
		return out
	}
	if got := kinds("g"); !slices.Equal(got, []fileuse.Kind{fileuse.Page, fileuse.Import}) {
		t.Errorf("an old picture and an open import: %v", got)
	}
	if got := kinds("h"); !slices.Equal(got, []fileuse.Kind{fileuse.Page}) {
		t.Errorf("a widget that no tile can say: %v", got)
	}
	if len(all["other"]) != 0 || len(all[""]) != 0 {
		t.Errorf("a draft counts beside its import, or a file without an id: %v", all)
	}
}

// An import that cannot be read must stop whoever wants to delete files.
func TestAnUnreadableUseIsAnError(t *testing.T) {
	f := kerneltest.New(t)
	f.Store.Write(t, "appkv", "cashflux:import:may", `{`)
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (map[string][]fileuse.Use, error) {
		return fileuse.Of(r, kerneltest.Now)
	}); err == nil {
		t.Error("no error")
	}
}

func TestSeenBy(t *testing.T) {
	for _, c := range []struct {
		owner, member string
		want          bool
	}{{"ann", "ann", true}, {"ann", "bob", false}, {"ann", "", true}, {"", "bob", true}, {domain.GroupOwnerID, "bob", true}} {
		if got := (fileuse.Use{OwnerID: c.owner}).SeenBy(c.member); got != c.want {
			t.Errorf("what belongs to %q is shown to %q: %v", c.owner, c.member, got)
		}
	}
}

func TestOfFileMatchesOf(t *testing.T) {
	f := kerneltest.New(t)
	at := time.Date(2026, time.March, 10, 23, 0, 0, 0, kerneltest.Now.Location())
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "bank", Name: "Checking", Currency: "USD", OwnerID: "ann", DocRefs: []domain.AccountDocRef{{ArtifactID: "f", AttachedAt: at}}},
		domain.Account{ID: "arch", Name: "Old", Currency: "USD", Archived: true, OwnerID: "bob", DocRefs: []domain.AccountDocRef{{ArtifactID: "g"}}},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "noatt", AccountID: "bank", Date: day(time.March, 1), Amount: money.New(-100, "USD")},
		domain.Transaction{ID: "att", AccountID: "bank", Date: day(time.March, 2), Payee: "Shop", Amount: money.New(-200, "USD"), Attachments: []domain.AttachmentRef{{ArtifactID: "f"}, {ArtifactID: "g"}}},
	)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "goal1", Name: "Trip", GoalImageArtifactID: "f", TargetAmount: money.New(100, "USD")})
	all := uses(t, f)
	for _, id := range []string{"", "f", "g", "missing"} {
		got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]fileuse.Use, error) {
			return fileuse.OfFile(r, kerneltest.Now, id)
		})
		if err != nil {
			t.Fatalf("%q: %v", id, err)
		}
		if !slices.EqualFunc(got, all[id], func(a, b fileuse.Use) bool {
			return a.Kind == b.Kind && a.RecordID == b.RecordID && a.OwnerID == b.OwnerID && a.Name == b.Name && a.Account == b.Account &&
				(a.Amount == nil) == (b.Amount == nil) && (a.Amount == nil || *a.Amount == *b.Amount) && a.Day.Equal(b.Day) && a.Until.Equal(b.Until)
		}) {
			t.Errorf("OfFile(%q) = %+v, want %+v", id, got, all[id])
		}
	}
}
