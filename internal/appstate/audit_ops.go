// SPDX-License-Identifier: MIT

// Package appstate — audit_ops.go exposes the audit-log persistence seam (C78).
//
// RecordAudit keeps an entry in the SQLite audit_log table, so that it survives a
// reload. AuditTrail reads the history back, newest first. LoadAuditIntoFeed
// fills the in-memory auditview.Feed from it once, when the app starts.
package appstate

import (
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/auditview"
	"github.com/monstercameron/CashFlux/internal/id"
)

// RecordAudit completes a new entry (its id, its time and the member's name), takes out anything that
// looks like a key, and keeps it. It returns the entry as recorded. A failure is logged and does not
// stop the change that the entry is about.
func (a *App) RecordAudit(e auditlog.Entry) auditlog.Entry {
	e = a.completeEntry(e)
	if err := a.store.PutAuditEntry(e); err != nil {
		a.log.Error("audit: persist entry", "id", e.ID, "err", err)
	}
	return e
}

// UndoEntry returns the entry for taking back the change undoID, or for putting it back. The caller
// writes it together with the records. It fails when the history says that this was done already,
// perhaps on another device.
func (a *App) UndoEntry(undoID, memberID string, redo bool) (auditlog.Entry, error) {
	entries, err := a.AuditTrail()
	if err != nil {
		return auditlog.Entry{}, err
	}
	e, err := auditlog.NewUndo(entries, undoID, redo)
	if err != nil {
		return auditlog.Entry{}, err
	}
	e.MemberID = memberID
	return a.completeEntry(e), nil
}

func (a *App) completeEntry(e auditlog.Entry) auditlog.Entry {
	e.Summary = auditlog.Redact(e.Summary)
	if e.ID == "" {
		e.ID = id.New()
	}
	if e.At.IsZero() {
		e.At = a.ClockNow().UTC()
	}
	if e.MemberID != "" && e.MemberName == "" {
		for _, member := range a.Members() {
			if member.ID == e.MemberID {
				e.MemberName = member.Name
			}
		}
	}
	return e
}

// AuditTrail returns the whole recorded history, newest first. A history that cannot be read is an
// error, so that it never looks like an empty one.
func (a *App) AuditTrail() ([]auditlog.Entry, error) {
	entries, err := a.store.AuditTrail()
	if err != nil {
		a.log.Error("audit: list entries", "err", err)
	}
	return entries, err
}

// LoadAuditIntoFeed populates the in-memory auditview.Feed from the persisted
// audit_log rows.  Call this once after the dataset has been hydrated from
// localStorage so that the Activity screen shows history from previous sessions.
// Entries are appended in chronological order (oldest first) so auditview.Feed's
// own internal ordering (newest-first via Recent) stays correct.
func (a *App) LoadAuditIntoFeed() {
	// The trail is newest first; Append wants the oldest first.
	entries, err := a.store.AuditTrail()
	if err != nil {
		a.log.Error("audit: load feed", "err", err)
		return
	}
	for i := len(entries) - 1; i >= 0; i-- {
		auditview.Feed.Append(entries[i])
	}
	a.log.Info("audit: loaded persisted entries into feed", "count", len(entries))
}
