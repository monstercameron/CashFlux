// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/keyring"
	"github.com/monstercameron/CashFlux/internal/money"
)

var (
	errStaleEpoch   = errors.New("keyrotation model: stale key epoch")
	errKeyringCAS   = errors.New("keyrotation model: keyring version conflict")
	errKeyStillLive = errors.New("keyrotation model: cannot retire key still referenced by live server data")
	errUncommitted  = errors.New("keyrotation model: cannot retire active or uncommitted key")
)

const keyRotationPasscode = "household-rotation-passcode"

func keyRotationDeriver() keyring.PBKDF2Deriver {
	return keyring.PBKDF2Func(func(password string, salt []byte, iterations, keyLen int) ([]byte, error) {
		var out []byte
		for counter := byte(0); len(out) < keyLen; counter++ {
			h := sha256.New()
			fmt.Fprintf(h, "test-kr-pbkdf2\x00%s\x00%d\x00%d", password, iterations, counter)
			h.Write(salt)
			out = h.Sum(out)
		}
		return out[:keyLen], nil
	})
}

// epochEnvelope is the versioned ciphertext envelope carried inside BlobChange.Blob
// and PutSnapshotRequest.Blob, encrypted with real keyring.Seal / keyring.Open
// and keyring.AAD binding (scope, workspace, change/blob, epoch).
type epochEnvelope struct {
	Epoch      uint32        `json:"epoch"`
	KeyID      keyring.KeyID `json:"keyId"`
	Ciphertext []byte        `json:"ct"`
}

func decodeEpochEnvelope(blob []byte) (epochEnvelope, error) {
	var env epochEnvelope
	if err := json.Unmarshal(blob, &env); err != nil {
		return epochEnvelope{}, fmt.Errorf("decode epoch envelope: %w", err)
	}
	if env.Epoch == 0 || env.KeyID.IsZero() || len(env.Ciphertext) == 0 {
		return epochEnvelope{}, errors.New("incomplete epoch envelope")
	}
	return env, nil
}

// epochCipher implements syncengine.Cipher on top of real keyring.WorkspaceKey
// instances, sealing under the device's current active key and opening under
// any retained key version present in the device's unwrapped keyring.
type epochCipher struct {
	mu      sync.RWMutex
	scope   keyring.Scope
	wsID    string
	current *keyring.WorkspaceKey
	keys    map[uint32]*keyring.WorkspaceKey
}

func (c *epochCipher) Ready() error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.current == nil || c.current.Destroyed() {
		return ErrDatasetLocked
	}
	return nil
}

func (c *epochCipher) Encrypt(_ context.Context, plain []byte) ([]byte, error) {
	c.mu.RLock()
	wk := c.current
	c.mu.RUnlock()
	if wk == nil || wk.Destroyed() {
		return nil, ErrDatasetLocked
	}
	dk, err := wk.DataKey()
	if err != nil {
		return nil, err
	}
	aad := keyring.AAD(c.scope, c.wsID, "v2-blob", wk.Version())
	ct, err := keyring.Seal(dk, aad, plain)
	if err != nil {
		return nil, err
	}
	return json.Marshal(epochEnvelope{
		Epoch:      wk.Version(),
		KeyID:      wk.KeyID(),
		Ciphertext: ct,
	})
}

func (c *epochCipher) Decrypt(_ context.Context, blob []byte) ([]byte, error) {
	env, err := decodeEpochEnvelope(blob)
	if err != nil {
		return nil, err
	}
	c.mu.RLock()
	wk := c.keys[env.Epoch]
	c.mu.RUnlock()
	if wk == nil || wk.Destroyed() || wk.KeyID() != env.KeyID {
		return nil, ErrWrongPasscode
	}
	dk, err := wk.DataKey()
	if err != nil {
		return nil, err
	}
	aad := keyring.AAD(c.scope, c.wsID, "v2-blob", env.Epoch)
	return keyring.Open(dk, aad, env.Ciphertext)
}

func (c *epochCipher) currentEpoch() uint32 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.current == nil {
		return 0
	}
	return c.current.Version()
}

func (c *epochCipher) currentKeyID() keyring.KeyID {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.current == nil {
		return keyring.KeyID{}
	}
	return c.current.KeyID()
}

func (c *epochCipher) setKeys(current *keyring.WorkspaceKey, keys map[uint32]*keyring.WorkspaceKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	old := c.keys
	c.current = current
	c.keys = keys
	for _, wk := range old {
		if wk != nil && keys[wk.Version()] != wk {
			wk.Destroy()
		}
	}
}

func (c *epochCipher) destroyAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, wk := range c.keys {
		if wk != nil {
			wk.Destroy()
		}
	}
	c.current = nil
	c.keys = nil
}

// epochBlobServer wraps memBlobSyncServer with committed keyring envelope state,
// CAS-protected key rotation, epoch-checked appends/snapshots, and safe old-key
// retirement — directly modeling the server in formal/sync/KeyRotation.tla.
type epochBlobServer struct {
	*memBlobSyncServer
	mu               sync.Mutex
	wsID             string
	keyringBlob      []byte
	serverEpoch      uint32
	serverKeyID      keyring.KeyID
	logAtEpoch       map[int64]uint32 // ghost: serverEpoch at time seq was appended (atEpoch in KeyRotation.tla)
	snapAtEpoch      uint32           // ghost: serverEpoch at time snapshot was accepted
	staleRejected    int
	casRejected      int
	rotations        int
	retirements      int
	oldEpochLogReads int
}

