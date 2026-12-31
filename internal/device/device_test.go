// SPDX-License-Identifier: MIT

package device_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

// drawer is a Drawer whose writes can fail, and one of its reads.
type drawer struct {
	values map[string]string
	fails  error
	// failsAt is the read that fails with unread, counted down to zero. Below zero none does.
	failsAt int
	unread  error
	during  func() // runs once, while something is written
	// keyFails is why the kept key of the AI service cannot be handed out, until another one is written.
	keyFails error
}

func (d *drawer) Get(name string) (string, error) {
	if d.unread != nil {
		if d.failsAt--; d.failsAt == 0 {
			return "", d.unread
		}
	}
	if d.keyFails != nil && name == keyRecord {
		return "", d.keyFails
	}
	return d.values[name], nil
}

func (d *drawer) Set(values map[string]string) error {
	if d.fails != nil {
		return d.fails
	}
	if during := d.during; during != nil {
		d.during = nil
		during()
	}
	if _, there := values[keyRecord]; there {
		d.keyFails = nil
	}
	for name, value := range values {
		if d.values[name] = value; value == "" {
			delete(d.values, name)
		}
	}
	return nil
}

type counter struct{ receipts []kernel.Receipt }

func (c *counter) Committed(_ context.Context, r kernel.Receipt) { c.receipts = append(c.receipts, r) }

// service is an AI service that takes one key.
type service struct {
	address, question string
	fails             error
	relayed           bool
	requests          int
	during            func() // runs before a test of a key ends
}

const rightKey = "sk-right-key-1234"

func (s *service) Models(_ context.Context, to device.Access) ([]string, error) {
	s.address, s.relayed, s.requests = to.Address, to.Relayed, s.requests+1
	if s.during != nil {
		s.during()
	}
	if to.Key != rightKey {
		return nil, device.ErrKeyRefused
	}
	return []string{"small", "large"}, s.fails
}

func (s *service) TryJev(_ context.Context, key string) error {
	if s.requests++; key != rightKey {
		return device.ErrKeyRefused
	}
	return s.fails
}

func (s *service) Search(_ context.Context, to device.Access, question string) (string, error) {
	s.address, s.relayed, s.question, s.requests = to.Address, to.Relayed, question, s.requests+1
	return "answer of " + to.Model, s.fails
}

type fixture struct {
	*device.Device
	app    *appstate.App
	drawer *drawer
	told   *counter
	ai     *service
}

// home is a device with one workspace. It has two accounts, one transaction, and secrets.
func home(t *testing.T) *fixture {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	f := &fixture{app: app, drawer: &drawer{values: map[string]string{}}, told: &counter{}, ai: &service{}}
	fill(t, app, "checking", "savings")
	f.Device = device.New(app, device.Options{Drawer: f.drawer, Observers: []kernel.Observer{f.told}, AI: f.ai, Version: "1.2.0"})
	return f
}

const secretPrefs = `{"accent":"#2e8b57","later":{"a":1},"serverToken":"secret-token","serverUrl":"https://home.example"}`

func account(id string) domain.Account {
	return domain.Account{ID: id, Name: id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: money.New(100, "USD")}
}

func fill(t *testing.T, app *appstate.App, accounts ...string) {
	t.Helper()
	for _, id := range accounts {
		ok(t, app.PutAccount(account(id)))
	}
	ok(t, app.PutTransaction(domain.Transaction{ID: "t-" + accounts[0], AccountID: accounts[0], Desc: "Bread", Date: time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC), Amount: money.New(-300, "USD")}))
	ok(t, app.SetSettingKV("cashflux:prefs", secretPrefs))
	ok(t, app.SetSettingKV("cashflux:websearch-key", "secret-search"))
	ok(t, app.SetSettingKV("cashflux:theme", `{"bgBase":"#101010"}`))
	s := app.Settings()
	s.OpenAIKey, s.OpenAIBaseURL = "secret-openai", "https://secret.example/v1"
	ok(t, app.PutSettings(s))
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// must returns the answer of a query.
func must[T any](t *testing.T, query func(context.Context) (T, error)) T {
	t.Helper()
	value, err := query(t.Context())
	ok(t, err)
	return value
}

