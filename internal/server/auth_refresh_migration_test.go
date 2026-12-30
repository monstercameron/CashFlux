// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"testing"
	"time"
)

func TestRefreshRotationBindingMigration(t *testing.T) {
	store := openTestStore(t)
	defer store.Close()

	version, err := store.SchemaVersion()
	if err != nil {
		t.Fatalf("read schema version: %v", err)
	}
	if version != CurrentServerSchemaVersion {
		t.Fatalf("schema version = %d, want %d", version, CurrentServerSchemaVersion)
	}
	hasBinding, err := store.columnExists("refresh_tokens", "rotation_binding")
	if err != nil {
		t.Fatalf("inspect refresh token binding: %v", err)
	}
	if !hasBinding {
		t.Fatal("refresh_tokens.rotation_binding is missing")
	}
	if err := store.migrateTo20(); err != nil {
		t.Fatalf("repeat migration: %v", err)
	}
}

// Credentials from before the server noted arrivals keep the rule they were given under.
func TestOldRefreshCredentialsCountAsArrived(t *testing.T) {
	store := openTestStore(t)
	if _, err := store.db.Exec(`ALTER TABLE refresh_tokens DROP COLUMN arrived_at`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := store.UpsertUser(User{ID: "local:ana", Provider: "local", Subject: "ana", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.PutRefreshSession(RefreshSession{JTI: "old", FamilyID: "f", UserID: "local:ana", TokenHash: "h", ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := store.migrateTo25(); err != nil {
			t.Fatal(err)
		}
	}
	if session, ok, err := store.GetRefreshSession("old"); err != nil || !ok || session.ArrivedAt.IsZero() {
		t.Fatalf("session = %+v, %v, %v", session, ok, err)
	}
	if err := store.PutRefreshSession(RefreshSession{JTI: "new", FamilyID: "f", UserID: "local:ana", TokenHash: "h2", ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if session, _, err := store.GetRefreshSession("new"); err != nil || !session.ArrivedAt.IsZero() {
		t.Fatalf("a new credential = %+v, %v, want one that has not arrived", session, err)
	}
}
