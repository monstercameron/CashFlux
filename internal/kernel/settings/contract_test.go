// SPDX-License-Identifier: MIT

package settings_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestContractSetLanguageAndEmptyHousehold fills the remaining Part 2 contract gaps for settings:
// SetLanguage (viewer, error, commit failure, idempotency, Undo), LookUp viewer denial, and clean
// empty-household behavior across all household queries and all 19 household commands using only
// 2-decimal currencies.
func TestContractSetLanguageAndEmptyHousehold(t *testing.T) {
	ctx := t.Context()

	t.Run("SetLanguage error, viewer and Undo", func(t *testing.T) {
		f := kerneltest.New(t)
		f.Store.Write(t, "settingskv", "cashflux:languages", `{"en":{"a":"b"},"es":{"a":"c"}}`)
		api := settings.NewWithHost(f.Kernel, &host{mode: settings.AIKey})
		before := records(f)

		f.Identity.Become(domain.RoleViewer)
		if _, err := api.SetLanguage(ctx, "es"); !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("viewer SetLanguage: got %v, want ErrForbidden", err)
		}
		if _, err := api.LookUp(ctx); !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("viewer LookUp: got %v, want ErrForbidden", err)
		}
		if !reflect.DeepEqual(before, records(f)) {
			t.Error("viewer calls mutated the store")
		}

		f.Identity.Become(domain.RoleOwner)
		if _, err := api.SetLanguage(ctx, "fr"); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("unknown language: got %v, want ErrInvalid", err)
		}
		if !reflect.DeepEqual(before, records(f)) {
			t.Error("invalid SetLanguage mutated the store")
		}

		f.Store.FailCommits(errors.New("disk full"))
		if _, err := api.SetLanguage(ctx, "es"); err == nil {
			t.Error("commit failure was hidden")
		}
		f.Store.FailCommits(nil)
		if !reflect.DeepEqual(before, records(f)) {
			t.Error("failed commit mutated the store")
		}

		receipt, err := api.SetLanguage(ctx, "es")
		if err != nil || !receipt.Changed() {
			t.Fatalf("SetLanguage(es): %+v, %v", receipt, err)
		}
		if again, err := api.SetLanguage(ctx, "es"); err != nil || again.Changed() {
			t.Errorf("repeated SetLanguage(es): %+v, %v", again, err)
		}
		if _, err := f.Undo(ctx, receipt); err != nil {
			t.Fatalf("SetLanguage undo: %v", err)
		}
		if !reflect.DeepEqual(before, records(f)) {
			t.Error("SetLanguage undo did not restore exact store state")
		}
	})

	t.Run("empty household queries and all 19 household commands", func(t *testing.T) {
		f := kerneltest.New(t)
		api := settings.NewWithHost(f.Kernel, &host{mode: settings.AIKey})

		// All household queries work cleanly on an empty household.
		if p := must(t, api.Page); p.Summary.Currency != "USD" || !p.CanEdit {
			t.Errorf("Page: got %+v", p)
		}
		if c := must(t, api.Currencies); c.Base != "USD" || len(c.Rates) != 0 {
			t.Errorf("Currencies: got %+v", c)
		}
		if eff, err := api.PreviewRate(ctx, settings.RateDraft{Code: "EUR", Worth: "1.08", Day: today}); err != nil || eff.Accounts != 0 {
			t.Errorf("PreviewRate: got %+v, %v", eff, err)
		}
		if props, err := api.LookUp(ctx); err != nil || len(props) != 0 {
			t.Errorf("LookUp: got %+v, %v", props, err)
		}
		baseDraft := settings.BaseDraft{Code: "EUR", Worth: "1.08"}
		if basePrev, err := api.PreviewBase(ctx, baseDraft); err != nil || basePrev.Stamp == "" {
			t.Errorf("PreviewBase: got %+v, %v", basePrev, err)
		}
		if cal := must(t, api.Calendar); cal.Language != "en" || !cal.CanEdit {
			t.Errorf("Calendar: got %+v", cal)
		}
		if flds := must(t, api.Fields); len(flds.Groups) != 0 || len(flds.Records) == 0 {
			t.Errorf("Fields: got %+v", flds)
		}
		if app := must(t, api.Appearance); !app.Standard || !app.CanEdit {
			t.Errorf("Appearance: got %+v", app)
		}
		if _, err := api.CheckLook(ctx, settings.Look{}); err != nil {
			t.Errorf("CheckLook: %v", err)
		}
		if al := must(t, api.Alerts); al.Base != "USD" || len(al.Rules) == 0 {
			t.Errorf("Alerts: got %+v", al)
		}
		if srv := must(t, api.Service); srv.Limit != nil || !srv.CanEdit {
			t.Errorf("Service: got %+v", srv)
		}

		// Empty-household no-ops and errors leave store untouched.
		before := records(f)
		if rec, err := api.RemoveRate(ctx, "EUR", ""); err != nil || rec.Changed() {
			t.Errorf("RemoveRate empty: got %+v, %v", rec, err)
		}
		if _, err := api.EditField(ctx, settings.FieldEdit{
			FieldDraft: settings.FieldDraft{ID: "gone", For: "account", Name: "X", Kind: settings.FieldText},
			Stamp:      "x",
		}); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("EditField empty: got %v, want ErrNotFound", err)
		}
		if rec, err := api.RemoveField(ctx, "gone"); err != nil || rec.Changed() {
			t.Errorf("RemoveField empty: got %+v, %v", rec, err)
		}
		if _, err := api.SetLanguage(ctx, "fr"); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("SetLanguage(fr) empty: got %v, want ErrInvalid", err)
		}
		if rec, err := api.SetLanguage(ctx, "en"); err != nil || rec.Changed() {
			t.Errorf("SetLanguage(en) empty: got %+v, %v", rec, err)
		}
		if !reflect.DeepEqual(before, records(f)) {
			t.Error("empty-household no-ops/errors mutated the store")
		}

		// All remaining household commands succeed and undo cleanly on an empty household.
		checkUndo := func(name string, run func() (kernel.Receipt, error)) {
			t.Helper()
			snap := records(f)
			rec, err := run()
			if err != nil {
				t.Fatalf("empty household %s: %v", name, err)
			}
			if !rec.Changed() {
				t.Fatalf("empty household %s: expected Changed() == true", name)
			}
			if _, err := f.Undo(ctx, rec); err != nil || !reflect.DeepEqual(snap, records(f)) {
				t.Fatalf("empty household %s undo: %v", name, err)
			}
		}

		worth, err := money.ParseRate("1.09")
		if err != nil {
			t.Fatal(err)
		}
		baseChange, err := api.PreviewBase(ctx, baseDraft)
		if err != nil {
			t.Fatal(err)
		}
		look := must(t, api.Appearance).Look
		look.Accent, look.Corners, look.Still, look.Scale = "#3F7FC4", settings.CornersRound, true, 120
		alertEdit := editOf(alertOf(t, api, settings.AlertLow))
		alertLimit := money.New(25000, "USD")
		alertEdit.Limit = &alertLimit
		aiLimit := money.New(1050, "USD")

		checkUndo("SetRate", func() (kernel.Receipt, error) {
			return api.SetRate(ctx, settings.RateEdit{RateDraft: settings.RateDraft{Code: "EUR", Worth: "1.08", Day: today}})
		})
		checkUndo("SaveProposals", func() (kernel.Receipt, error) {
			return api.SaveProposals(ctx, []settings.Proposal{{Code: "EUR", Worth: worth, Base: "USD", Day: today}})
		})
		checkUndo("SetBase", func() (kernel.Receipt, error) {
			return api.SetBase(ctx, baseDraft, baseChange.Stamp)
		})
		checkUndo("SetWeekStart", func() (kernel.Receipt, error) {
			return api.SetWeekStart(ctx, settings.WeekMonday)
		})
		checkUndo("SetPayday", func() (kernel.Receipt, error) {
			return api.SetPayday(ctx, day(time.March, 13))
		})
		checkUndo("SetDateStyle", func() (kernel.Receipt, error) {
			return api.SetDateStyle(ctx, "iso")
		})
		checkUndo("AddField", func() (kernel.Receipt, error) {
			return api.AddField(ctx, settings.FieldDraft{ID: "a0", For: "account", Name: "Opened by", Kind: settings.FieldText})
		})
		checkUndo("SetLook", func() (kernel.Receipt, error) {
			return api.SetLook(ctx, look)
		})
		checkUndo("SetPageHidden", func() (kernel.Receipt, error) {
			return api.SetPageHidden(ctx, "debt", true)
		})
		checkUndo("SwitchAlert", func() (kernel.Receipt, error) {
			return api.SwitchAlert(ctx, settings.AlertBudgets, false)
		})
		checkUndo("SetAlert", func() (kernel.Receipt, error) {
			return api.SetAlert(ctx, alertEdit)
		})
		checkUndo("SetQuiet", func() (kernel.Receipt, error) {
			return api.SetQuiet(ctx, settings.Quiet{On: true, From: 1320, Until: 420})
		})
		checkUndo("SetAge", func() (kernel.Receipt, error) {
			return api.SetAge(ctx, "checking", 90)
		})
		checkUndo("SetAILimit", func() (kernel.Receipt, error) {
			return api.SetAILimit(ctx, &aiLimit)
		})
		checkUndo("SetAIText", func() (kernel.Receipt, error) {
			return api.SetAIText(ctx, settings.AIText{Instructions: "Be short.", Facts: []string{"Rent on 1st"}})
		})
	})
}