// with gives a query its argument.
func with[A, T any](query func(context.Context, A) (T, error), arg A) func(context.Context) (T, error) {
	return func(ctx context.Context) (T, error) { return query(ctx, arg) }
}

func failed[T any](_ T, err error) error { return err }

func refused(t *testing.T, err error, want string) {
	t.Helper()
	var problem *kernel.InvalidError
	if !errors.As(err, &problem) || len(problem.Problems) != 1 || problem.Problems[0].Field+": "+problem.Problems[0].Code != want {
		t.Fatalf("got %v, want %s", err, want)
	}
}

func (f *fixture) read(t *testing.T, data []byte, passphrase string) settings.Incoming {
	t.Helper()
	in, err := f.Read(t.Context(), "file", data, passphrase)
	ok(t, err)
	return in
}

func (f *fixture) accounts() string {
	var out []string
	for _, a := range f.app.Accounts() {
		out = append(out, a.ID)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func (f *fixture) names(t *testing.T) string {
	t.Helper()
	var out []string
	for _, b := range must(t, f.Books).List {
		out = append(out, b.Name)
	}
	return strings.Join(out, ", ")
}

// keepsSecrets says that the device still has its own keys and connections.
func (f *fixture) keepsSecrets(t *testing.T) {
	t.Helper()
	search, _ := f.app.GetSettingKV("cashflux:websearch-key")
	prefs, _ := f.app.GetSettingKV("cashflux:prefs")
	if s := f.app.Settings(); search != "secret-search" || !strings.Contains(prefs, "secret-token") || s.OpenAIKey != "secret-openai" || s.OpenAIBaseURL != "https://secret.example/v1" {
		t.Error("the device lost its keys")
	}
}

func TestNoFileHoldsASecret(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey, Remember: true}))
	ok(t, f.SetAIMode(ctx, settings.AIKey))
	ok(t, f.AddBook(ctx, "boat", "Boat"))
	if kept := must(t, f.StartSample); kept != nil {
		t.Error("a copy of an empty workspace was kept")
	}
	ok(t, f.OpenBook(ctx, "default"))
	copied := must(t, f.StartSample)
	files := map[string]settings.File{
		"backup": must(t, with(f.Backup, "")), "workspace": must(t, with(f.BookFile, "boat")), "copy": must(t, with(f.CopyFile, copied.ID)),
	}
	for _, kind := range []settings.ExportKind{
		settings.ExportTransactions, settings.ExportAllCSV, settings.ExportSQLite, settings.ExportJSON, settings.ExportEmergency, settings.ExportLook, settings.ExportLog,
	} {
		files[string(kind)] = must(t, with(f.Export, kind))
	}
	for name, file := range files {
		if len(file.Data) == 0 || file.Name == "" || file.Type == "" || file.ID == "" {
			t.Errorf("%s: %d bytes, %q, %q, %q", name, len(file.Data), file.Name, file.Type, file.ID)
		}
		for _, secret := range []string{"secret-", "sk-right"} {
			if strings.Contains(string(file.Data), secret) {
				t.Errorf("the file %s holds %q", name, secret)
			}
		}
	}
	refused(t, failed(f.Export(ctx, "other")), "kind: "+settings.ProblemUnknown)
}

