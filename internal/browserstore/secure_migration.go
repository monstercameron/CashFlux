//go:build js && wasm

package browserstore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/aicred"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/keyring"
)

var secureInitWaitLimit = 90 * time.Second

func initializeSecureBounded() error {
	slog.Info("protected storage boot stage", "stage", "key and migration verification", "status", "started")
	var gate sync.Mutex
	abandoned := false
	done := make(chan error, 1)
	go func() {
		done <- initializeSecureGuarded(&gate, &abandoned)
	}()
	timer := time.NewTimer(secureInitWaitLimit)
	defer timer.Stop()
	select {
	case err := <-done:
		slog.Info("protected storage boot stage", "stage", "key and migration verification", "status", "complete", "error", err)
		return err
	case <-timer.C:
		gate.Lock()
		abandoned = true
		gate.Unlock()
		return fmt.Errorf("protected storage key/migration verification did not finish within %s; saved records were kept", secureInitWaitLimit)
	}
}

func initializeSecure() error {
	var gate sync.Mutex
	abandoned := false
	return initializeSecureGuarded(&gate, &abandoned)
}

func initializeSecureGuarded(gate *sync.Mutex, abandoned *bool) error {
	isAbandoned := func() bool {
		gate.Lock()
		defer gate.Unlock()
		return *abandoned
	}
	// Include both databases' legacy values and staged encrypted migration copies
	// before allowing key creation. Missing key metadata must never replace keys.
	// Load the object store once in a single IndexedDB transaction and reuse the
	// snapshot across inspect, migration, and cache hydration.
	snapshot, err := (idbRecords{}).ReadAll()
	if err != nil || isAbandoned() {
		return err
	}
	slog.Info("protected storage boot stage", "stage", "inspect records", "records", len(snapshot))
	existing := false
	for key, value := range snapshot {
		if recoveryValueKey(strings.TrimPrefix(key, atrest.MigrationPrefix)) {
			// Opaque recovery data is evidence of an existing key.
			// Never create replacement keys after losing the live checkpoint.
			existing = true
			break
		}
		if atrest.IsSealed(value) {
			existing = true
			break
		}
	}
	legacy, err := legacyValues()
	if err != nil || isAbandoned() {
		return err
	}
	if !existing {
		for _, value := range legacy {
			if atrest.IsSealed(value) {
				existing = true
				break
			}
		}
	}
	keyStore, err := atrest.NewBrowserKeyStore(secureScope, secureWorkspace)
	if err != nil {
		return err
	}
	if isAbandoned() {
		keyStore.Close()
		return nil
	}
	keys, openErr := atrest.OpenKeyService(keyStore, secureScope, secureWorkspace, existing)
	gate.Lock()
	if *abandoned {
		gate.Unlock()
		if keys != nil {
			keys.Lock()
		}
		keyStore.Close()
		return nil
	}
	if secureKeys != nil {
		secureKeys.Lock()
		secureKeys = nil
	}
	if secureKeyStore != nil {
		secureKeyStore.Close()
		secureKeyStore = nil
	}
	secureKeyStore, secureKeys = keyStore, keys
	gate.Unlock()
	// Retain a non-nil service on recovery errors, for explicit recovery UI.
	if openErr != nil {
		return openErr
	}
	if secureKeys.State().AppLock {
		if isAbandoned() {
			return nil
		}
		secureLocked = true
		return atrest.ErrLocked
	}
	if isAbandoned() {
		return nil
	}
	return finishSecureMigrationGuarded(snapshot, legacy, gate, abandoned)
}

func finishSecureMigration() error {
	snapshot, err := (idbRecords{}).ReadAll()
	if err != nil {
		return err
	}
	legacy, err := legacyValues()
	if err != nil {
		return err
	}
	return finishSecureMigrationGuarded(snapshot, legacy, nil, nil)
}

// datasetRecoverableKeys and datasetRecoverablePrefixes name the exact
// household records whose readers handle per-record errors through GetSecure or
// ReadSecureSnapshotContext and can recover from backup or quarantine. Every
// other damaged record continues to fail InitError() so callers reading via
// Get/GetString show the recovery page instead of panicking.
var datasetRecoverableKeys = []string{
	"cashflux:dataset",
	"cashflux:dataset:head",
	"cashflux:dataset:checkpoint-backup",
}