func newEpochBlobServer(t *testing.T, wsID string) (*epochBlobServer, *keyring.Keyring, *keyring.WorkspaceKey) {
	t.Helper()
	wk, err := keyring.NewWorkspaceKey()
	if err != nil {
		t.Fatal(err)
	}
	kr, err := keyring.NewKeyring(wk)
	if err != nil {
		t.Fatal(err)
	}
	if err := kr.AddPasscodeWrap(wk, keyRotationPasscode, keyRotationDeriver()); err != nil {
		t.Fatal(err)
	}
	blob, err := kr.Marshal(wk)
	if err != nil {
		t.Fatal(err)
	}
	if !keyring.IsSealed(blob) {
		t.Fatal("initial keyring is not sealed")
	}
	return &epochBlobServer{
		memBlobSyncServer: newMemBlobSyncServer(),
		wsID:              wsID,
		keyringBlob:       blob,
		serverEpoch:       wk.Version(),
		serverKeyID:       wk.KeyID(),
		logAtEpoch:        map[int64]uint32{},
	}, kr, wk
}

// AppendChanges enforces CheckEpochMatch from formal/sync/KeyRotation.tla:
// a device holding a stale key epoch cannot append a mismatched-epoch batch.
func (s *epochBlobServer) AppendChanges(ctx context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	s.mu.Lock()
	curEpoch := s.serverEpoch
	curKeyID := s.serverKeyID
	s.mu.Unlock()

	for _, ch := range req.Changes {
		env, err := decodeEpochEnvelope(ch.Blob)
		if err != nil {
			return backendrpc.AppendChangesResponse{}, err
		}
		if env.Epoch != curEpoch || env.KeyID != curKeyID {
			s.mu.Lock()
			s.staleRejected++
			s.mu.Unlock()
			return backendrpc.AppendChangesResponse{}, errStaleEpoch
		}
	}
	resp, err := s.memBlobSyncServer.AppendChanges(ctx, req)
	if err == nil && !resp.Stale {
		s.mu.Lock()
		for _, seq := range resp.Seqs {
			if _, seen := s.logAtEpoch[seq]; !seen {
				s.logAtEpoch[seq] = curEpoch
			}
		}
		s.mu.Unlock()
	}
	return resp, err
}

// PutSnapshot enforces CheckEpochMatch from formal/sync/KeyRotation.tla:
// a stale-key device cannot overwrite the server snapshot with an older epoch.
func (s *epochBlobServer) PutSnapshot(ctx context.Context, req backendrpc.PutSnapshotRequest) (backendrpc.PutSnapshotResponse, error) {
	s.mu.Lock()
	curEpoch := s.serverEpoch
	curKeyID := s.serverKeyID
	s.mu.Unlock()

	env, err := decodeEpochEnvelope(req.Blob)
	if err != nil {
		return backendrpc.PutSnapshotResponse{}, err
	}
	if env.Epoch != curEpoch || env.KeyID != curKeyID {
		s.mu.Lock()
		s.staleRejected++
		s.mu.Unlock()
		return backendrpc.PutSnapshotResponse{}, errStaleEpoch
	}
	// Allow re-encrypting an existing CoversSeq under a newer epoch (matching PutSnapshot in KeyRotation.tla).
	s.memBlobSyncServer.mu.Lock()
	cur := s.memBlobSyncServer.snapshots[req.Workspace]
	head := s.memBlobSyncServer.head[req.Workspace]
	if req.CoversSeq <= 0 || req.CoversSeq > head || req.CoversSeq < cur.CoversSeq {
		s.memBlobSyncServer.mu.Unlock()
		return backendrpc.PutSnapshotResponse{Accepted: false}, nil
	}
	if cur.Found && req.CoversSeq == cur.CoversSeq {
		oldEnv, _ := decodeEpochEnvelope(cur.Blob)
		if oldEnv.Epoch >= env.Epoch {
			s.memBlobSyncServer.mu.Unlock()
			return backendrpc.PutSnapshotResponse{Accepted: false}, nil
		}
	}
	s.memBlobSyncServer.snapshots[req.Workspace] = backendrpc.GetSnapshotResponse{
		Found:     true,
		CoversSeq: req.CoversSeq,
		Blob:      append([]byte(nil), req.Blob...),
	}
	s.memBlobSyncServer.mu.Unlock()

	s.mu.Lock()
	s.snapAtEpoch = curEpoch
	s.mu.Unlock()
	return backendrpc.PutSnapshotResponse{Accepted: true}, nil
}