func TestBackupComesBack(t *testing.T) {
	for _, passphrase := range []string{"", "correct horse battery"} {
		f := home(t)
		ctx := t.Context()
		ok(t, f.AddBook(ctx, "boat", "Boat"))
		fill(t, f.app, "boat-loan")
		file := must(t, with(f.Backup, passphrase))
		ok(t, f.app.PutAccount(account("later")))
		if passphrase != "" {
			refused(t, failed(f.Read(ctx, file.Name, file.Data, "")), "passphrase: "+settings.ProblemNeedsPassphrase)
			refused(t, failed(f.Read(ctx, file.Name, file.Data, "wrong")), "passphrase: "+settings.ProblemWrongPassphrase)
		}
		in := f.read(t, file.Data, passphrase)
		if in.Kind != settings.IncomingBackup || len(in.Compare) != 2 || len(in.Added) != 0 {
			t.Fatalf("read %+v", in)
		}
		boat := in.Compare[slices.IndexFunc(in.Compare, func(c settings.Comparison) bool { return c.Workspace == "Boat" })]
		if boat.Now.Accounts != 2 || boat.After.Accounts != 1 || boat.FewerAccounts != 1 || boat.Fewer != 0 || boat.Earlier {
			t.Errorf("compared %+v", boat)
		}
		kept := must(t, with(f.Accept, in.ID))
		if kept == nil || kept.Workspace != "Boat" || kept.Why != settings.CopyReplace {
			t.Fatalf("kept %+v", kept)
		}
		if got := f.accounts(); got != "boat-loan" {
			t.Errorf("accounts %q", got)
		}
		f.keepsSecrets(t)
		if err := failed(f.Accept(ctx, in.ID)); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("accepted twice: %v", err)
		}
		if back := must(t, with(f.GoBack, kept.ID)); back.Why != settings.CopyBack || f.accounts() != "boat-loan later" {
			t.Errorf("back to %q with %+v", f.accounts(), back)
		}
		f.keepsSecrets(t)
	}
}

func TestBackupOnANewDevice(t *testing.T) {
	f := home(t)
	ok(t, f.AddBook(t.Context(), "boat", "Boat"))
	fill(t, f.app, "boat-loan")
	file := must(t, with(f.Backup, ""))

	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	other := &fixture{Device: device.New(app, device.Options{}), app: app}
	in := other.read(t, append([]byte("\xef\xbb\xbf\n"), file.Data...), "")
	if kept := must(t, with(other.Accept, in.ID)); kept != nil {
		t.Errorf("kept a copy of nothing: %+v", kept)
	}
	if other.names(t) != "Household, Boat" || other.accounts() != "checking savings" {
		t.Errorf("%s with %s", other.names(t), other.accounts())
	}
	ok(t, other.OpenBook(t.Context(), "boat"))
	if other.accounts() != "boat-loan" {
		t.Errorf("boat has %s", other.accounts())
	}
	if theme, _ := app.GetSettingKV("cashflux:theme"); !strings.Contains(theme, "#101010") {
		t.Errorf("the look is %q", theme)
	}
}

// A backup opens the workspace it was made in when there is nothing on the device yet.
func TestBackupOpensItsWorkspace(t *testing.T) {
	backup := `{"datasets":["{\"schemaVersion\":1,\"accounts\":[{\"id\":\"a\",\"name\":\"a\",\"currency\":\"USD\"}]}","{\"schemaVersion\":1}"],
		"workspaceRegistry":"{\"workspaces\":[{\"id\":\"w1\",\"name\":\"Home\"},{\"id\":\"w2\",\"name\":\"Shop\"}],\"activeId\":\"w1\"}"}`
	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	f := &fixture{Device: device.New(app, device.Options{}), app: app}
	in := f.read(t, []byte(backup), "")
	if len(in.Added) != 2 || len(in.Compare) != 0 {
		t.Errorf("read %+v", in)
	}
	must(t, with(f.Accept, in.ID))
	if f.names(t) != "Home, Household, Shop" || f.accounts() != "a" {
		t.Errorf("%s with %s", f.names(t), f.accounts())
	}

	// A household that is in use stays open, and one that is not open is replaced after a copy.
	ok(t, f.OpenBook(t.Context(), "default"))
	ok(t, app.PutAccount(account("mine")))
	in = f.read(t, []byte(backup), "")
	kept := must(t, with(f.Accept, in.ID))
	if kept == nil || kept.Workspace != "Home" || f.accounts() != "mine" || f.names(t) != "Household, Home, Shop" {
		t.Errorf("kept %+v, %s with %s", kept, f.names(t), f.accounts())
	}
	must(t, with(f.GoBack, kept.ID))
	if f.accounts() != "mine" {
		t.Errorf("open %s", f.accounts())
	}
}

