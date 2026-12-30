// SPDX-License-Identifier: MIT

package goals

import "testing"

// A record that cannot be read is an error on every page. A total that leaves it out would be a wrong
// figure that looks right.
func TestReadingADamagedRecordIsAnError(t *testing.T) {
	for _, table := range []string{"goals", "accounts", "transactions"} {
		t.Run(table, func(t *testing.T) {
			f, api := household(t, wish("bike", on(2027, 6, 1)))
			f.Unreadable("a record is damaged on purpose")
			f.Store.Write(t, table, "damaged", "damaged")
			for what, read := range map[string]func() error{
				"the page":     func() error { _, err := api.Page(t.Context(), View{}); return err },
				"a goal":       func() error { _, err := api.Goal(t.Context(), "bike"); return err },
				"the proposal": func() error { _, err := api.Proposal(t.Context(), ProposalAsk{}); return err },
				"the trial":    func() error { _, err := api.Trial(t.Context(), "bike"); return err },
			} {
				if read() == nil {
					t.Errorf("%s passed over a damaged record", what)
				}
			}
		})
	}
	f, api := household(t, wish("bike", on(2027, 6, 1)))
	f.Unreadable("a record is damaged on purpose")
	f.Store.Write(t, "transactions", "damaged", "damaged")
	if _, err := api.PreviewSetAside(t.Context(), SetAside{ID: "a", GoalID: "bike", FromID: "checking", AccountID: "savings", Amount: some(100)}); err == nil {
		t.Error("the preview names balances without a payment that cannot be read")
	}
}