// CommitKeyring enforces CheckKeyringCAS from formal/sync/KeyRotation.tla.
func (s *epochBlobServer) CommitKeyring(expectedEpoch uint32, newBlob []byte, newEpoch uint32, newKeyID keyring.KeyID) error {
	if !keyring.IsSealed(newBlob) {
		return errors.New("keyrotation model: keyring blob is not sealed")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if expectedEpoch != s.serverEpoch || newEpoch != s.serverEpoch+1 {
		s.casRejected++
		return errKeyringCAS
	}
	s.keyringBlob = append([]byte(nil), newBlob...)
	s.serverEpoch = newEpoch
	s.serverKeyID = newKeyID
	s.rotations++
	return nil
}

// LiveServerEpochs returns the set of epochs still referenced by live server data
// (LiveServerKeys in formal/sync/KeyRotation.tla).
func (s *epochBlobServer) LiveServerEpochs() map[uint32]bool {
	epochs := map[uint32]bool{}
	s.memBlobSyncServer.mu.Lock()
	defer s.memBlobSyncServer.mu.Unlock()
	snap := s.memBlobSyncServer.snapshots[s.wsID]
	covers := int64(0)
	if snap.Found {
		covers = snap.CoversSeq
		if env, err := decodeEpochEnvelope(snap.Blob); err == nil {
			epochs[env.Epoch] = true
		}
	}
	for _, ch := range s.memBlobSyncServer.changes[s.wsID] {
		if ch.Seq > covers {
			if env, err := decodeEpochEnvelope(ch.Blob); err == nil {
				epochs[env.Epoch] = true
			}
		}
	}
	return epochs
}

// RetireOldKey enforces CheckCommitBeforeRetire and CheckRetainOldKeys from
// formal/sync/KeyRotation.tla.
func (s *epochBlobServer) RetireOldKey(callerEpoch, retireEpoch uint32, updatedBlob []byte) error {
	if !keyring.IsSealed(updatedBlob) {
		return errors.New("keyrotation model: retired keyring blob is not sealed")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if callerEpoch != s.serverEpoch || retireEpoch >= s.serverEpoch {
		return errUncommitted
	}
	if s.LiveServerEpochs()[retireEpoch] {
		return errKeyStillLive
	}
	s.keyringBlob = append([]byte(nil), updatedBlob...)
	s.retirements++
	return nil
}

type stagedRotation struct {
	expectedEpoch uint32
	ring          *keyring.Keyring
	nextKey       *keyring.WorkspaceKey
	blob          []byte
}

type keyRotDevice struct {
	name        string
	local       *sqliteLocalAdapter
	state       *memStateStore
	cipher      *epochCipher
	engine      *Engine
	ring        *keyring.Keyring
	highestSeen uint32
	staged      *stagedRotation // volatile: dropped on Crash
}

func (d *keyRotDevice) unlockAll(blob []byte) error {
	kr, currentWK, err := keyring.Unlock(blob, d.highestSeen, keyring.WrapPasscode, "", keyring.UnwrapSecret{
		Passcode: keyRotationPasscode,
		Deriver:  keyRotationDeriver(),
	})
	if err != nil {
		return err
	}
	keys := map[uint32]*keyring.WorkspaceKey{currentWK.Version(): currentWK}
	for _, v := range kr.Versions() {
		if v == currentWK.Version() {
			continue
		}
		wk, err := kr.UnwrapVersion(v, keyring.WrapPasscode, "", keyring.UnwrapSecret{
			Passcode: keyRotationPasscode,
			Deriver:  keyRotationDeriver(),
		})
		if err != nil {
			for _, k := range keys {
				k.Destroy()
			}
			return err
		}
		keys[v] = wk
	}
	d.ring = kr
	if kr.CurrentVersion > d.highestSeen {
		d.highestSeen = kr.CurrentVersion
	}
	d.cipher.setKeys(currentWK, keys)
	return nil
}

func (d *keyRotDevice) clearStaged() {
	if d.staged != nil {
		if d.staged.nextKey != nil {
			d.staged.nextKey.Destroy()
		}
		d.staged = nil
	}
}

type keyRotationModel struct {
	t        *testing.T
	rnd      *rand.Rand
	scope    conflictcheckpoint.Scope
	krScope  keyring.Scope
	server   *epochBlobServer
	devices  []*keyRotDevice
	created  map[string]bool // every logical record ChangeID created (1..made in KeyRotation.tla)
	nextID   int
	maxEpoch uint32
	trace    []string

	// Counters
	recordsCreated int
	crashes        int
	fetches        int
	snapshots      int
}

func newKeyRotationModel(t *testing.T, seed uint64, maxEpoch uint32) *keyRotationModel {
	t.Helper()
	scope := conflictcheckpoint.Scope{ServerID: "srv-kr", AccountID: "acct-kr", WorkspaceID: "ws-kr"}
	krScope := keyring.Scope{ServerID: scope.ServerID, AccountID: scope.AccountID}
	server, _, initWK := newEpochBlobServer(t, scope.WorkspaceID)
	initWK.Destroy()

	m := &keyRotationModel{
		t:        t,
		rnd:      rand.New(rand.NewPCG(seed, 0x4e7a07a7)),
		scope:    scope,
		krScope:  krScope,
		server:   server,
		created:  map[string]bool{},
		maxEpoch: maxEpoch,
	}

	for i, name := range []string{"A", "B"} {
		d := &keyRotDevice{
			name:   name,
			local:  newSQLiteLocalAdapter(t),
			state:  newMemStateStore(),
			cipher: &epochCipher{scope: krScope, wsID: scope.WorkspaceID},
		}
		t.Cleanup(func() {
			d.clearStaged()
			d.cipher.destroyAll()
		})
		if err := d.unlockAll(server.keyringBlob); err != nil {
			t.Fatalf("unlock device %s: %v", name, err)
		}
		if i == 0 {
			seedHousehold(t, d.local.db)
		}
		m.openEngine(d)
		m.devices = append(m.devices, d)
		if err := d.engine.SyncOnce(t.Context()); err != nil {
			t.Fatalf("bootstrap device %s: %v", name, err)
		}
	}
	m.checkInvariants("init")
	return m
}

func (m *keyRotationModel) openEngine(d *keyRotDevice) {
	eng, err := New(Config{
		Scope:            m.scope,
		DeviceID:         d.name,
		SnapshotInterval: 2,
		Now:              func() time.Time { return time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC) },
		NewID: func() string {
			m.nextID++
			return fmt.Sprintf("kr-%s-%d", d.name, m.nextID)
		},
	}, m.server, d.cipher, d.local, d.state)
	if err != nil {
		m.t.Fatal(err)
	}
	d.engine = eng
}

func (m *keyRotationModel) note(format string, args ...any) {
	m.trace = append(m.trace, fmt.Sprintf(format, args...))
}

// createRecord mirrors CreateRecord(d) in formal/sync/KeyRotation.tla.
func (m *keyRotationModel) createRecord(d *keyRotDevice) {
	m.nextID++
	txID := fmt.Sprintf("tx-kr-%s-%d", d.name, m.nextID)
	changeID := fmt.Sprintf("chg-%s-%d", d.name, m.nextID)
	txn := domain.Transaction{
		ID: txID, AccountID: "acc-1", CategoryID: "cat-1",
		Date:   time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC),
		Amount: money.New(int64(-50*m.nextID), "USD"),
		Payee:  "Rotation",
		Desc:   fmt.Sprintf("epoch-%d", d.cipher.currentEpoch()),
	}
	delta := captureDelta(m.t, d.local.db, func() {
		if err := d.local.db.PutTransaction(txn); err != nil {
			m.t.Fatal(err)
		}
	})
	if err := d.engine.EnqueueRecords(changeID, delta); err != nil {
		m.t.Fatalf("EnqueueRecords: %v", err)
	}
	m.created[changeID] = true
	m.recordsCreated++
	m.note("CreateRecord(%s) id=%s epoch=%d", d.name, changeID, d.cipher.currentEpoch())
}

