// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/kernelread/rounding"
)

// Nobody opened the app from January to April. Whoever moves the change of March, the start of the app or
// somebody who runs the workflow, the page of the workflow names January and February.
func TestTheMonthsARoundUpLeftOutAreNamed(t *testing.T) {
	for name, move := range map[string]func(*undoing) (kernel.Receipt, error){
		"when the app starts": func(u *undoing) (kernel.Receipt, error) {
			moved, err := u.h.Accounts.RunMonthlyRoundUp(u.ctx, "Round-ups")
			if got := rounding.Written(moved.LeftOut); got != "2026-01 2026-02" || moved.Amount != dollars(70) {
				u.t.Errorf("moved %v and left out %q", moved.Amount, got)
			}
			return moved.Receipt, err
		},
		"when somebody runs it": func(u *undoing) (kernel.Receipt, error) {
			ran, err := u.h.Workflows.Run(u.ctx, workflows.RoundUpID, "press")
			return ran.Receipt, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			u := newUndoing(t)
			u.account("s", "Savings", domain.TypeSavings, 0)
			for _, month := range []time.Month{time.January, time.February, time.March} {
				u.ok(u.app.Store().PutTransaction(domain.Transaction{ID: month.String(), AccountID: "a", Date: utcOn(2026, month, 9), Payee: "Shop", Desc: "Shop", Amount: dollars(-4_30), CategoryID: "c-food"}))
			}
			u.ok(u.app.Store().SetSettingKV("cashflux:prefs", `{"roundUpEnabled":true,"roundUpFromAccountId":"a","roundUpToAccountId":"s","roundUpGranularityMinor":100,"roundUpLastPeriod":"2026-01"}`))
			named := func(when, want string) {
				t.Helper()
				page, err := u.h.Workflows.Workflow(u.ctx, workflows.RoundUpID)
				u.ok(err)
				if got := rounding.Written(page.LeftOut); got != want {
					t.Errorf("%s the page names %q, want %q", when, got, want)
				}
			}
			named("before", "2026-01 2026-02")
			r := u.done(move(u))
			named("after", "2026-01 2026-02")
			u.thereAndBack(r)
			named("after an Undo", "2026-01 2026-02")

			again, err := u.h.Workflows.Run(u.ctx, workflows.RoundUpID, "press again")
			u.done(again.Receipt, err)
			u.now = u.now.AddDate(0, 1, 0)
			named("a month later", "")
		})
	}
}
