// SPDX-License-Identifier: MIT

package device_test

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
)

type deviceStateSnapshot struct {
	drawer  map[string]string
	dataset []byte
	kv      map[string]string
	skv     map[string]string
}

func captureDeviceState(t *testing.T, app *appstate.App, dr *drawer) deviceStateSnapshot {
	t.Helper()
	ds, err := app.Store().Snapshot()
	ok(t, err)
	raw, err := store.Export(ds)
	ok(t, err)
	return deviceStateSnapshot{
		drawer:  maps.Clone(dr.values),
		dataset: raw,
		kv:      maps.Clone(ds.KV),
		skv:     maps.Clone(ds.SettingsKV),
	}
}

func assertDeviceStateEqual(t *testing.T, label string, before, after deviceStateSnapshot) {
	t.Helper()
	if !maps.Equal(before.drawer, after.drawer) {
		t.Errorf("%s changed drawer:\nbefore=%v\nafter=%v", label, before.drawer, after.drawer)
	}
	if !bytes.Equal(before.dataset, after.dataset) {
		t.Errorf("%s changed dataset", label)
	}
	if !maps.Equal(before.kv, after.kv) {
		t.Errorf("%s changed KV", label)
	}
	if !maps.Equal(before.skv, after.skv) {
		t.Errorf("%s changed SettingsKV", label)
	}
}

func cutOffsets(n int) []int {
	if n <= 0 {
		return []int{0}
	}
	seen := map[int]bool{}
	var out []int
	add := func(i int) {
		if i >= 0 && i < n && !seen[i] {
			seen[i] = true
			out = append(out, i)
		}
	}
	for _, fixed := range []int{0, 1, 2, 15, 16, 17, 59, 60, 63, 64, n - 17, n - 16, n - 2, n - 1} {
		add(fixed)
	}
	const steps = 24
	for i := 1; i < steps; i++ {
		add((n * i) / steps)
	}
	slices.Sort(out)
	return out
}

func flipOffsets(data []byte) []int {
	n := len(data)
	if n == 0 {
		return nil
	}
	seen := map[int]bool{}
	var out []int
	add := func(i int) {
		if i >= 0 && i < n && !seen[i] {
			seen[i] = true
			out = append(out, i)
		}
	}
	for _, fixed := range []int{0, 1, 15, 16, 60, 63, n - 17, n - 16, n - 2, n - 1} {
		add(fixed)
	}
	const steps = 32
	for i := 1; i < steps; i++ {
		add((n * i) / steps)
	}
	// Also sample structural JSON characters spread across the file.
	var structural []int
	for i, b := range data {
		switch b {
		case '{', '}', '[', ']', ':', ',', '"':
			structural = append(structural, i)
		}
	}
	if len(structural) > 24 {
		for i := range 24 {
			add(structural[(len(structural)*i)/24])
		}
	} else {
		for _, i := range structural {
			add(i)
		}
	}
	slices.Sort(out)
	return out
}

