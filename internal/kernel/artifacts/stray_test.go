// SPDX-License-Identifier: MIT

package artifacts_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// leftovers is a device with contents of every origin. Only old, page and torn belong to nothing.
func leftovers(t *testing.T) (*kerneltest.Fixture, *kerneltest.Files, artifacts.API) {
	f, files, api := start(t)
	household(t, f)
	add(t, api, "kept", "lease.pdf", "application/pdf", pdfText)
	add(t, api, "removed", "receipt.png", "image/png", pngText)
	if _, err := api.Remove(t.Context(), []string{"removed"}); err != nil {
		t.Fatal(err)
	}
	files.KeepEarlier("copied", "text/plain", []byte("in another workspace"))
	files.NameElsewhere("copied", true)
	// A payment names contents whose own record is gone.
	files.KeepEarlier("attached", "application/pdf", []byte(pdfText))
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "paid", AccountID: "ours", Amount: money.New(-500, "USD"), Attachments: []domain.AttachmentRef{{ArtifactID: "attached"}}})
	files.KeepEarlier("old", "image/png", []byte(pngText+pngText))
	files.KeepEarlier("page", "text/html", []byte("<script>1</script>"))
	files.KeepEarlier("torn", "application/pdf", []byte("x"))
	files.Damage(t, "torn")
	return f, files, api
}

func TestStray(t *testing.T) {
	_, files, api := leftovers(t)
	stray, err := api.Stray(t.Context())
	want := []artifacts.Stray{
		{ID: "old", Kind: artifacts.Picture, State: artifacts.Here, Bytes: int64(2 * len(pngText))},
		{ID: "page", Kind: artifacts.Other, State: artifacts.Here, Bytes: 18},
		{ID: "torn", State: artifacts.Damaged, Bytes: 1},
	}
	if err != nil || !slices.Equal(stray, want) {
		t.Fatalf("got %+v, %v", stray, err)
	}

	got, err := api.StrayContents(t.Context(), "old")
	if err != nil || got.Name != "cashflux-old.png" || got.MIME != "image/png" || string(got.Data) != pngText+pngText {
		t.Errorf("got %+v, %v", got, err)
	}
	if got, err = api.StrayContents(t.Context(), "page"); err != nil || got.MIME != "application/octet-stream" {
		t.Errorf("a type that a browser runs: got %q, %v", got.MIME, err)
	}
	_, err = api.StrayContents(t.Context(), "torn")
	wantProblem(t, err, artifacts.ProblemStrayDamaged)
	for _, id := range []string{"kept", "removed", "copied", "attached", "nowhere"} {
		if _, err := api.StrayContents(t.Context(), id); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s belongs to something: got %v", id, err)
		}
	}

	if err := api.DropStray(t.Context(), stray); err != nil {
		t.Fatal(err)
	}
	if got := files.IDs(); !slices.Equal(got, []string{"attached", "copied", "kept", "removed"}) {
		t.Errorf("left: %v", got)
	}
	if stray, err := api.Stray(t.Context()); err != nil || len(stray) != 0 {
		t.Errorf("got %+v, %v", stray, err)
	}
}

// Nothing goes without a person who may, or while it cannot be told what is still needed.
func TestStrayIsRefused(t *testing.T) {
	f, files, api := leftovers(t)
	stray, err := api.Stray(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	before := files.IDs()
	calls := map[string]func() error{
		"list": func() error { _, err := api.Stray(t.Context()); return err },
		"read": func() error { _, err := api.StrayContents(t.Context(), "old"); return err },
		"drop": func() error { return api.DropStray(t.Context(), stray) },
	}
	f.Identity.Become(domain.RoleViewer)
	for name, call := range calls {
		if err := call(); !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("a viewer, %s: got %v", name, err)
		}
	}
	f.Identity.Become(domain.RoleOwner)
	files.Fail("NamedElsewhere", errors.New("a copy cannot be read"))
	for name, call := range calls {
		t.Run(name, func(t *testing.T) { wantProblem(t, call(), artifacts.ProblemUnsure) })
	}
	files.Fail("NamedElsewhere", nil)
	files.OpenOther(true)
	if err := calls["drop"](); !errors.Is(err, kernel.ErrOpenElsewhere) {
		t.Errorf("another window: got %v", err)
	}
	files.OpenOther(false)
	files.NameElsewhere("old", true)
	if err := calls["drop"](); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("one is named again: got %v", err)
	}
	if got := files.IDs(); !slices.Equal(got, before) {
		t.Errorf("left: %v, want %v", got, before)
	}
	without := artifacts.New(kerneltest.New(t).Kernel)
	if _, err := without.Stray(t.Context()); !errors.Is(err, kernel.ErrNoFiles) {
		t.Errorf("without a store: got %v", err)
	}
}
