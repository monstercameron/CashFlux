// SPDX-License-Identifier: MIT

package store

import "github.com/monstercameron/CashFlux/internal/auditlog"

// AuditTrail returns the whole history, newest first by time.
func (s *SQLiteStore) AuditTrail() ([]auditlog.Entry, error) {
	entries, err := loadRows[auditlog.Entry](s.db, "audit_log")
	auditlog.Sort(entries)
	return entries, err
}