// stageRotation mirrors StageRotation(d) in formal/sync/KeyRotation.tla.
func (m *keyRotationModel) stageRotation(d *keyRotDevice) {
	if d.staged != nil || d.cipher.currentEpoch() >= m.maxEpoch {
		return
	}
	candidate := d.ring.Clone()
	nextWK, err := candidate.RotateRetainingWraps(func(kr *keyring.Keyring, wk *keyring.WorkspaceKey) error {
		return kr.AddPasscodeWrap(wk, keyRotationPasscode, keyRotationDeriver())
	})
	if err != nil {
		m.t.Fatalf("RotateRetainingWraps(%s): %v", d.name, err)
	}
	blob, err := candidate.Marshal(nextWK)
	if err != nil {
		nextWK.Destroy()
		m.t.Fatalf("Marshal staged keyring(%s): %v", d.name, err)
	}
	d.staged = &stagedRotation{
		expectedEpoch: d.cipher.currentEpoch(),
		ring:          candidate,
		nextKey:       nextWK,
		blob:          blob,
	}
	m.note("StageRotation(%s) %d->%d", d.name, d.cipher.currentEpoch(), nextWK.Version())
}

// commitKeyring mirrors CommitKeyring(d) in formal/sync/KeyRotation.tla.
func (m *keyRotationModel) commitKeyring(d *keyRotDevice) {
	if d.staged == nil {
		return
	}
	st := d.staged
	err := m.server.CommitKeyring(st.expectedEpoch, st.blob, st.nextKey.Version(), st.nextKey.KeyID())
	if errors.Is(err, errKeyringCAS) {
		m.note("CommitKeyring(%s) CAS rejected (expected=%d server=%d)", d.name, st.expectedEpoch, m.server.serverEpoch)
		d.clearStaged()
		return
	}
	if err != nil {
		m.t.Fatalf("CommitKeyring(%s): %v", d.name, err)
	}
	d.staged = nil
	st.nextKey.Destroy()
	if err := d.unlockAll(m.server.keyringBlob); err != nil {
		m.t.Fatalf("unlock after commit(%s): %v", d.name, err)
	}
	m.note("CommitKeyring(%s) committed epoch=%d", d.name, d.cipher.currentEpoch())
}

// fetchKeyring mirrors FetchKeyring(d) in formal/sync/KeyRotation.tla.
func (m *keyRotationModel) fetchKeyring(d *keyRotDevice) {
	if d.cipher.currentEpoch() == m.server.serverEpoch && d.cipher.currentKeyID() == m.server.serverKeyID && len(d.ring.Keys) == len(m.serverKeysUnlocked()) {
		return
	}
	if err := d.unlockAll(m.server.keyringBlob); err != nil {
		m.t.Fatalf("FetchKeyring(%s): %v", d.name, err)
	}
	if d.staged != nil && d.staged.nextKey.Version() <= d.cipher.currentEpoch() {
		d.clearStaged()
	}
	m.fetches++
	m.note("FetchKeyring(%s) -> epoch=%d versions=%v", d.name, d.cipher.currentEpoch(), d.ring.Versions())
}

