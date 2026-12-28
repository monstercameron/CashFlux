// SPDX-License-Identifier: MIT

package categories_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
)

type fakeWorker struct {
	terms aidesk.Terms
	reply aidesk.Reply
	err   error
	got   []aidesk.Job
}

func (w *fakeWorker) Terms(context.Context, aidesk.Job) (aidesk.Terms, error) {
	return w.terms, nil
}

func (w *fakeWorker) Send(_ context.Context, job aidesk.Job) (aidesk.Reply, error) {
	w.got = append(w.got, job)
	return w.reply, w.err
}

func householdWithDesk(t *testing.T, worker aidesk.Worker) (*kerneltest.Fixture, categories.API) {
	t.Helper()
	f, _ := household(t)
	return f, categories.NewWithDesk(f.Kernel, aidesk.New(f.Kernel, worker))
}

func TestIconsInPageDetailsAndForm(t *testing.T) {
	f, api := empty(t)
	chosen := domain.Category{ID: "pets", Name: "Miscellaneous", Kind: domain.KindExpense, Icon: "pets"}
	child := domain.Category{ID: "sub", Name: "Zorblax", Kind: domain.KindExpense, ParentID: "pets"}
	unknown := domain.Category{ID: "unk", Name: "Groceries", Kind: domain.KindExpense, Icon: "no-such-glyph"}
	incomeCat := domain.Category{ID: "inc", Name: "Zorblax", Kind: domain.KindIncome}
	kerneltest.Seed(t, f, kernel.Categories, chosen, child, unknown, incomeCat)

	p := page(t, api, "")
	if got := find(t, p, "pets"); got.Icon != "pets" || !got.IconChosen {
		t.Errorf("pets: got (%q, %v), want (pets, true)", got.Icon, got.IconChosen)
	}
	if got := find(t, p, "sub"); got.Icon != "pets" || got.IconChosen {
		t.Errorf("sub: got (%q, %v), want (pets, false)", got.Icon, got.IconChosen)
	}
	if got := find(t, p, "unk"); got.Icon != "groceries" || got.IconChosen {
		t.Errorf("unk: got (%q, %v), want (groceries, false)", got.Icon, got.IconChosen)
	}
	if got := find(t, p, "inc"); got.Icon != "other-income" || got.IconChosen {
		t.Errorf("inc: got (%q, %v), want (other-income, false)", got.Icon, got.IconChosen)
	}
	if d := details(t, api, "pets"); d.Icon != "pets" || !d.IconChosen {
		t.Errorf("details pets: got (%q, %v)", d.Icon, d.IconChosen)
	}
	form := must[categories.Form](t)(api.Form(t.Context(), "unk", ""))
	if form.Draft.Icon != "" {
		t.Errorf("unknown stored icon in form = %q, want empty", form.Draft.Icon)
	}
	if len(form.Glyphs) < 40 {
		t.Errorf("form.Glyphs has %d entries, want >= 40", len(form.Glyphs))
	}
}

func TestEditIconAndRefuseUnknown(t *testing.T) {
	f, api := household(t)
	d := draft(t, api, "shop")
	d.Icon = "coffee"
	must[kernel.Receipt](t)(api.Edit(t.Context(), d))
	if got := stored(t, f, "shop").Icon; got != "coffee" {
		t.Fatalf("saved icon = %q, want coffee", got)
	}
	if got := details(t, api, "shop"); got.Icon != "coffee" || !got.IconChosen {
		t.Errorf("details after edit: (%q, %v)", got.Icon, got.IconChosen)
	}

	// Refuse unknown glyph name and leave store untouched.
	before := f.Store.Dump()
	bad := draft(t, api, "shop")
	bad.Icon = "rocket-banana"
	if _, err := api.Edit(t.Context(), bad); problems(err) != "icon icon" {
		t.Errorf("unknown icon err = %v, want icon icon", err)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("refused unknown icon changed the store")
	}

	// Clear back to automatic.
	clear := draft(t, api, "shop")
	clear.Icon = ""
	must[kernel.Receipt](t)(api.Edit(t.Context(), clear))
	if got := details(t, api, "shop"); got.Icon != "groceries" || got.IconChosen {
		t.Errorf("cleared icon: (%q, %v), want (groceries, false)", got.Icon, got.IconChosen)
	}
}

