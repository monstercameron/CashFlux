// SPDX-License-Identifier: MIT

package websync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncrpc"
)

const defaultHouseholdName = "Household"

// mostOfName is how many characters a household can get as its name, as in internal/device. Those of files and of
// earlier versions can be longer, and up to some thousands the server takes them.
const mostOfName = 100

type sealedLabelPayload struct {
	Name string `json:"name"`
}

type labelCacheEntry struct {
	name   string
	opened bool
}

// clearLabelCacheLocked forgets every opened name and everything that shows one.
// Caller holds s.mu.
func (s *Sync) clearLabelCacheLocked() {
	s.labelCache = nil
	s.labelCacheAge++
	s.labelChecked = false
	s.households = nil
	s.householdsAt = time.Time{}
	s.householdsLoaded = false
	s.householdsFailed = false
}

// labelStep is the room that the name of a household takes on the server, short or not. Only a name that needs more
// takes twice as much.
const labelStep = 1 << 10

func (s *Sync) sealLabel(ctx context.Context, name string, box syncengine.Cipher) ([]byte, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = defaultHouseholdName
	}
	raw, err := json.Marshal(sealedLabelPayload{Name: name})
	if err != nil {
		return nil, err
	}
	if over := len(raw) % labelStep; over > 0 {
		raw = append(raw, bytes.Repeat([]byte{' '}, labelStep-over)...) // which JSON passes over
	}
	sealed, err := box.Encrypt(ctx, raw)
	if err != nil {
		return nil, err
	}
	if len(sealed) > int(syncrpc.MaxWorkspaceLabelBytes) {
		return nil, invalid("", settings.ProblemTooLong, mostOfName)
	}
	return sealed, nil
}

// openLabel returns a workspace's readable name using the per-ciphertext cache.
// While locked or without a usable passcode, it returns "" and never reads the
// cache or calls Decrypt. Failed decrypts are cached until the passcode changes.
func (s *Sync) openLabel(ctx context.Context, ws backendrpc.SealedWorkspace) (name string, hasSealed, opened bool) {
	if len(ws.Label) == 0 {
		return strings.TrimSpace(ws.OldName), false, false
	}
	if s.lockLocked() || !s.hasUsablePasscode() {
		return "", true, false
	}
	key := sha256.Sum256(ws.Label)
	s.mu.Lock()
	if entry, ok := s.labelCache[key]; ok {
		s.mu.Unlock()
		return entry.name, true, entry.opened
	}
	age := s.labelCacheAge
	s.mu.Unlock()

	plain, err := (passcodeCipher{s: s}).Decrypt(ctx, ws.Label)
	if err != nil && s.serverCode() != "" { // another household of the account can have this device's passcode
		plain, err = (ownCipher{s: s}).Decrypt(ctx, ws.Label)
	}
	entry := labelCacheEntry{}
	if err == nil {
		var payload sealedLabelPayload
		if json.Unmarshal(plain, &payload) == nil {
			entry.name = strings.TrimSpace(payload.Name)
			entry.opened = true
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Opening takes long. When the app was locked or the passcode changed in
	// the meantime, this answer belongs to before and must not come back.
	if age != s.labelCacheAge {
		return "", true, false
	}
	if s.labelCache == nil {
		s.labelCache = map[[32]byte]labelCacheEntry{}
	}
	s.labelCache[key] = entry
	return entry.name, true, entry.opened
}

func (s *Sync) putSealedWorkspace(ctx context.Context, wsID, devID, name string) error {
	who := s.o.Tab.Who()
	label, err := s.sealLabel(ctx, name, passcodeCipher{s: s})
	if err != nil {
		return err
	}
	s.mu.Lock()
	scope := conflictcheckpoint.Scope{ServerID: s.persisted.Server.ID, AccountID: s.persisted.AccountID, WorkspaceID: wsID}
	s.mu.Unlock()
	cursor, err := (drawerStore{drawer: s.o.Drawer}).LoadCursor(scope)
	if err != nil {
		return err
	}
	var out backendrpc.PutSealedWorkspaceResponse
	return s.question(ctx, who, backendrpc.MethodBlobSyncPutWorkspace, backendrpc.PutSealedWorkspaceRequest{
		ID:       wsID,
		DeviceID: devID,
		Label:    label,
		Seen:     cursor.AppliedSeq,
	}, &out)
}

func (s *Sync) persistAgreedLabel(localName string) {
	s.mu.Lock()
	next := s.persisted
	next.AgreedLabelName = localName
	s.mu.Unlock()
	_ = s.savePersisted(next)
}

// syncLabelIfNeeded enforces the four-rule write contract for sealed labels:
// (a) creation writes directly in StartSync;
// (b) a server row without a sealed label is sealed once (keeping oldName);
// (c) a local rename after agreement writes without calling ListWorkspaces;
// (d) an unreadable sealed label is replaced only after sync succeeded with
// the current passcode and this device has a non-default name.
// Caller holds s.turn.
func (s *Sync) syncLabelIfNeeded(ctx context.Context, scope conflictcheckpoint.Scope, devID string, syncSucceeded bool) {
	if !s.o.AllowUpload || !s.canEdit() || !s.hasUsablePasscode() || s.isSample() {
		return
	}
	localName := strings.TrimSpace(s.activeHouseholdName())
	if localName == "" {
		return
	}
	s.mu.Lock()
	agreed := s.persisted.AgreedLabelName
	checked := s.labelChecked && s.labelScope == scope
	s.mu.Unlock()

	// Rule (c): renamed on this device since last agreement.
	if agreed != "" && localName != agreed {
		if err := s.putSealedWorkspace(ctx, scope.WorkspaceID, devID, localName); err != nil {
			return
		}
		s.persistAgreedLabel(localName)
		s.mu.Lock()
		s.labelChecked = true
		s.labelScope = scope
		s.householdsAt = time.Time{}
		s.mu.Unlock()
		return
	}

	// Already in agreement and verified this session: skip ListWorkspaces.
	if checked {
		return
	}

	who := s.o.Tab.Who()
	if who == (connection.Who{}) {
		return
	}
	var resp backendrpc.ListSealedWorkspacesResponse
	if err := s.question(ctx, who, backendrpc.MethodBlobSyncListWorkspaces, backendrpc.ListSealedWorkspacesRequest{}, &resp); err != nil {
		return
	}

	var found bool
	var target backendrpc.SealedWorkspace
	for _, ws := range resp.Workspaces {
		if ws.ID == scope.WorkspaceID {
			found = true
			target = ws
			break
		}
	}

	writeName := ""
	switch {
	case !found:
		// Row does not exist yet on server: seal local name.
		writeName = localName
	case len(target.Label) == 0:
		// Rule (b): legacy row with no sealed label yet; keep oldName when present.
		if old := strings.TrimSpace(target.OldName); old != "" {
			writeName = old
		} else {
			writeName = localName
		}
	default:
		_, _, opened := s.openLabel(ctx, target)
		if !opened {
			// Rule (d): replace only after a successful sync with a non-default name.
			if !syncSucceeded || localName == defaultHouseholdName {
				return
			}
			writeName = localName
		}
	}

	if writeName != "" {
		if err := s.putSealedWorkspace(ctx, scope.WorkspaceID, devID, writeName); err != nil {
			return
		}
	}
	if agreed == "" {
		s.persistAgreedLabel(localName)
	}
	s.mu.Lock()
	s.labelChecked = true
	s.labelScope = scope
	s.householdsAt = time.Time{}
	s.mu.Unlock()
}
