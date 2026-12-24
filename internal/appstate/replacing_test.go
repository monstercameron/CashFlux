// SPDX-License-Identifier: MIT

package appstate_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
)

func exported(t *testing.T, app *appstate.App) []byte {
	t.Helper()
	data, err := app.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Replacing the household and changing formulas needs the right to edit.
func TestAViewerReplacesNothing(t *testing.T) {
	source := makeApp(t, domain.RoleOwner)
	if err := source.LoadSample(); err != nil {
		t.Fatal(err)
	}
	asJSON := exported(t, source)
	asDatabase, err := source.ExportSQLite()
	if err != nil {
		t.Fatal(err)
	}
	formula := domain.Molecule{Name: "spare_money", Formula: "income - expense"}
	for name, change := range map[string]func(*appstate.App) error{
		"load the sample":   (*appstate.App).LoadSample,
		"import a file":     func(app *appstate.App) error { return app.ImportFile(asJSON) },
		"import a database": func(app *appstate.App) error { return app.ImportSQLite(asDatabase) },
		"save a formula":    func(app *appstate.App) error { return app.PutMolecule(formula) },
		"delete a formula":  func(app *appstate.App) error { _, err := app.DeleteMolecule(formula.Name); return err },
	} {
		t.Run(name, func(t *testing.T) {
			role := domain.RoleOwner
			app := makeApp(t, role)
			app.SetActiveRoleFunc(func() domain.MemberRole { return role })
			if err := app.PutAccount(validAccount()); err != nil {
				t.Fatal(err)
			}
			if err := app.PutMolecule(formula); err != nil {
				t.Fatal(err)
			}
			before := exported(t, app)
			role = domain.RoleViewer
			if err := change(app); !errors.Is(err, appstate.ErrReadOnly) {
				t.Errorf("a viewer got %v", err)
			}
			if !bytes.Equal(before, exported(t, app)) {
				t.Error("a viewer changed the household")
			}
			role = domain.RoleAdmin
			if err := change(app); err != nil {
				t.Errorf("an editor got %v", err)
			}
		})
	}
}

// What the server sends also reaches somebody who only looks.
func TestAViewerReceivesTheHousehold(t *testing.T) {
	source := makeApp(t, domain.RoleOwner)
	if err := source.PutAccount(validAccount()); err != nil {
		t.Fatal(err)
	}
	app := makeApp(t, domain.RoleViewer)
	if err := app.ImportJSONWithBlobs(exported(t, source)); err != nil || len(app.Accounts()) != 1 {
		t.Fatalf("%d accounts, %v", len(app.Accounts()), err)
	}
}

func TestWhoMayUndo(t *testing.T) {
	own := []store.RecordChange{{Table: "placements"}, {Table: "appkv"}, {Table: "settingskv"}, {Table: "audit_log"}}
	records := append(own[:len(own):len(own)], store.RecordChange{Table: "transactions"})
	for _, c := range []struct {
		role    domain.MemberRole
		changes []store.RecordChange
		want    error
	}{
		{domain.RoleViewer, own, nil}, {domain.RoleViewer, records, appstate.ErrReadOnly},
		{domain.RoleAdmin, records, nil}, {domain.RoleOwner, records, nil},
	} {
		if err := makeApp(t, c.role).MayReplay(c.changes); !errors.Is(err, c.want) {
			t.Errorf("%s with %d changes: %v, want %v", c.role, len(c.changes), err, c.want)
		}
	}
}

// An editor puts another household in place only when everybody stays and may do what they may do now.
func TestAnEditorKeepsWhoMayDoWhat(t *testing.T) {
	ana := domain.Member{ID: "ana", Name: "Ana", Role: domain.RoleOwner}
	ben := domain.Member{ID: "ben", Name: "Ben", Role: domain.RoleAdmin}
	with := func(members ...domain.Member) (*appstate.App, *domain.MemberRole) {
		role := domain.RoleOwner
		app := makeApp(t, role)
		app.SetActiveRoleFunc(func() domain.MemberRole { return role })
		for _, m := range members {
			if err := app.PutMember(m); err != nil {
				t.Fatal(err)
			}
		}
		role = domain.RoleAdmin
		return app, &role
	}
	owner := ben
	owner.Role = domain.RoleOwner
	for name, test := range map[string]struct {
		file []domain.Member
		want error
	}{
		"the same people": {[]domain.Member{ana, ben}, nil}, "the editor is an owner": {[]domain.Member{ana, owner}, appstate.ErrMembersChange},
		"no owner": {[]domain.Member{ben}, appstate.ErrMembersChange}, "before Ben joined": {[]domain.Member{ana}, appstate.ErrMembersChange},
	} {
		file, _ := with(test.file...)
		data := exported(t, file)
		database, err := file.ExportSQLite()
		if err != nil {
			t.Fatal(err)
		}
		app, _ := with(ana, ben)
		before := exported(t, app)
		if err := app.ImportFile(data); !errors.Is(err, test.want) {
			t.Errorf("%s: %v, want %v", name, err, test.want)
		}
		if err := app.ImportSQLite(database); !errors.Is(err, test.want) {
			t.Errorf("%s, as a database: %v, want %v", name, err, test.want)
		}
		if test.want != nil && !bytes.Equal(before, exported(t, app)) {
			t.Errorf("%s: the household changed", name)
		}
	}
	app, role := with(ana, ben)
	if err := app.LoadSample(); !errors.Is(err, appstate.ErrSampleMembers) {
		t.Errorf("an editor loads the sample: %v", err)
	}
	*role = domain.RoleOwner
	if err := app.LoadSample(); err != nil {
		t.Errorf("an owner loads the sample: %v", err)
	}
	if app, _ := with(); app.LoadSample() != nil {
		t.Error("a household without members is blocked")
	}
}

func TestMayReplace(t *testing.T) {
	ana := domain.Member{ID: "ana", Name: "Ana", Role: domain.RoleOwner}
	ben := domain.Member{ID: "ben", Name: "Ben", Role: domain.RoleAdmin}
	mia := domain.Member{ID: "mia", Name: "Mia", Role: domain.RoleViewer}
	householdOf := func(members ...domain.Member) (*appstate.App, []byte) {
		t.Helper()
		app := makeApp(t, domain.RoleOwner)
		for _, m := range members {
			if err := app.PutMember(m); err != nil {
				t.Fatal(err)
			}
		}
		return app, exported(t, app)
	}
	benOwner := ben
	benOwner.Role = domain.RoleOwner

	app, here := householdOf(ana, ben, mia)
	_, same := householdOf(ana, ben, mia)
	_, changed := householdOf(ana, benOwner, mia)
	corrupt := []byte("{not a household")

	roleOf := func(personID string) func([]domain.Member) domain.MemberRole {
		return func(members []domain.Member) domain.MemberRole {
			for _, m := range members {
				if m.ID == personID {
					return m.Role
				}
			}
			return domain.RoleViewer
		}
	}

	for name, tc := range map[string]struct {
		before, after []byte
		person        string
		want          error
	}{
		"viewer same members":    {here, same, mia.ID, appstate.ErrReadOnly},
		"viewer changed members": {here, changed, mia.ID, appstate.ErrReadOnly},
		"editor same members":    {here, same, ben.ID, nil},
		"editor changed members": {here, changed, ben.ID, appstate.ErrMembersChange},
		"owner changed members":  {here, changed, ana.ID, nil},
		"before unreadable":      {corrupt, changed, mia.ID, nil},
		"after unreadable":       {here, corrupt, mia.ID, nil},
		"both unreadable":        {corrupt, corrupt, mia.ID, nil},
	} {
		t.Run(name, func(t *testing.T) {
			if err := appstate.MayReplace(tc.before, tc.after, roleOf(tc.person)); !errors.Is(err, tc.want) {
				t.Errorf("got %v, want %v", err, tc.want)
			}
		})
	}

	if err := appstate.MayReplace(here, same, nil); !errors.Is(err, appstate.ErrReadOnly) {
		t.Errorf("nil roleOf: got %v, want %v", err, appstate.ErrReadOnly)
	}

	// MayReplace lets an unreadable replacement pass so DatasetFromFile and ImportFile refuse it
	// themselves without writing anything.
	if _, err := appstate.DatasetFromFile(corrupt, here); err == nil {
		t.Error("DatasetFromFile accepted an unreadable replacement")
	}
	if _, err := appstate.DatasetFromFile(corrupt, corrupt); err == nil {
		t.Error("DatasetFromFile accepted two unreadable households")
	}
	if err := app.PutAccount(validAccount()); err != nil {
		t.Fatal(err)
	}
	before := exported(t, app)
	if err := app.ImportFile(corrupt); err == nil {
		t.Error("ImportFile accepted an unreadable file")
	}
	if !bytes.Equal(before, exported(t, app)) {
		t.Error("an unreadable file changed the household")
	}
}

func TestAViewerCannotWipeOrSaveBudgetPrefsOrApplyWaterfall(t *testing.T) {
	role := domain.RoleOwner
	app := makeApp(t, role)
	app.SetActiveRoleFunc(func() domain.MemberRole { return role })
	if err := app.PutAccount(validAccount()); err != nil {
		t.Fatal(err)
	}
	before := exported(t, app)
	role = domain.RoleViewer

	if err := app.Wipe(); !errors.Is(err, appstate.ErrReadOnly) {
		t.Errorf("Wipe as viewer: got %v, want ErrReadOnly", err)
	}
	if err := app.SaveBudgetPeriodPreferences(prefs.Default()); !errors.Is(err, appstate.ErrReadOnly) {
		t.Errorf("SaveBudgetPeriodPreferences as viewer: got %v, want ErrReadOnly", err)
	}
	zeroLine := appstate.WaterfallProposal{
		Currency: "USD",
		Lines:    []appstate.WaterfallLine{{GoalID: "missing", AccountID: "missing", AmountMinor: 0}},
	}
	if err := app.ApplyWaterfall(zeroLine, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)); !errors.Is(err, appstate.ErrReadOnly) {
		t.Errorf("ApplyWaterfall as viewer: got %v, want ErrReadOnly", err)
	}
	if !bytes.Equal(before, exported(t, app)) {
		t.Error("a viewer changed the household")
	}
}