var datasetRecoverablePrefixes = []string{
	"cashflux:dataset:record:",
}

// IsolatableDamagedRecord reports whether key belongs to the household dataset
// group whose readers handle per-record read errors explicitly.
func IsolatableDamagedRecord(key string) bool {
	for _, exact := range datasetRecoverableKeys {
		if key == exact {
			return true
		}
	}
	for _, prefix := range datasetRecoverablePrefixes {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

// isRecordDamageError reports whether err is damage on one sealed record rather
// than a newer envelope version, a missing, wrong, locked, or changed key, or a
// storage-wide failure.
func isRecordDamageError(err error) bool {
	if errors.Is(err, atrest.ErrUnsupportedEnvelopeVersion) ||
		errors.Is(err, atrest.ErrNewer) ||
		errors.Is(err, atrest.ErrKeyMismatch) ||
		errors.Is(err, atrest.ErrLocked) ||
		errors.Is(err, atrest.ErrKeyStateChanged) ||
		errors.Is(err, atrest.ErrRecoveryRequired) ||
		errors.Is(err, atrest.ErrMissingDeviceKey) ||
		errors.Is(err, atrest.ErrInvalidKeyState) ||
		errors.Is(err, atrest.ErrPlaintextRecord) ||
		errors.Is(err, atrest.ErrPersistenceForbidden) ||
		errors.Is(err, atrest.ErrRecordChanged) ||
		errors.Is(err, keyring.ErrInvalidKey) ||
		errors.Is(err, keyring.ErrUnwrapFailed) {
		return false
	}
	return errors.Is(err, atrest.ErrInvalidStoredValue) ||
		errors.Is(err, atrest.ErrInvalidEnvelope) ||
		errors.Is(err, keyring.ErrAuthenticationFailed)
}

// inspectSealedActiveRecords checks already-sealed active records that have no
// pending migration stage before any boot write occurs. Key or storage-wide
// errors abort boot without writing; per-record damage is isolated so the
// damaged bytes stay untouched for backup repair or explicit recovery.
func inspectSealedActiveRecords(snapshot map[string]string) (map[string]string, map[string]error, error) {
	decoded := map[string]string{}
	damaged := map[string]error{}
	sliceStart := time.Now()
	for key, encoded := range snapshot {
		if time.Since(sliceStart) >= 12*time.Millisecond {
			time.Sleep(time.Millisecond)
			sliceStart = time.Now()
		}
		if recoveryValueKey(key) || strings.HasPrefix(key, atrest.MigrationPrefix) {
			continue
		}
		if atrest.Classify(key) != atrest.MustEncrypt || !atrest.IsSealed(encoded) {
			continue
		}
		if _, staged := snapshot[atrest.MigrationPrefix+key]; staged {
			continue
		}
		value, err := decodeSecureRecord(key, encoded)
		if err != nil {
			if IsolatableDamagedRecord(key) && isRecordDamageError(err) {
				damaged[key] = &RecordError{Key: key, Err: err}
				continue
			}
			return nil, nil, &RecordError{Key: key, Err: err}
		}
		decoded[key] = value
	}
	return decoded, damaged, nil
}

func finishSecureMigrationGuarded(snapshot, legacy map[string]string, gate *sync.Mutex, abandoned *bool) error {
	isAbandoned := func() bool {
		if gate == nil || abandoned == nil {
			return false
		}
		gate.Lock()
		defer gate.Unlock()
		return *abandoned
	}
	if isAbandoned() {
		return context.DeadlineExceeded
	}
	decoded, damaged, err := inspectSealedActiveRecords(snapshot)
	if err != nil || isAbandoned() {
		return err
	}
	keys := make([]string, 0, len(snapshot))
	for k := range snapshot {
		keys = append(keys, k)
	}
	slog.Info("protected storage boot stage", "stage", "migrate records", "records", len(keys))
	active := storage()
	boot := &bootRecords{snapshot: snapshot, skip: damaged, abandoned: isAbandoned}
	active.Backend = boot
	migratedKeys, err = active.Migrate()
	if err != nil || isAbandoned() {
		return err
	}
	if err := migrateTransientKeys(boot, keys); err != nil || isAbandoned() {
		return err
	}
	if err := importLegacyValues(legacy, isAbandoned); err != nil || isAbandoned() {
		return err
	}
	slog.Info("protected storage boot stage", "stage", "load authenticated cache")
	if !boot.dirty && len(legacy) == 0 {
		return loadSecureCacheGuarded(snapshot, decoded, damaged, gate, abandoned)
	}
	return loadSecureCacheWithGate(gate, abandoned)
}

func loadSecureCache() error {
	return loadSecureCacheWithGate(nil, nil)
}

func loadSecureCacheWithGate(gate *sync.Mutex, abandoned *bool) error {
	if gate != nil && abandoned != nil {
		gate.Lock()
		stop := *abandoned
		gate.Unlock()
		if stop {
			return context.DeadlineExceeded
		}
	}
	snapshot, err := (idbRecords{}).ReadAll()
	if err != nil {
		return err
	}
	return loadSecureCacheGuarded(snapshot, nil, nil, gate, abandoned)
}

func loadSecureCacheGuarded(snapshot, predecoded map[string]string, predamaged map[string]error, gate *sync.Mutex, abandoned *bool) error {
	values := map[string]string{}
	deferred := map[string]bool{}
	failed := map[string]error{}
	sliceStart := time.Now()
	for key, encoded := range snapshot {
		if time.Since(sliceStart) >= 12*time.Millisecond {
			time.Sleep(time.Millisecond)
			sliceStart = time.Now()
		}
		if recoveryValueKey(key) {
			deferred[key] = true
			continue
		}
		if strings.HasPrefix(key, atrest.MigrationPrefix) {
			continue
		}
		if err, bad := predamaged[key]; bad {
			failed[key] = err
			continue
		}
		if value, ok := predecoded[key]; ok {
			values[key] = value
			continue
		}
		value, err := decodeSecureRecord(key, encoded)
		if err != nil {
			if IsolatableDamagedRecord(key) && atrest.Classify(key) == atrest.MustEncrypt && atrest.IsSealed(encoded) && isRecordDamageError(err) {
				failed[key] = &RecordError{Key: key, Err: err}
				continue
			}
			return &RecordError{Key: key, Err: err}
		}
		values[key] = value
	}
	if gate != nil && abandoned != nil {
		gate.Lock()
		defer gate.Unlock()
		if *abandoned {
			return context.DeadlineExceeded
		}
	}
	mu.Lock()
	for key, value := range cache {
		if atrest.Classify(key) == atrest.ShouldNotPersist {
			values[key] = value
		}
	}
	cache = values
	deferredKeys = deferred
	readErrors = failed
	mu.Unlock()
	slog.Info("protected storage boot stage", "stage", "load authenticated cache", "status", "complete", "records", len(values), "deferred", len(deferred), "unreadable", len(failed))
	return nil
}

// bootRecords leaves recovery originals, damaged sealed records, and staged
// migrations untouched until explicitly opened, and serves Reads from a single
// preloaded ReadAll snapshot so Migrate() never opens thousands of per-key
// IndexedDB transactions.
type bootRecords struct {
	idbRecords
	snapshot  map[string]string
	skip      map[string]error
	dirty     bool
	abandoned func() bool
}

func (b *bootRecords) Keys() ([]string, error) {
	if b.snapshot != nil {
		active := make([]string, 0, len(b.snapshot))
		for key := range b.snapshot {
			base := strings.TrimPrefix(key, atrest.MigrationPrefix)
			if !recoveryValueKey(base) && b.skip[base] == nil {
				active = append(active, key)
			}
		}
		return active, nil
	}
	keys, err := (idbRecords{}).Keys()
	active := keys[:0]
	for _, key := range keys {
		base := strings.TrimPrefix(key, atrest.MigrationPrefix)
		if !recoveryValueKey(base) && b.skip[base] == nil {
			active = append(active, key)
		}
	}
	return active, err
}

func (b *bootRecords) Read(key string) (string, bool, error) {
	if b.snapshot != nil {
		v, ok := b.snapshot[key]
		return v, ok, nil
	}
	return b.idbRecords.Read(key)
}

func (b *bootRecords) Replace(key, value string, expected *string) error {
	if b.abandoned != nil && b.abandoned() {
		return context.DeadlineExceeded
	}
	if err := b.idbRecords.Replace(key, value, expected); err != nil {
		return err
	}
	b.dirty = true
	if b.snapshot != nil {
		b.snapshot[key] = value
	}
	return nil
}

func (b *bootRecords) Delete(key string, expected *string) error {
	if b.abandoned != nil && b.abandoned() {
		return context.DeadlineExceeded
	}
	if err := b.idbRecords.Delete(key, expected); err != nil {
		return err
	}
	b.dirty = true
	if b.snapshot != nil {
		delete(b.snapshot, key)
	}
	return nil
}

func legacyValues() (values map[string]string, err error) {
	values = map[string]string{}
	if idbName != "cashflux-kv" {
		return values, nil
	}
	defer func() {
		if r := recover(); r != nil {
			err = jsPanicError("read legacy browser storage", r)
		}
	}()
	ls := js.Global().Get("localStorage")
	if !ls.Truthy() {
		return values, nil
	}
	for i := 0; i < ls.Get("length").Int(); i++ {
		key := ls.Call("key", i).String()
		if strings.HasPrefix(key, keyPrefix) {
			values[key] = ls.Call("getItem", key).String()
		}
	}
	return values, nil
}

func importLegacyValues(values map[string]string, isAbandoned func() bool) error {
	for key, value := range values {
		if isAbandoned != nil && isAbandoned() {
			return context.DeadlineExceeded
		}
		if atrest.Classify(key) == atrest.ShouldNotPersist {
			if err := retainTransient(key, value); err != nil {
				return err
			}
		} else {
			stored, present, err := (idbRecords{}).Read(key)
			if err != nil {
				return err
			}
			if present {
				plain, err := storage().Decode(key, stored)
				if err != nil {
					return err
				}
				if plain != value {
					return fmt.Errorf("legacy copy differs for %q: %w", key, atrest.ErrRecordChanged)
				}
			} else {
				if atrest.IsSealed(value) {
					return atrest.ErrRecoveryRequired
				}
				if err := storage().Set(key, value); err != nil {
					return err
				}
				plain, have, err := storage().Get(key)
				if err != nil {
					return err
				}
				if !have || plain != value {
					return atrest.ErrRecordChanged
				}
				migratedKeys = append(migratedKeys, key)
			}
		}
		// The legacy source is deleted only after durable write and read-back.
		if err := removeLegacy(key, value); err != nil {
			return err
		}
	}
	return nil
}

func removeLegacy(key, expected string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = jsPanicError("remove verified legacy value", r)
		}
	}()
	ls := js.Global().Get("localStorage")
	if ls.Call("getItem", key).String() != expected {
		return atrest.ErrRecordChanged
	}
	ls.Call("removeItem", key)
	return nil
}

