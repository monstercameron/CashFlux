// SPDX-License-Identifier: MIT

package notifications_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/notify"
)

// An alert of somebody who left stays in their name while it is read as that of the heir or of everybody, so that
// an Undo finds it as it was. When the rule is for somebody else now, so is the alert.
func TestCheckLeavesTheNameOfWhoLeft(t *testing.T) {
	for _, c := range []struct{ heir, rule, stored, read string }{
		{"", "", "ben", ""},
		{"ana", "ana", "ben", "ana"},
		{"", "ana", "ana", "ana"},
	} {
		t.Run(fmt.Sprintf("heir %q, rule for %q", c.heir, c.rule), func(t *testing.T) {
			f, n := household(t)
			ruleFor := func(member string) string {
				return fmt.Sprintf(`{"enabled":{},"members":{"default-large":%q}}`, member)
			}
			f.Store.Write(t, "settingskv", notify.RuleConfigKey(), ruleFor("ben"))
			check(t, n)
			if got := find(t, page(t, n, notifications.Lens{}), sofa).MemberID; got != "ben" {
				t.Fatalf("the alert is for %q", got)
			}
			if _, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.leave", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				if _, err := kernel.Delete(tx, kernel.Members, "ben"); err != nil {
					return err
				}
				if err := kernel.SetValue(tx, kernel.SettingValues, notify.RuleConfigKey(), ruleFor(c.rule)); err != nil || c.heir == "" {
					return err
				}
				return kernel.SetValue(tx, kernel.Values, kernel.HeirKey("ben"), c.heir)
			}}); err != nil {
				t.Fatal(err)
			}
			check(t, n)
			if got := find(t, page(t, n, notifications.Lens{}), sofa).MemberID; got != c.read {
				t.Errorf("the alert is read as that of %q, want %q", got, c.read)
			}
			raw := strings.ReplaceAll(f.Store.Dump()["appkv"]["cashflux:notify:feed"], `\`, "")
			_, alert, _ := strings.Cut(raw, sofa)
			if alert, _, _ = strings.Cut(alert, `{"id"`); !strings.Contains(alert, `"memberId":"`+c.stored+`"`) {
				t.Errorf("the stored alert is not that of %q: %s", c.stored, alert)
			}
		})
	}
}
