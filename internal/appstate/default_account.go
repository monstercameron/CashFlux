// SPDX-License-Identifier: MIT

package appstate

// DefaultAccountID returns the saved household fallback account for new
// transactions. Missing or archived IDs are returned as stored; selection
// ignores them without rewriting the setting.
func (a *App) DefaultAccountID() string {
	return a.Settings().DefaultAccountID
}