// syncDevice exercises PushRecord + reading remote records (including old-epoch
// records retained in the log) via real syncengine.Engine.SyncOnce.
func (m *keyRotationModel) syncDevice(d *keyRotDevice) {
	err := d.engine.SyncOnce(m.t.Context())
	if err != nil {
		if errors.Is(err, errStaleEpoch) {
			m.note("Sync(%s) rejected stale epoch=%d (server=%d); outbox preserved", d.name, d.cipher.currentEpoch(), m.server.serverEpoch)
			return
		}
		if errors.Is(err, ErrWrongPasscode) && d.cipher.currentEpoch() < m.server.serverEpoch {
			// Device has not fetched the rotated keyring yet, so it cannot decrypt newer-epoch remote entries.
			m.note("Sync(%s) needs FetchKeyring before decrypting epoch=%d", d.name, m.server.serverEpoch)
			return
		}
		m.fail("Sync(%s) unexpected error: %v", d.name, err)
	}
	if conflict, _ := d.state.LoadConflict(m.scope); conflict != nil {
		if _, err := d.engine.ResolveMerge(m.t.Context(), PreferLocal); err != nil && !errors.Is(err, errStaleEpoch) {
			m.fail("ResolveMerge(%s): %v", d.name, err)
		}
	}
	m.note("Sync(%s) ok at seq=%d epoch=%d", d.name, d.state.cursors[m.scope].AppliedSeq, d.cipher.currentEpoch())
}

// putSnapshot mirrors PutSnapshot(d) in formal/sync/KeyRotation.tla: uploads a
// compacted snapshot re-encrypted under d's active key so older epochs can retire.
func (m *keyRotationModel) putSnapshot(d *keyRotDevice) {
	// Sync first if device already has latest keyring so it holds the full household at head.
	if d.cipher.currentEpoch() != m.server.serverEpoch {
		// Still attempt stale PutSnapshot occasionally to verify CheckEpochMatch rejects it.
		raw, err := d.local.ExportRedactedJSON()
		if err != nil {
			m.t.Fatal(err)
		}
		enc, err := d.cipher.Encrypt(m.t.Context(), raw)
		if err != nil {
			m.t.Fatal(err)
		}
		_, err = m.server.PutSnapshot(m.t.Context(), backendrpc.PutSnapshotRequest{
			Workspace: m.scope.WorkspaceID,
			CoversSeq: max(m.server.head[m.scope.WorkspaceID], 1),
			Blob:      enc,
		})
		if !errors.Is(err, errStaleEpoch) {
			m.fail("CheckEpochMatch violated: stale PutSnapshot(%s, epoch=%d, server=%d) returned err=%v",
				d.name, d.cipher.currentEpoch(), m.server.serverEpoch, err)
		}
		return
	}
	if d.state.cursors[m.scope].AppliedSeq < m.server.head[m.scope.WorkspaceID] {
		return
	}
	raw, err := d.local.ExportRedactedJSON()
	if err != nil {
		m.t.Fatal(err)
	}
	enc, err := d.cipher.Encrypt(m.t.Context(), raw)
	if err != nil {
		m.t.Fatal(err)
	}
	resp, err := m.server.PutSnapshot(m.t.Context(), backendrpc.PutSnapshotRequest{
		Workspace: m.scope.WorkspaceID,
		CoversSeq: m.server.head[m.scope.WorkspaceID],
		Blob:      enc,
	})
	if err != nil {
		m.fail("PutSnapshot(%s): %v", d.name, err)
	}
	if resp.Accepted {
		m.snapshots++
		m.note("PutSnapshot(%s) covers=%d epoch=%d", d.name, m.server.head[m.scope.WorkspaceID], d.cipher.currentEpoch())
	}
}

// retireOldKey mirrors RetireKey(d, k) in formal/sync/KeyRotation.tla.
func (m *keyRotationModel) retireOldKey(d *keyRotDevice) {
	if d.cipher.currentEpoch() != m.server.serverEpoch {
		return
	}
	live := m.server.LiveServerEpochs()
	for _, v := range d.ring.Versions() {
		if v >= d.ring.CurrentVersion || live[v] {
			continue
		}
		nextRing := d.ring.Clone()
		filtered := nextRing.Keys[:0]
		for _, k := range nextRing.Keys {
			if k.Version != v {
				filtered = append(filtered, k)
			}
		}
		nextRing.Keys = filtered
		d.cipher.mu.RLock()
		curWK := d.cipher.current
		d.cipher.mu.RUnlock()
		blob, err := nextRing.Marshal(curWK)
		if err != nil {
			m.t.Fatalf("Marshal after retire v%d: %v", v, err)
		}
		if err := m.server.RetireOldKey(d.cipher.currentEpoch(), v, blob); err != nil {
			m.fail("RetireOldKey(%s, v%d): %v", d.name, v, err)
		}
		if err := d.unlockAll(m.server.keyringBlob); err != nil {
			m.t.Fatalf("unlock after retire(%s): %v", d.name, err)
		}
		m.note("RetireKey(%s, v%d) ok; remaining=%v", d.name, v, d.ring.Versions())
		return
	}
}