// migrateTransientKeys takes values that belong in memory off the disk. It works through records, so
// that what boot loads afterwards is without them too.
func migrateTransientKeys(records atrest.RecordBackend, keys []string) error {
	for _, key := range keys {
		if atrest.Classify(key) != atrest.ShouldNotPersist {
			continue
		}
		value, present, err := records.Read(key)
		if err != nil {
			return err
		}
		if !present {
			continue
		}
		if err := retainTransient(key, value); err != nil {
			return err
		}
		if err := records.Delete(key, &value); err != nil {
			return err
		}
	}
	return nil
}

func retainTransient(key, value string) error {
	// Preserve a remembered legacy OpenAI credential durably in the approved
	// encrypted record BEFORE deleting the raw credential migration source.
	if key == "cashflux:openai-key" && strings.TrimSpace(value) != "" {
		const target = "cashflux:cred:openai"
		raw, present, err := storage().Get(target)
		if err != nil {
			return err
		}
		if present {
			record, err := aicred.Parse([]byte(raw))
			if err != nil {
				return err
			}
			if record.Key != strings.TrimSpace(value) {
				return atrest.ErrRecordChanged
			}
		} else {
			record, err := aicred.New(strings.TrimSpace(value), "", true)
			if err != nil {
				return err
			}
			raw, err := aicred.Marshal(record)
			if err != nil {
				return err
			}
			if err := storage().Set(target, string(raw)); err != nil {
				return err
			}
			verified, have, err := storage().Get(target)
			if err != nil {
				return err
			}
			if !have || verified != string(raw) {
				return atrest.ErrRecordChanged
			}
		}
	}
	SetMemory(key, value)
	return nil
}