func TestHousehold(t *testing.T) {
	f := home(t)
	for _, kind := range []settings.ExportKind{settings.ExportJSON, settings.ExportSQLite} {
		file := must(t, with(f.Export, kind))
		in := f.read(t, file.Data, "")
		if in.Kind != settings.IncomingHousehold || len(in.Compare) != 1 || in.Compare[0].Workspace != "Household" {
			t.Errorf("%s: %+v", kind, in)
		}
		if kept := must(t, with(f.Accept, in.ID)); kept == nil || f.accounts() != "checking savings" {
			t.Errorf("%s: %+v, %s", kind, kept, f.accounts())
		}
		f.keepsSecrets(t)
	}
}

func TestWhatAFileIs(t *testing.T) {
	f := home(t)
	sqlite := must(t, with(f.Export, settings.ExportSQLite)).Data
	newer := slices.Clone(sqlite)
	copy(newer[60:], []byte{0, 0, 0, 99})
	const unknown, damaged, tooNew = ": " + settings.ProblemUnknown, ": " + settings.ProblemDamaged, ": " + settings.ProblemNewer
	// Somebody changed the currency of an account in the file, and forgot what the account began with.
	const torn = `{"schemaVersion":3,"accounts":[{"id":"a","name":"A","currency":"EUR","openingBalance":{"Amount":500,"Currency":"USD"}}],"transactions":[]}`
	for name, test := range map[string]struct {
		data string
		kind settings.IncomingKind
		want string
	}{
		"nothing":                      {"", "", unknown},
		"a picture":                    {"\x89PNG\r\n\x1a\n,\x00,", "", unknown},
		"a letter":                     {"Dear bank\nplease help", "", unknown},
		"a CSV":                        {"date,amount\n2026-01-02,3", settings.IncomingTransactions, ""},
		"a long CSV":                   {"date,ä\n" + strings.Repeat("ä", 5000), settings.IncomingTransactions, ""},
		"a CSV with a stray NUL":       {"date,text,amount\n2026-01-02,Ba\x00ker,3\n", settings.IncomingTransactions, ""},
		"a bank's file":                {"OFXHEADER:100\n", settings.IncomingTransactions, ""},
		"a QIF":                        {"!Type:Bank\nD1/2", settings.IncomingTransactions, ""},
		"half a JSON":                  {`{"accounts":[`, "", damaged},
		"nothing but brackets":         {`{"accounts":` + strings.Repeat("[", 20_000), "", damaged},
		"a backup of brackets":         {`{"datasets":["{\"accounts\":` + strings.Repeat("[", 20_000) + `"]}`, "", damaged},
		"another JSON":                 {`{"hello":1}`, "", unknown},
		"an empty JSON":                {`{}`, "", unknown},
		"a newer household":            {`{"schemaVersion":99,"accounts":[],"transactions":[]}`, "", tooNew},
		"a copy for recovery":          {`{"schemaVersion":3,"cashfluxRecordRecovery":"v1","checkpoint":""}`, "", unknown},
		"a household as it is saved":   {`{"schemaVersion":4,"cashfluxRecordCheckpoint":1,"dataset":{}}`, "", unknown},
		"a broken household":           {`{"schemaVersion":1,"accounts":7}`, "", damaged},
		"a newer database":             {string(newer), "", tooNew},
		"half a database":              {string(sqlite[:200]), "", damaged},
		"a newer backup":               {`{"schemaVersion":99,"datasets":["{}"]}`, "", tooNew},
		"an empty backup":              {`{"datasets":[]}`, "", damaged},
		"a backup of something newer":  {`{"datasets":["{\"schemaVersion\":99}"]}`, "", tooNew},
		"a backup without a workspace": {`{"datasets":["{\"schemaVersion\":1}"]}`, settings.IncomingHousehold, ""},
		"a contradiction":              {torn, "", damaged},
		"a backup of a contradiction":  {`{"datasets":[` + strconv.Quote(torn) + `]}`, "", damaged},
		"one of two contradicts":       {`{"datasets":["{\"schemaVersion\":1}",` + strconv.Quote(torn) + `],"workspaceRegistry":"{\"workspaces\":[{\"id\":\"a\",\"name\":\"A\"},{\"id\":\"b\",\"name\":\"B\"}],\"activeId\":\"a\"}"}`, "", damaged},
		"a contradicting workspace":    {`{"version":1,"bundle":{"cashflux:dataset":` + strconv.Quote(torn) + `}}`, "", damaged},
		"an account without a start":   {`{"schemaVersion":1,"accounts":[{"id":"a","name":"A","currency":"EUR"}],"transactions":[]}`, settings.IncomingHousehold, ""},
		"a newer workspace":            {`{"version":9,"bundle":{}}`, "", tooNew},
		"an empty workspace":           {`{"version":1,"bundle":{}}`, "", damaged},
		"a broken workspace":           {`{"version":"a","bundle":{}}`, "", damaged},
		"a look":                       {`{"cashfluxLook":1,"look":{"corners":"round"}}`, settings.IncomingLook, ""},
		"a newer look":                 {`{"cashfluxLook":2}`, "", tooNew},
		"a broken look":                {`{"cashfluxLook":"x"}`, "", damaged},
		"texts":                        {`{"de":{"web.save":"Sichern"},"pt-BR":{"web.save":"Salvar"}}`, "", unknown}, // no page shows them
		"half an envelope":             {"\x00cf1\x00{", "", damaged},
	} {
		t.Run(name, func(t *testing.T) {
			if test.want != "" {
				refused(t, failed(f.Read(t.Context(), "file", []byte(test.data), "")), test.want)
				return
			}
			if in := f.read(t, []byte(test.data), ""); in.Kind != test.kind || in.ID == "" {
				t.Errorf("read %+v", in)
			}
		})
	}
	refused(t, failed(f.Read(t.Context(), "", make([]byte, 105_000_001), "")), ": "+settings.ProblemTooLarge)
}

