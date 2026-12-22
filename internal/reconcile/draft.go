// SPDX-License-Identifier: MIT

package reconcile

// DraftKey is the name of the saved value that holds an account's unfinished reconciliation.
func DraftKey(accountID string) string { return "cashflux:reconcile:draft:" + accountID }
