package txnform

import "github.com/monstercameron/CashFlux/internal/domain"

// EffectiveDefaultAccount picks the starting account for QuickAdd. When the
// user opens Add transaction from a single-account register view (filtered by
// filteredAccountID), that active account wins over the household default so
// card/savings entries do not silently post to checking. Archived or unknown
// account IDs fall back to appDefault.
func EffectiveDefaultAccount(accounts []domain.Account, appDefault, filteredAccountID string) string {
	if filteredAccountID != "" {
		for _, a := range accounts {
			if a.ID == filteredAccountID && !a.Archived {
				return a.ID
			}
		}
	}
	return appDefault
}