// crash mirrors Crash(d) in formal/sync/KeyRotation.tla.
func (m *keyRotationModel) crash(d *keyRotDevice) {
	d.clearStaged()
	m.openEngine(d)
	m.crashes++
	m.note("Crash(%s)", d.name)
}

func (m *keyRotationModel) serverKeysUnlocked() map[uint32]*keyring.WorkspaceKey {
	kr, cur, err := keyring.Unlock(m.server.keyringBlob, 0, keyring.WrapPasscode, "", keyring.UnwrapSecret{
		Passcode: keyRotationPasscode,
		Deriver:  keyRotationDeriver(),
	})
	if err != nil {
		m.fail("ActiveKeyAlwaysRetained violated: server keyring cannot be unlocked: %v", err)
	}
	keys := map[uint32]*keyring.WorkspaceKey{cur.Version(): cur}
	for _, v := range kr.Versions() {
		if v == cur.Version() {
			continue
		}
		wk, err := kr.UnwrapVersion(v, keyring.WrapPasscode, "", keyring.UnwrapSecret{
			Passcode: keyRotationPasscode,
			Deriver:  keyRotationDeriver(),
		})
		if err != nil {
			m.fail("unwrap retained version %d failed: %v", v, err)
		}
		keys[v] = wk
	}
	return keys
}

// checkInvariants verifies all six invariants of formal/sync/KeyRotation.tla:
// ActiveKeyAlwaysRetained, LiveRecordsDecryptable, NoStaleEpochWrite,
// NoRecordLost, UniqueEpochKey, and NoDuplicateLogRecords.
func (m *keyRotationModel) checkInvariants(where string) {
	// 1 & 5. ActiveKeyAlwaysRetained & UniqueEpochKey
	if !keyring.IsSealed(m.server.keyringBlob) {
		m.fail("%s: server keyring blob failed IsSealed", where)
	}
	serverKeys := m.serverKeysUnlocked()
	defer func() {
		for _, wk := range serverKeys {
			wk.Destroy()
		}
	}()
	activeWK, ok := serverKeys[m.server.serverEpoch]
	if !ok || activeWK.KeyID() != m.server.serverKeyID {
		m.fail("%s: ActiveKeyAlwaysRetained violated: epoch=%d missing or KeyID mismatch", where, m.server.serverEpoch)
	}

	verifyCipher := &epochCipher{scope: m.krScope, wsID: m.scope.WorkspaceID, current: activeWK, keys: serverKeys}

	// 2, 3, 6. LiveRecordsDecryptable, NoStaleEpochWrite, NoDuplicateLogRecords
	m.server.memBlobSyncServer.mu.Lock()
	snap := m.server.snapshots[m.scope.WorkspaceID]
	changes := append([]backendrpc.BlobChange(nil), m.server.changes[m.scope.WorkspaceID]...)
	m.server.memBlobSyncServer.mu.Unlock()

	covers := int64(0)
	var snapEpoch uint32
	if snap.Found {
		covers = snap.CoversSeq
		env, err := decodeEpochEnvelope(snap.Blob)
		if err != nil {
			m.fail("%s: decode snapshot envelope: %v", where, err)
		}
		snapEpoch = env.Epoch
		if _, err := verifyCipher.Decrypt(context.Background(), snap.Blob); err != nil {
			m.fail("%s: LiveRecordsDecryptable violated on snapshot (epoch=%d): %v", where, env.Epoch, err)
		}
		if env.Epoch != m.server.snapAtEpoch {
			m.fail("%s: NoStaleEpochWrite violated on snapshot: env.Epoch=%d snapAtEpoch=%d", where, env.Epoch, m.server.snapAtEpoch)
		}
	}

	seenLogIDs := map[string]bool{}
	var prevEpoch uint32
	var coversEpoch uint32
	for _, ch := range changes {
		if seenLogIDs[ch.ChangeID] {
			m.fail("%s: NoDuplicateLogRecords violated: duplicate ChangeID %q", where, ch.ChangeID)
		}
		seenLogIDs[ch.ChangeID] = true

		env, err := decodeEpochEnvelope(ch.Blob)
		if err != nil {
			m.fail("%s: decode log seq=%d: %v", where, ch.Seq, err)
		}
		if env.Epoch < prevEpoch {
			m.fail("%s: NoStaleEpochWrite violated: non-monotonic log epoch %d after %d at seq=%d", where, env.Epoch, prevEpoch, ch.Seq)
		}
		if at := m.server.logAtEpoch[ch.Seq]; at != 0 && env.Epoch != at {
			m.fail("%s: NoStaleEpochWrite violated at seq=%d: env.Epoch=%d != atEpoch=%d", where, ch.Seq, env.Epoch, at)
		}
		prevEpoch = env.Epoch
		if ch.Seq == covers {
			coversEpoch = env.Epoch
		}
		if ch.Seq > covers {
			if _, err := verifyCipher.Decrypt(context.Background(), ch.Blob); err != nil {
				m.fail("%s: LiveRecordsDecryptable violated at live seq=%d (epoch=%d): %v", where, ch.Seq, env.Epoch, err)
			}
			if env.Epoch < m.server.serverEpoch {
				m.server.oldEpochLogReads++
			}
		}
	}
	if snap.Found && coversEpoch > 0 && snapEpoch < coversEpoch {
		m.fail("%s: NoStaleEpochWrite violated: snapshot epoch=%d < covered log epoch=%d", where, snapEpoch, coversEpoch)
	}

	// 4. NoRecordLost: every created ChangeID is in some device's outbox or in the server log.
	outboxIDs := map[string]bool{}
	for _, d := range m.devices {
		entries, err := d.state.LoadOutbox()
		if err != nil {
			m.t.Fatal(err)
		}
		for _, e := range OutboxForScope(entries, m.scope) {
			outboxIDs[e.ChangeID] = true
		}
	}
	for id := range m.created {
		if !outboxIDs[id] && !seenLogIDs[id] {
			m.fail("%s: NoRecordLost violated: %q missing from both outboxes and server log", where, id)
		}
	}
}