func TestALookComesBack(t *testing.T) {
	f := home(t)
	file := must(t, with(f.Export, settings.ExportLook))
	ok(t, f.app.DeleteSettingKV("cashflux:theme"))
	ok(t, f.app.SetSettingKV("cashflux:look", `{"corners":"round"}`))
	must(t, with(f.Accept, f.read(t, file.Data, "").ID))
	theme, _ := f.app.GetSettingKV("cashflux:theme")
	if look, _ := f.app.GetSettingKV("cashflux:look"); strings.Contains(look, "round") || !strings.Contains(look, "#101010") || !strings.Contains(theme, "#101010") {
		t.Errorf("look %q, theme %q", look, theme)
	}
	refused(t, failed(f.Accept(t.Context(), f.read(t, []byte("a,b\n1,2"), "").ID)), ": "+settings.ProblemUnknown)
}

// A file with the look has all of it, also the size of text and the movement, and brings all of it back.
func TestALookFileHasTheWholeLook(t *testing.T) {
	f := home(t)
	api, err := apphost.New(f.app, apphost.Options{Settings: f.Device})
	ok(t, err)
	look := func() settings.Look { return must(t, api.Settings.Appearance).Look }
	want := settings.Look{Accent: "#3f7fc4", Scale: 125, Compact: true, Still: true, Corners: settings.CornersRound}
	must(t, with(api.Settings.SetLook, want))
	file := must(t, with(f.Export, settings.ExportLook))
	must(t, with(api.Settings.SetLook, settings.Look{Scale: 100}))
	must(t, with(f.Accept, f.read(t, file.Data, "").ID))
	if got := look(); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	// One of an earlier version does not say the last three.
	must(t, with(f.Accept, f.read(t, []byte(`{"cashfluxLook":1,"look":{"accent":"#8b6cc9","corners":"square"}}`), "").ID))
	want.Accent, want.Corners = "#8b6cc9", settings.CornersSquare
	if got := look(); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestLookFileImportChecksThemeValues(t *testing.T) {
	f := home(t)
	hostile := `{"cashfluxLook":1,"theme":{"bgBase":"#101010","accent":"url(https://evil.example/a)"}}`
	must(t, with(f.Accept, f.read(t, []byte(hostile), "").ID))
	got, ok := f.app.GetSettingKV("cashflux:theme")
	if !ok {
		t.Fatal("cashflux:theme was not stored")
	}
	if strings.Contains(got, "evil.example") || strings.Contains(got, "url(") {
		t.Fatalf("unsafe theme color entered settingskv on look import: %s", got)
	}
	if !strings.Contains(got, "#101010") {
		t.Fatalf("valid bgBase color was not preserved: %s", got)
	}
}

func TestHostileLookFileRejectedAndDamagedLookClamped(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	damaged := ": " + settings.ProblemDamaged
	for name, raw := range map[string]string{
		"version zero":     `{"cashfluxLook":0,"look":{"scale":100}}`,
		"negative version": `{"cashfluxLook":-1,"look":{"scale":100}}`,
		"huge scale":       `{"cashfluxLook":1,"look":{"scale":999999}}`,
		"tiny scale":       `{"cashfluxLook":1,"look":{"scale":1}}`,
		"black on black":   `{"cashfluxLook":1,"look":{"scale":100,"own":{"light":{"page":"#000000","panel":"#000000","text":"#000000","quiet":"#000000","moneyIn":"#000000","wrong":"#000000"},"dark":{"page":"#000000","panel":"#000000","text":"#000000","quiet":"#000000","moneyIn":"#000000","wrong":"#000000"}}}}`,
		"faint accent":     `{"cashfluxLook":1,"look":{"scale":100,"accent":"#ffff00"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.Read(ctx, "look.json", []byte(raw), "")
			refused(t, err, damaged)
		})
	}
	if _, there := f.app.GetSettingKV("cashflux:look"); there {
		t.Fatal("hostile look was stored")
	}
}

func TestReadBackupMadeUsesHouseholdLocalDay(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	est := time.FixedZone("EST", -5*3600)
	localNow := time.Date(2026, time.December, 28, 23, 37, 0, 0, est)
	f.app.SetClock(func() time.Time { return localNow })

	// Seed a backup with an audit entry recorded in UTC at 2026-12-29T04:37:00Z (= 2026-12-28 23:37 EST).
	dsJSON := `{"schemaVersion":3,"accounts":[],"transactions":[],"auditEntries":[{"id":"a1","at":"2026-12-29T04:37:00Z","command":"test"}]}`
	env := `{"schemaVersion":1,"datasets":[` + strconv.Quote(dsJSON) + `],"workspaceRegistry":"{\"workspaces\":[{\"id\":\"default\",\"name\":\"Household\"}],\"activeId\":\"default\"}"}`
	in := f.read(t, []byte(env), "")
	if got := in.Made.Format(time.DateOnly); got != "2026-12-28" {
		t.Errorf("Incoming.Made = %v (%s), want 2026-12-28", in.Made, got)
	}
	// Accept and verify Restored.Made preserves the exact UTC instant so converting In(EST) stays 2026-12-28 (not Dec 27!).
	must(t, with(f.Accept, in.ID))
	raw, _ := f.app.GetSettingKV("cashflux:restored")
	note := settings.RestoredSince(nil, map[string]string{"cashflux:restored": raw})
	if note.Made.IsZero() {
		t.Fatalf("Restored.Made is zero (raw=%q)", raw)
	}
	if got := note.Made.In(est).Format(time.DateOnly); got != "2026-12-28" {
		t.Errorf("Restored.Made.In(EST) = %v (%s), want 2026-12-28", note.Made, got)
	}
	if !note.Made.Equal(time.Date(2026, time.December, 29, 4, 37, 0, 0, time.UTC)) {
		t.Errorf("Restored.Made = %v, want exact instant 2026-12-29T04:37:00Z", note.Made)
	}

	// CopyFile filename also uses the household's local timezone for UTC copy timestamps.
	f.drawer.values["cashflux:checkpoints"] = `[{"id":"cp-utc","at":"2026-12-29T04:37:00Z","label":"Import","size":2}]`
	f.drawer.values["cashflux:checkpoint-data:cp-utc"] = dsJSON
	cf, err := f.CopyFile(ctx, "cp-utc")
	ok(t, err)
	if cf.Name != "cashflux-copy-2026-12-28.json" {
		t.Errorf("CopyFile name = %q, want cashflux-copy-2026-12-28.json", cf.Name)
	}
}

// The list for a spreadsheet names accounts and categories. Their ids alone say nothing to a person.
func TestTheListForASpreadsheetHasNames(t *testing.T) {
	f := home(t)
	named := account("a-1")
	named.Name = "Everyday money"
	ok(t, f.app.PutAccount(named))
	ok(t, f.app.PutCategory(domain.Category{ID: "c-1", Name: "Food", Kind: domain.KindExpense}))
	ok(t, f.app.PutCategory(domain.Category{ID: "c-2", Name: "Bakery", ParentID: "c-1", Kind: domain.KindExpense}))
	ok(t, f.app.PutTransaction(domain.Transaction{ID: "t-1", AccountID: "a-1", CategoryID: "c-2", Desc: "Rolls",
		Date: time.Date(2026, 3, 13, 0, 0, 0, 0, time.UTC), Amount: money.New(-450, "USD")}))
	rows, err := csv.NewReader(bytes.NewReader(must(t, with(f.Export, settings.ExportTransactions)).Data)).ReadAll()
	ok(t, err)
	at := slices.IndexFunc(rows, func(row []string) bool { return row[0] == "t-1" })
	if at < 0 {
		t.Fatalf("the payment is not in %q", rows)
	}
	for column, want := range map[string]string{"amount": "-4.50", "account_name": "Everyday money", "category_name": "Bakery", "category_path": "Food / Bakery"} {
		if i := slices.Index(rows[0], column); i < 0 || rows[at][i] != want {
			t.Errorf("column %s is not %q in %q", column, want, rows[at])
		}
	}
}

func TestExportEmergencyOwnerName(t *testing.T) {
	for _, test := range []struct {
		name    string
		members []domain.Member
		want    string
	}{
		{
			name: "empty household",
		},
		{
			name: "owner not first",
			members: []domain.Member{
				{ID: "m-1", Name: "Mia", Role: domain.RoleViewer},
				{ID: "m-2", Name: "Ben", Role: domain.RoleAdmin},
				{ID: "m-3", Name: "Ana", Role: domain.RoleOwner},
			},
			want: "Ana",
		},
		{
			name: "legacy default owner not first",
			members: []domain.Member{
				{ID: "m-1", Name: "Ben"},
				{ID: "m-2", Name: "Ana", IsDefault: true},
			},
			want: "Ana",
		},
		{
			name: "no owner at all",
			members: []domain.Member{
				{ID: "m-1", Name: "Mia", Role: domain.RoleViewer},
				{ID: "m-2", Name: "Ben", Role: domain.RoleAdmin},
			},
			want: "Mia",
		},
		{
			name: "two owners",
			members: []domain.Member{
				{ID: "m-1", Name: "Mia", Role: domain.RoleViewer},
				{ID: "m-2", Name: "Ana", Role: domain.RoleOwner},
				{ID: "m-3", Name: "Dan", Role: domain.RoleOwner},
			},
			want: "Ana",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := home(t)
			for _, m := range test.members {
				ok(t, f.app.PutMember(m))
			}
			body := string(must(t, with(f.Export, settings.ExportEmergency)).Data)
			if test.want == "" {
				if strings.Contains(body, "Prepared for the family of ") {
					t.Errorf("empty household named an owner: %s", body)
				}
				return
			}
			if !strings.Contains(body, "Prepared for the family of "+test.want) {
				t.Errorf("got emergency pack without %q: %s", test.want, body)
			}
			for _, m := range test.members {
				if m.Name != test.want && strings.Contains(body, "Prepared for the family of "+m.Name) {
					t.Errorf("emergency pack named %q instead of %q", m.Name, test.want)
				}
			}
		})
	}
}