func encryptedFlipOffsets(data []byte) []int {
	var out []int
	inStr, escaped := false, false
	for i, b := range data {
		if escaped {
			escaped = false
			continue
		}
		if b == '\\' && inStr {
			escaped = true
			continue
		}
		if b == '"' {
			inStr = !inStr
			continue
		}
		if !inStr && strings.ContainsRune("{}[]:,", rune(b)) {
			out = append(out, i)
		}
	}
	// Sample inside each envelope value field so salt, iv, and cipher tags are
	// checked without running dozens of full PBKDF2 derivations.
	for _, key := range []string{`"salt":"`, `"iv":"`, `"cipher":"`} {
		idx := bytes.Index(data, []byte(key))
		if idx < 0 {
			continue
		}
		start := idx + len(key)
		end := bytes.IndexByte(data[start:], '"')
		if end <= 0 {
			continue
		}
		out = append(out, start)
		if end > 2 {
			out = append(out, start+end/2, start+end-1)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func safeRead(dev *device.Device, ctx context.Context, name string, data []byte, pass string) (in settings.Incoming, err error, panicked any) {
	defer func() {
		if r := recover(); r != nil {
			panicked = r
		}
	}()
	in, err = dev.Read(ctx, name, data, pass)
	return in, err, nil
}

// TestDamagedFilesLeaveDeviceUnchanged cuts and modifies every importable
// format offered by Settings at many offsets and verifies the device state
// stays identical when a file is refused (or while reading any candidate).
func TestDamagedFilesLeaveDeviceUnchanged(t *testing.T) {
	ctx := t.Context()
	const passphrase = "correct horse battery staple"

	// Build source files from a populated two-workspace device.
	srcApp, err := appstate.New(io.Discard, false)
	ok(t, err)
	srcDS := store.EmptyDataset()
	srcDS.Accounts = []domain.Account{{
		ID: "src-acc", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: money.New(250000, "USD"),
	}}
	srcDS.Transactions = []domain.Transaction{{
		ID: "src-tx", AccountID: "src-acc", Desc: "Market", Date: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(-4200, "USD"),
	}}
	srcDS.Settings.BaseCurrency = "USD"
	srcDS.SettingsKV = map[string]string{
		themeKeyName: `{"accent":"#2e8b57"}`,
		lookKeyName:  `{"theme":"standard"}`,
	}
	ok(t, srcApp.Store().Load(srcDS))
	srcDr := &drawer{values: map[string]string{}}
	src := device.New(srcApp, device.Options{Drawer: srcDr, Observers: []kernel.Observer{&counter{}}, Version: "1.2.0"})
	ok(t, src.AddBook(ctx, "shop", "Shop"))
	ok(t, srcApp.SetSettingKV("cashflux:baseCurrency", "USD"))
	ok(t, src.OpenBook(ctx, "default"))

	formats := []struct {
		name         string
		fileName     string
		data         []byte
		pass         string
		isJSON       bool
		isEncrypted  bool
		isSQLite     bool
		rejectAccept bool // valid CSV/OFX/QIF reads as IncomingTransactions, refused by Accept
	}{
		{name: "household-json", fileName: "household.json", data: must(t, with(src.Export, settings.ExportJSON)).Data, isJSON: true},
		{name: "household-sqlite", fileName: "household.sqlite", data: must(t, with(src.Export, settings.ExportSQLite)).Data, isSQLite: true},
		{name: "backup-plain", fileName: "backup.json", data: must(t, with(src.Backup, "")).Data, isJSON: true},
		{name: "backup-encrypted", fileName: "backup.cfbak", data: must(t, with(src.Backup, passphrase)).Data, pass: passphrase, isEncrypted: true},
		{name: "workspace-json", fileName: "workspace.json", data: must(t, with(src.BookFile, "shop")).Data, isJSON: true},
		{name: "look-json", fileName: "look.json", data: must(t, with(src.Export, settings.ExportLook)).Data, isJSON: true},
		{name: "texts-json", fileName: "texts.json", data: []byte(`{"es":{"nav.home":"Inicio","nav.bills":"Facturas","settings.title":"Ajustes"}}`), isJSON: true},
		{name: "transactions-csv", fileName: "tx.csv", data: must(t, with(src.Export, settings.ExportTransactions)).Data, rejectAccept: true},
	}

	for _, f := range formats {
		t.Run(f.name, func(t *testing.T) {
			dev := home(t)
			before := captureDeviceState(t, dev.app, dev.drawer)

			if f.rejectAccept {
				in, err, pan := safeRead(dev.Device, ctx, f.fileName, f.data, "")
				if pan != nil {
					t.Fatalf("Read panicked on valid %s: %v", f.name, pan)
				}
				if err != nil {
					t.Fatalf("Read(%s) = %v", f.name, err)
				}
				if _, err := dev.Accept(ctx, in.ID); err == nil {
					t.Fatalf("Accept(%s) succeeded, want error", f.name)
				}
				assertDeviceStateEqual(t, f.name+"(accept)", before, captureDeviceState(t, dev.app, dev.drawer))
			}

			trimmedLen := len(f.data)
			if f.isJSON {
				trimmedLen = len(bytes.TrimRight(f.data, " \t\r\n"))
			}
			for _, cut := range cutOffsets(trimmedLen) {
				in, err, pan := safeRead(dev.Device, ctx, f.fileName, f.data[:cut], f.pass)
				if pan != nil {
					t.Fatalf("cut %d panicked: %v", cut, pan)
				}
				if !f.rejectAccept && err == nil {
					t.Errorf("cut %d/%d accepted as %+v", cut, trimmedLen, in.Kind)
				}
				if err != nil {
					assertDeviceStateEqual(t, f.name+" cut", before, captureDeviceState(t, dev.app, dev.drawer))
				}
			}

			flips := flipOffsets(f.data)
			if f.isEncrypted {
				flips = encryptedFlipOffsets(f.data)
			}
			for _, pos := range flips {
				damaged := bytes.Clone(f.data)
				damaged[pos] ^= 0xFF
				_, err, pan := safeRead(dev.Device, ctx, f.fileName, damaged, f.pass)
				if pan != nil {
					t.Fatalf("flip at %d panicked: %v", pos, pan)
				}
				if f.isEncrypted && err == nil {
					t.Errorf("encrypted backup flip at %d/%d was accepted", pos, len(f.data))
				}
				if f.isSQLite && (pos < 18 || (pos >= 28 && pos < 32) || (pos >= 60 && pos < 64)) && err == nil {
					t.Errorf("SQLite header flip at %d was accepted", pos)
				}
				if f.isSQLite && pos == 60 {
					var refused *kernel.InvalidError
					if !errors.As(err, &refused) || !slices.ContainsFunc(refused.Problems, func(p kernel.Problem) bool {
						return p.Code == settings.ProblemDamaged
					}) {
						t.Errorf("SQLite header flip at 60 err = %v, want %s", err, settings.ProblemDamaged)
					}
				}
				assertDeviceStateEqual(t, f.name+" flip", before, captureDeviceState(t, dev.app, dev.drawer))
			}
			if f.isSQLite {
				for _, high := range [][4]byte{{0x80, 0x00, 0x00, 0x00}, {0xFF, 0xFF, 0xFF, 0xFF}} {
					damaged := bytes.Clone(f.data)
					copy(damaged[60:64], high[:])
					_, err, pan := safeRead(dev.Device, ctx, f.fileName, damaged, f.pass)
					if pan != nil {
						t.Fatalf("SQLite user_version %x panicked: %v", high, pan)
					}
					var refused *kernel.InvalidError
					if !errors.As(err, &refused) || !slices.ContainsFunc(refused.Problems, func(p kernel.Problem) bool {
						return p.Code == settings.ProblemDamaged
					}) {
						t.Errorf("SQLite user_version %x err = %v, want %s", high, err, settings.ProblemDamaged)
					}
					assertDeviceStateEqual(t, f.name+" user_version", before, captureDeviceState(t, dev.app, dev.drawer))
				}
			}
		})
	}
}

const (
	themeKeyName = "cashflux:theme"
	lookKeyName  = "cashflux:look"
)

type markerAIService struct {
	acceptKeys map[string]bool
}

func (s *markerAIService) Models(_ context.Context, to device.Access) ([]string, error) {
	if !s.acceptKeys[to.Key] {
		return nil, device.ErrKeyRefused
	}
	return []string{"model-a"}, nil
}

func (s *markerAIService) TryJev(_ context.Context, key string) error {
	if !s.acceptKeys[key] {
		return device.ErrKeyRefused
	}
	return nil
}

func (s *markerAIService) Search(_ context.Context, to device.Access, _ string) (string, error) {
	return to.Model, nil
}

func openTestSealedBackup(t *testing.T, data []byte, passphrase string) []byte {
	t.Helper()
	env, ok := cryptobox.Parse(data)
	if !ok {
		t.Fatal("encrypted backup failed cryptobox.Parse")
	}
	salt, err := base64.StdEncoding.DecodeString(env.Salt)
	if err != nil {
		t.Fatal(err)
	}
	iv, err := base64.StdEncoding.DecodeString(env.IV)
	if err != nil {
		t.Fatal(err)
	}
	ct, err := base64.StdEncoding.DecodeString(env.Cipher)
	if err != nil {
		t.Fatal(err)
	}
	key, err := pbkdf2.Key(sha256.New, passphrase, salt, cryptobox.PBKDF2Iterations, 32)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := gcm.Open(nil, iv, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	return plain
}

// TestNoSecretsInAnyExport places unique marker values in every secret field,
// key store entry, in-memory AI/Jev key, backup passphrase, and error log entry,
// then verifies none of those markers appear in any export produced by Settings.
func TestNoSecretsInAnyExport(t *testing.T) {
	ctx := t.Context()
	const (
		aiKeyMarker      = "sk-CF442-DEV-AIKEY-9911"
		jevKeyMarker     = "CF442-DEV-JEVKEY-9922"
		passphraseMarker = "CF442-BACKUP-PASSPHRASE-9933"
		aiAddrMarker     = "https://cf442-ai.example.test/v1"
		logKeyMarker     = "CF442LOGAPIKEY9944"
		logBearerMarker  = "CF442LOGBEARER9955"
		logJWTMarker     = "CF442LOGJWT9966"
		logTokenMarker   = "CF442LOGTOKEN9977"
		logParamMarker   = "CF442LOGPARAM9988"
	)

	var markers []string
	addMarker := func(m string) string {
		markers = append(markers, m)
		return m
	}

	ds := store.EmptyDataset()
	ds.Accounts = []domain.Account{{
		ID: "a1", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: money.New(10000, "USD"),
	}}
	ds.Transactions = []domain.Transaction{{
		ID: "t1", AccountID: "a1", Desc: "Rent", Date: time.Date(2026, 4, 2, 0, 0, 0, 0, time.UTC), Amount: money.New(-1500, "USD"),
	}}
	ds.Settings.BaseCurrency = "USD"
	ds.Settings.OpenAIKey = addMarker("CF442-SET-OPENAIKEY")
	ds.Settings.OpenAIBaseURL = addMarker(aiAddrMarker)

	prefsObj := map[string]any{"theme": "dark"}
	for _, name := range prefs.Credentials() {
		prefsObj[name] = addMarker("CF442-PREF-" + name)
	}
	prefsRaw, err := json.Marshal(prefsObj)
	ok(t, err)

	ds.KV = map[string]string{prefs.StorageKey: string(prefsRaw)}
	ds.SettingsKV = map[string]string{
		prefs.StorageKey: string(prefsRaw),
		themeKeyName:     `{"accent":"#2e8b57"}`,
		lookKeyName:      `{"theme":"standard"}`,
	}

	dr := &drawer{values: map[string]string{}}
	for _, name := range appstate.OwnNames() {
		m := addMarker("CF442-OWN-" + name)
		ds.KV[name] = m
		ds.SettingsKV[name] = m
		dr.values[name] = m
	}
	for _, prefix := range appstate.OwnGroups() {
		k := prefix + "cf442"
		m := addMarker("CF442-GRP-" + k)
		ds.KV[k] = m
		ds.SettingsKV[k] = m
		dr.values[k] = m
	}
	for _, entry := range atrest.Catalog() {
		if entry.Class != atrest.ShouldNotPersist {
			continue
		}
		k := "cashflux:" + strings.TrimSuffix(entry.Key, "*")
		if strings.HasSuffix(k, ":") {
			k += "cf442"
		}
		m := addMarker("CF442-SNP-" + k)
		ds.KV[k] = m
		ds.SettingsKV[k] = m
		dr.values[k] = m
	}

	addMarker(aiKeyMarker)
	addMarker(jevKeyMarker)
	addMarker(passphraseMarker)
	addMarker(logKeyMarker)
	addMarker(logBearerMarker)
	addMarker(logJWTMarker)
	addMarker(logTokenMarker)
	addMarker(logParamMarker)

	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	ok(t, app.Store().Load(ds))
	app.Log().Error("request failed sk-" + logKeyMarker + " Bearer " + logBearerMarker + " eyJ" + logJWTMarker + " token " + logTokenMarker + " key " + logParamMarker)

	aiSvc := &markerAIService{acceptKeys: map[string]bool{aiKeyMarker: true, jevKeyMarker: true}}
	dev := device.New(app, device.Options{
		Drawer:    dr,
		Observers: []kernel.Observer{&counter{}},
		AI:        aiSvc,
		Texts:     func() ([]byte, error) { return []byte(`{"es":{"nav.home":"Inicio"}}`), nil },
		Version:   "1.2.0",
	})
	ok(t, dev.SetKey(ctx, settings.KeyDraft{Key: aiKeyMarker, Remember: true}))
	ok(t, dev.SetJevKey(ctx, jevKeyMarker))

	// Create a second workspace (so both open and closed BookFile paths are tested) and a copy.
	ok(t, dev.AddBook(ctx, "boat", "Boat"))
	ok(t, app.Store().Load(ds))
	ok(t, dev.OpenBook(ctx, "default"))
	copied := must(t, dev.StartSample)

	encBackup := must(t, with(dev.Backup, passphraseMarker)).Data
	decBackup := openTestSealedBackup(t, encBackup, passphraseMarker)
	syncBytes, err := dev.ExportForSync("default")
	ok(t, err)

	exports := map[string][]byte{
		"Backup(plain)":      must(t, with(dev.Backup, "")).Data,
		"Backup(enc-raw)":    encBackup,
		"Backup(enc-plain)":  decBackup,
		"BookFile(open)":     must(t, with(dev.BookFile, "default")).Data,
		"BookFile(closed)":   must(t, with(dev.BookFile, "boat")).Data,
		"CopyFile":           must(t, with(dev.CopyFile, copied.ID)).Data,
		"ExportJSON":         must(t, with(dev.Export, settings.ExportJSON)).Data,
		"ExportSQLite":       must(t, with(dev.Export, settings.ExportSQLite)).Data,
		"ExportTransactions": must(t, with(dev.Export, settings.ExportTransactions)).Data,
		"ExportEmergency":    must(t, with(dev.Export, settings.ExportEmergency)).Data,
		"ExportLook":         must(t, with(dev.Export, settings.ExportLook)).Data,
		"ExportTexts":        must(t, with(dev.Export, settings.ExportTexts)).Data,
		"ExportLog":          must(t, with(dev.Export, settings.ExportLog)).Data,
		"ExportForSync":      syncBytes,
	}

	for name, data := range exports {
		for _, m := range markers {
			if bytes.Contains(data, []byte(m)) {
				t.Errorf("%s contained secret marker %q", name, m)
			}
		}
		if name == "ExportSQLite" {
			gotDS, err := store.ImportSQLiteFile(data)
			ok(t, err)
			decoded, err := store.Export(gotDS)
			ok(t, err)
			for _, m := range markers {
				if bytes.Contains(decoded, []byte(m)) {
					t.Errorf("%s(decoded) contained secret marker %q", name, m)
				}
			}
		}
	}
}