func (m *keyRotationModel) fail(format string, args ...any) {
	m.t.Helper()
	for _, line := range m.trace {
		m.t.Log(line)
	}
	m.t.Fatalf(format, args...)
}

// TestKeyRotationModel executes randomized household key rotation transition
// sequences from formal/sync/KeyRotation.tla across two devices using real
// internal/keyring cryptography and internal/syncengine.Engine, asserting all
// six TLA+ invariants after every transition and full multi-device convergence.
func TestKeyRotationModel(t *testing.T) {
	var totalRotations, totalStale, totalCAS, totalRetire, totalOldReads, totalCrashes int
	const seeds = 35
	for seed := range uint64(seeds) {
		m := newKeyRotationModel(t, seed+1, 3)
		for step := range 22 {
			d := m.devices[m.rnd.IntN(len(m.devices))]
			switch m.rnd.IntN(9) {
			case 0, 1:
				m.createRecord(d)
			case 2:
				m.stageRotation(d)
			case 3:
				m.commitKeyring(d)
			case 4:
				m.fetchKeyring(d)
			case 5, 6:
				m.syncDevice(d)
			case 7:
				if m.rnd.IntN(2) == 0 {
					m.putSnapshot(d)
				} else {
					m.retireOldKey(d)
				}
			default:
				m.crash(d)
			}
			m.checkInvariants(fmt.Sprintf("seed=%d step=%d", seed, step))
		}

		// Final convergence: both devices fetch latest keyring, re-seal and push
		// any in-flight outbox entries, and converge to the exact same household.
		for round := range 6 {
			for _, d := range m.devices {
				m.fetchKeyring(d)
				m.syncDevice(d)
			}
			m.checkInvariants(fmt.Sprintf("seed=%d settle=%d", seed, round))
		}
		jsonA, err := m.devices[0].local.ExportRedactedJSON()
		if err != nil {
			t.Fatal(err)
		}
		jsonB, err := m.devices[1].local.ExportRedactedJSON()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(jsonA, jsonB) {
			m.fail("seed=%d: devices A and B diverged after key rotation convergence", seed)
		}

		// Verify a brand-new device unlocking the server keyring can decrypt everything.
		fresh := &keyRotDevice{
			name:   "FRESH",
			local:  newSQLiteLocalAdapter(t),
			state:  newMemStateStore(),
			cipher: &epochCipher{scope: m.krScope, wsID: m.scope.WorkspaceID},
		}
		defer fresh.cipher.destroyAll()
		if err := fresh.unlockAll(m.server.keyringBlob); err != nil {
			m.fail("seed=%d: fresh device unlock failed: %v", seed, err)
		}
		m.openEngine(fresh)
		if err := fresh.engine.SyncOnce(t.Context()); err != nil {
			m.fail("seed=%d: fresh device sync failed: %v", seed, err)
		}
		jsonFresh, err := fresh.local.ExportRedactedJSON()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(jsonA, jsonFresh) {
			m.fail("seed=%d: fresh device differs from A after rotation", seed)
		}

		totalRotations += m.server.rotations
		totalStale += m.server.staleRejected
		totalCAS += m.server.casRejected
		totalRetire += m.server.retirements
		totalOldReads += m.server.oldEpochLogReads
		totalCrashes += m.crashes
	}
	t.Logf("KeyRotation model (%d seeds): rotations=%d staleRejected=%d casRejected=%d retirements=%d oldEpochReads=%d crashes=%d",
		seeds, totalRotations, totalStale, totalCAS, totalRetire, totalOldReads, totalCrashes)
	if totalRotations == 0 || totalStale == 0 || totalRetire == 0 {
		t.Fatalf("KeyRotation model under-exercised: rotations=%d stale=%d retire=%d", totalRotations, totalStale, totalRetire)
	}
}