func TestSetIconsAtomicAndUndo(t *testing.T) {
	f, api := household(t)
	before := f.Store.Dump()

	rec := must[kernel.Receipt](t)(api.SetIcons(t.Context(), []categories.IconChoice{
		{ID: "food", Stamp: stamp(t, api, "food"), Icon: "groceries"},
		{ID: "rent", Stamp: stamp(t, api, "rent"), Icon: "home"},
	}))
	if !rec.Changed() {
		t.Fatal("SetIcons did not report a change")
	}
	if stored(t, f, "food").Icon != "groceries" || stored(t, f, "rent").Icon != "home" {
		t.Errorf("icons not saved: food=%q rent=%q", stored(t, f, "food").Icon, stored(t, f, "rent").Icon)
	}

	// One undo restores both categories together.
	must[kernel.Receipt](t)(f.Undo(t.Context(), rec))
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("Undo did not restore both categories")
	}

	// Conflict on second entry saves nothing.
	stale := stamp(t, api, "rent")
	d := draft(t, api, "rent")
	d.Name = "Apartment rent"
	must[kernel.Receipt](t)(api.Edit(t.Context(), d))
	afterRename := f.Store.Dump()
	if _, err := api.SetIcons(t.Context(), []categories.IconChoice{
		{ID: "food", Stamp: stamp(t, api, "food"), Icon: "coffee"},
		{ID: "rent", Stamp: stale, Icon: "home"},
	}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("stale stamp err = %v, want ErrConflict", err)
	}
	if !reflect.DeepEqual(afterRename, f.Store.Dump()) {
		t.Error("conflict in SetIcons modified the store")
	}

	// Unknown icon name saves nothing.
	if _, err := api.SetIcons(t.Context(), []categories.IconChoice{
		{ID: "food", Stamp: stamp(t, api, "food"), Icon: "coffee"},
		{ID: "gifts", Stamp: stamp(t, api, "gifts"), Icon: "invalid-glyph"},
	}); problems(err) != "icon icon" {
		t.Fatalf("unknown icon in SetIcons err = %v, want icon icon", err)
	}
	if !reflect.DeepEqual(afterRename, f.Store.Dump()) {
		t.Error("unknown icon in SetIcons modified the store")
	}

	// Removed category saves nothing.
	if _, err := api.SetIcons(t.Context(), []categories.IconChoice{
		{ID: "food", Stamp: stamp(t, api, "food"), Icon: "coffee"},
		{ID: "gone", Stamp: "old", Icon: "home"},
	}); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("removed category err = %v, want ErrNotFound", err)
	}
	if !reflect.DeepEqual(afterRename, f.Store.Dump()) {
		t.Error("removed category in SetIcons modified the store")
	}
}

