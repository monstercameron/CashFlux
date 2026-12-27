// SPDX-License-Identifier: MIT

package artifacts

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/fileuse"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestFileUsesCacheDepsInvalidationAndVisibility(t *testing.T) {
	files := &kerneltest.Files{}
	f := kerneltest.New(t, kerneltest.WithFiles(files))
	now := time.Date(2026, time.March, 18, 12, 0, 0, 0, time.UTC)
	today := time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)
	f.Clock.Set(now)

	if err := files.Put(t.Context(), kernel.FileContents{ID: "f-1", MIME: "image/png", Data: []byte("png")}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Members,
		domain.Member{ID: "member-owner", Name: "Ann", Role: domain.RoleOwner},
		domain.Member{ID: "member-viewer", Name: "Ben", Role: domain.RoleViewer},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk-owner", Name: "Ann Checking", OwnerID: "member-owner", Currency: "USD"},
		domain.Account{ID: "chk-viewer", Name: "Ben Checking", OwnerID: "member-viewer", Currency: "EUR", Archived: true},
	)
	kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{
		ID: "f-1", Name: "shop-aov.png", File: "shop-aov.png", MIME: "image/png", Size: 3, CreatedAt: today,
	})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{
			ID: "t-1", AccountID: "chk-owner", Date: today, Payee: "Market",
			Amount: money.New(-1420, "USD"), Attachments: []domain.AttachmentRef{{ArtifactID: "f-1"}},
		},
		domain.Transaction{
			ID: "t-2", AccountID: "chk-viewer", Date: today.AddDate(0, 0, -1), Payee: "Cafe",
			Amount: money.New(-850, "EUR"), Attachments: []domain.AttachmentRef{{ArtifactID: "f-1"}},
		},
	)

	first, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) (map[string][]fileuse.Use, error) {
		return cachedFileUses(r, now)
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps miss: %v", err)
	}
	if len(calls) != 1 || calls[0].Name != "artifacts.fileUses" || calls[0].Hit || len(calls[0].Missing) != 0 {
		t.Fatalf("unexpected miss calls: %+v", calls)
	}
	if len(first["f-1"]) != 2 {
		t.Fatalf("uses = %d, want 2: %+v", len(first["f-1"]), first["f-1"])
	}

	// Warm hit returns an equal, detached copy.
	second, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) (map[string][]fileuse.Use, error) {
		return cachedFileUses(r, now)
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps hit: %v", err)
	}
	if len(calls) != 1 || !calls[0].Hit {
		t.Fatalf("expected cache hit, got %+v", calls)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("cached fileUses differs from fresh build")
	}
	second["f-1"][0].Amount.Amount = -999999
	api := New(f.Kernel)
	file, err := api.File(t.Context(), "f-1")
	if err != nil {
		t.Fatal(err)
	}
	if file.Uses[0].Amount.Amount == -999999 {
		t.Fatalf("mutating returned fileUses altered cached copy")
	}

	// Changing a transaction attachment invalidates the cache, and Undo restores it.
	// Owner sees only their own account's use (1 visible, 1 hidden).
	receipt, err := api.Detach(t.Context(), "f-1", Target{Kind: ForTransaction, RecordID: "t-1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.File(t.Context(), "f-1"); err == nil {
		t.Fatalf("expected owner to not see file used only by another member after detach")
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	afterUndo, err := api.File(t.Context(), "f-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(afterUndo.Uses) != 1 || afterUndo.HiddenUses != 1 {
		t.Fatalf("uses after undo = %d hidden=%d, want 1 and 1", len(afterUndo.Uses), afterUndo.HiddenUses)
	}

	// Member change respects per-member visibility without cross-member leakage.
	f.Identity.Become(domain.RoleViewer)
	viewerFile, err := api.File(t.Context(), "f-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(viewerFile.Uses) != 1 || viewerFile.Uses[0].RecordID != "t-2" || viewerFile.HiddenUses != 1 {
		t.Fatalf("viewer file uses=%+v hidden=%d, want t-2 and 1 hidden", viewerFile.Uses, viewerFile.HiddenUses)
	}

	// Advancing clock misses the prior day's cache entry cleanly.
	f.Clock.Set(now.AddDate(0, 0, 1))
	nextDay, err := api.File(t.Context(), "f-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(nextDay.Uses) != 1 || nextDay.HiddenUses != 1 {
		t.Fatalf("next day viewer uses=%d hidden=%d, want 1 and 1", len(nextDay.Uses), nextDay.HiddenUses)
	}
}

func TestFileUsesCacheDistinguishesSameDayOffsetChanges(t *testing.T) {
	f := kerneltest.New(t)
	// Both zones have Location().String() == "" while UTC offsets differ by 10 hours on the same day.
	anonWest := time.FixedZone("", -5*3600)
	anonEast := time.FixedZone("", +5*3600)
	attachedAt := time.Date(2026, time.March, 1, 23, 0, 0, 0, time.UTC)

	kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{
		ID: "art-1", Name: "Receipt", Kind: "receipt", CreatedAt: attachedAt,
	})
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		DocRefs: []domain.AccountDocRef{{ArtifactID: "art-1", AttachedAt: attachedAt}},
	})

	api := New(f.Kernel)
	f.Clock.Set(time.Date(2026, time.March, 3, 12, 0, 0, 0, anonWest))
	west, err := api.File(t.Context(), "art-1")
	if err != nil {
		t.Fatal(err)
	}
	wantWest := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	if len(west.Uses) != 1 || !west.Uses[0].Day.Equal(wantWest) {
		t.Fatalf("west Uses = %+v, want Day=%v", west.Uses, wantWest)
	}

	// Switch to anonEast on the same calendar day 2026-03-03 (Location().String() is still "").
	f.Clock.Set(time.Date(2026, time.March, 3, 12, 0, 0, 0, anonEast))
	east, err := api.File(t.Context(), "art-1")
	if err != nil {
		t.Fatal(err)
	}
	wantEast := time.Date(2026, time.March, 2, 0, 0, 0, 0, time.UTC)
	if len(east.Uses) != 1 || !east.Uses[0].Day.Equal(wantEast) {
		t.Fatalf("east Uses = %+v, want Day=%v (west was %v)", east.Uses, wantEast, west.Uses[0].Day)
	}
}