// TestKeyRotationModelGuards directly tests every safety guard in
// formal/sync/KeyRotation.tla (CheckCommitBeforeRetire, CheckRetainOldKeys,
// CheckEpochMatch, CheckKeepInFlight, CheckKeyringCAS, plus keyring rollback floor).
func TestKeyRotationModelGuards(t *testing.T) {
	t.Run("CheckCommitBeforeRetire_UncommittedKeyCannotRetireActive", func(t *testing.T) {
		m := newKeyRotationModel(t, 101, 2)
		a := m.devices[0]
		m.stageRotation(a)
		// Attempt to retire epoch 1 before committing staged epoch 2.
		err := m.server.RetireOldKey(a.cipher.currentEpoch(), 1, a.staged.blob)
		if !errors.Is(err, errUncommitted) {
			t.Fatalf("CheckCommitBeforeRetire: got err=%v, want %v", err, errUncommitted)
		}
		// Crash drops staged rotation without harming epoch 1.
		m.crash(a)
		m.checkInvariants("after-aborted-rotation-crash")
	})

	t.Run("CheckRetainOldKeys_CannotRetireWhileLiveLogUsesOldEpoch", func(t *testing.T) {
		m := newKeyRotationModel(t, 102, 2)
		a, b := m.devices[0], m.devices[1]
		// A pushes an epoch-1 record; B rotates to epoch 2 without compacting a snapshot yet.
		m.createRecord(a)
		m.syncDevice(a)
		m.stageRotation(b)
		m.commitKeyring(b)

		// Try retiring epoch 1 while epoch-1 record is still live in the uncompacted log.
		withoutV1 := b.ring.Clone()
		withoutV1.Keys = withoutV1.Keys[1:]
		b.cipher.mu.RLock()
		curWK := b.cipher.current
		b.cipher.mu.RUnlock()
		blob, err := withoutV1.Marshal(curWK)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.server.RetireOldKey(b.cipher.currentEpoch(), 1, blob); !errors.Is(err, errKeyStillLive) {
			t.Fatalf("CheckRetainOldKeys: got err=%v, want %v", err, errKeyStillLive)
		}
		// B can still read A's epoch-1 record via retained key 1, compact under epoch 2, then retire key 1.
		m.syncDevice(b)
		m.putSnapshot(b)
		m.retireOldKey(b)
		if len(b.ring.Versions()) != 1 || b.ring.Versions()[0] != 2 {
			t.Fatalf("expected only epoch 2 after snapshot compaction + retire, got %v", b.ring.Versions())
		}
		m.checkInvariants("after-safe-retire")
	})

	t.Run("CheckEpochMatch_And_CheckKeepInFlight_StaleDeviceReSealsWithoutLoss", func(t *testing.T) {
		m := newKeyRotationModel(t, 103, 2)
		a, b := m.devices[0], m.devices[1]
		// A creates an offline record under epoch 1; B rotates to epoch 2.
		m.createRecord(a)
		m.stageRotation(b)
		m.commitKeyring(b)

		// Stale push by A is rejected with errStaleEpoch, and A's outbox is NOT dropped.
		if err := a.engine.SyncOnce(t.Context()); !errors.Is(err, errStaleEpoch) {
			t.Fatalf("CheckEpochMatch: stale push returned %v, want %v", err, errStaleEpoch)
		}
		outbox, _ := a.state.LoadOutbox()
		if len(OutboxForScope(outbox, m.scope)) != 1 {
			t.Fatalf("CheckKeepInFlight: stale rejection dropped outbox, len=%d", len(outbox))
		}

		// After FetchKeyring, A re-seals and pushes under epoch 2 cleanly.
		m.fetchKeyring(a)
		m.syncDevice(a)
		m.syncDevice(b)
		jsonA, _ := a.local.ExportRedactedJSON()
		jsonB, _ := b.local.ExportRedactedJSON()
		if !bytes.Equal(jsonA, jsonB) {
			t.Fatal("A and B did not converge after stale-epoch retry")
		}
		m.checkInvariants("after-stale-retry")
	})

	t.Run("CheckKeyringCAS_ConcurrentRotationRejectsSecondCommit", func(t *testing.T) {
		m := newKeyRotationModel(t, 104, 2)
		a, b := m.devices[0], m.devices[1]
		m.stageRotation(a)
		m.stageRotation(b)
		m.commitKeyring(a)
		beforeCAS := m.server.casRejected
		m.commitKeyring(b)
		if m.server.casRejected != beforeCAS+1 {
			t.Fatalf("CheckKeyringCAS: expected second concurrent rotation to be rejected")
		}
		m.checkInvariants("after-cas-reject")
	})

	t.Run("RollbackFloor_KeyringRejectsStaleEpochBlob", func(t *testing.T) {
		m := newKeyRotationModel(t, 105, 2)
		epoch1Blob := append([]byte(nil), m.server.keyringBlob...)
		a := m.devices[0]
		m.stageRotation(a)
		m.commitKeyring(a)
		// Replaying epoch-1 keyring blob to A (whose highestSeen is now 2) must fail with keyring.ErrRollback.
		_, _, err := keyring.Unlock(epoch1Blob, a.highestSeen, keyring.WrapPasscode, "", keyring.UnwrapSecret{
			Passcode: keyRotationPasscode,
			Deriver:  keyRotationDeriver(),
		})
		if !errors.Is(err, keyring.ErrRollback) {
			t.Fatalf("expected keyring.ErrRollback when unlocking stale epoch-1 blob at floor %d, got %v", a.highestSeen, err)
		}
	})
}