func TestOfferAndProposeIcons(t *testing.T) {
	cost := money.New(1, "USD")
	worker := &fakeWorker{
		terms: aidesk.Terms{To: "svc", Service: "OpenAI", Through: aidesk.OwnKey, Cost: &cost},
		reply: aidesk.Reply{Picks: map[int]string{0: "Groceries", 1: "Home"}},
	}
	f, api := householdWithDesk(t, worker)

	// Mark "gifts" as chosen by hand so it is never proposed.
	g := draft(t, api, "gifts")
	g.Icon = "gifts"
	must[kernel.Receipt](t)(api.Edit(t.Context(), g))
	before := f.Store.Dump()

	offer := must[categories.Offer](t)(api.OfferIcons(t.Context(), []string{"food", "rent", "gifts"}))
	if offer.Lines != 2 || !reflect.DeepEqual(offer.Names, []string{"Food", "Rent"}) || offer.Service != "OpenAI" || offer.Agreed == "" || len(worker.got) != 0 {
		t.Fatalf("unexpected offer: %+v, sent=%d", offer, len(worker.got))
	}
	if got := page(t, api, ""); !got.CanAsk {
		t.Error("page.CanAsk = false with configured desk")
	}
	for id, want := range map[string]bool{"food": true, "gifts": false, "": false} {
		if form := must[categories.Form](t)(api.Form(t.Context(), id, "")); form.CanAsk != want {
			t.Errorf("the form of %q offers a proposal: %v, want %v", id, form.CanAsk, want)
		}
	}

	// ProposeIcons sends only category names (no amounts or dates) and saves nothing.
	proposals := must[[]categories.IconProposal](t)(api.ProposeIcons(t.Context(), []string{"food", "rent", "gifts"}, offer.Agreed))
	if len(proposals) != 2 || proposals[0].ID != "food" || proposals[0].NewIcon != "groceries" || proposals[1].ID != "rent" || proposals[1].NewIcon != "home" {
		t.Fatalf("unexpected proposals: %+v", proposals)
	}
	if sent := worker.got[0].Instruction + worker.got[0].Texts; strings.Contains(sent, "90000") || strings.Contains(sent, "2026") {
		t.Errorf("request leaked amounts or dates: %s", sent)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("ProposeIcons modified the store before acceptance")
	}

	// Agreement cannot be reused.
	if _, err := api.ProposeIcons(t.Context(), []string{"food", "rent", "gifts"}, offer.Agreed); problems(err) != " agreed" {
		t.Errorf("reused agreement err = %v, want agreed", err)
	}
	if len(worker.got) != 1 {
		t.Errorf("service called %d times, want 1", len(worker.got))
	}

	// Expired agreement is refused.
	late := must[categories.Offer](t)(api.OfferIcons(t.Context(), []string{"food", "rent"}))
	f.Clock.Set(f.Kernel.Now().Add(time.Hour + time.Second))
	if _, err := api.ProposeIcons(t.Context(), []string{"food", "rent"}, late.Agreed); problems(err) != " agreed" {
		t.Errorf("expired agreement err = %v, want agreed", err)
	}

	// Viewer is refused.
	viewerOffer := must[categories.Offer](t)(api.OfferIcons(t.Context(), []string{"food"}))
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.ProposeIcons(t.Context(), []string{"food"}, viewerOffer.Agreed); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer err = %v, want ErrForbidden", err)
	}
}

func TestProposeIconsRejectsNonsenseAndNoService(t *testing.T) {
	// Unknown answer word is rejected by aidesk / mapped to ProblemAnswer.
	worker := &fakeWorker{
		terms: aidesk.Terms{To: "svc", Service: "OpenAI", Through: aidesk.OwnKey},
		reply: aidesk.Reply{Text: `{"items":[{"i":0,"category":"NotAGlyph"}]}`},
	}
	_, api := householdWithDesk(t, worker)
	offer := must[categories.Offer](t)(api.OfferIcons(t.Context(), []string{"food"}))
	if _, err := api.ProposeIcons(t.Context(), []string{"food"}, offer.Agreed); problems(err) != " answer" {
		t.Errorf("nonsense answer err = %v, want answer", err)
	}

	// Without a configured service, CanAsk is false and OfferIcons reports BlockedKey.
	_, noDesk := household(t)
	if page(t, noDesk, "").CanAsk {
		t.Error("page.CanAsk = true without a service")
	}
	noOffer := must[categories.Offer](t)(noDesk.OfferIcons(t.Context(), nil))
	if noOffer.Blocked != categories.BlockedKey || noOffer.Agreed != "" {
		t.Errorf("offer without desk = %+v", noOffer)
	}
}
