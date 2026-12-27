// SPDX-License-Identifier: MIT

package apphost_test

import (
	"context"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// TestLongQuestionsOfferTheBrowserATurn counts the turns in the longest questions of the pages. Two that
// run at the same time only let the browser in when both of them stop, so one without a turn makes the
// other's worthless: the page neither draws nor answers a tap until it is done.
func TestLongQuestionsOfferTheBrowserATurn(t *testing.T) {
	for _, question := range []struct {
		name string
		ask  func(context.Context, *apphost.Host) error
		want int
	}{
		{"Home", func(ctx context.Context, host *apphost.Host) error {
			_, err := host.Dashboard.Page(ctx, dashboard.View{})
			return err
		}, 12},
		{"Transactions", func(ctx context.Context, host *apphost.Host) error {
			_, err := host.Transactions.Page(ctx, transactions.View{})
			return err
		}, 7},
		{"Allocate", func(ctx context.Context, host *apphost.Host) error {
			_, err := host.Allocation.Plan(ctx, allocation.Ask{})
			return err
		}, 7},
		{"Recurring", func(ctx context.Context, host *apphost.Host) error {
			_, err := host.Recurring.Page(ctx, recurring.View{})
			return err
		}, 7},
		{"what Recurring noticed", func(ctx context.Context, host *apphost.Host) error { _, err := host.Recurring.Review(ctx); return err }, 7},
		{"Goals", func(ctx context.Context, host *apphost.Host) error {
			_, err := host.Goals.Page(ctx, goals.View{})
			return err
		}, 4},
		{"Debt payoff", func(ctx context.Context, host *apphost.Host) error {
			_, err := host.Debt.Page(ctx, debt.View{})
			return err
		}, 2},
		{"Health", func(ctx context.Context, host *apphost.Host) error { _, err := host.Health.Page(ctx); return err }, 4},
		{"Accounts", func(ctx context.Context, host *apphost.Host) error {
			_, err := host.Accounts.Page(ctx, accounts.View{})
			return err
		}, 2},
		{"Reports", func(ctx context.Context, host *apphost.Host) error {
			_, err := host.Reports.Summary(ctx, reports.View{})
			return err
		}, 8},
		{"Rules", func(ctx context.Context, host *apphost.Host) error {
			_, err := host.Rules.Page(ctx, rules.View{})
			return err
		}, 3},
		{"Categories", func(ctx context.Context, host *apphost.Host) error {
			_, err := host.Categories.Page(ctx, categories.View{})
			return err
		}, 2},
		{"Investments", func(ctx context.Context, host *apphost.Host) error {
			_, err := host.Investments.Page(ctx, investments.View{})
			return err
		}, 6},
		{"Net worth", func(ctx context.Context, host *apphost.Host) error {
			_, err := host.NetWorth.Page(ctx, networth.View{})
			return err
		}, 1},
		{"the ready tiles of Studio", func(ctx context.Context, host *apphost.Host) error { _, err := host.Studio.Ready(ctx); return err }, 10},
	} {
		app, _, _ := speedApp3300(t, false)
		turns := 0
		host, err := apphost.New(app, apphost.Options{GiveTurn: func(context.Context) error { turns++; return nil }})
		if err != nil {
			t.Fatal(err)
		}
		// The long table is read first, so that only what is worked out with it is counted.
		if _, err := kernel.Query(t.Context(), host.Kernel, func(r kernel.Reader) (int, error) {
			all, err := kernel.List(r, kernel.Transactions)
			return len(all), err
		}); err != nil {
			t.Fatal(err)
		}
		turns = 0
		if err := question.ask(t.Context(), host); err != nil {
			t.Fatal(err)
		}
		if turns < question.want {
			t.Errorf("%s offers %d turns, want at least %d", question.name, turns, question.want)
		} else {
			t.Logf("%s offers %d turns", question.name, turns)
		}
	}
}
