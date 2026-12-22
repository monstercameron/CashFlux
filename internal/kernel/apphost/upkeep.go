// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
)

func init() {
	appstate.NewUpkeep = func(app *appstate.App) (appstate.Upkeep, error) {
		host, err := New(app, Options{})
		if err != nil {
			return nil, err
		}
		return upkeep{host.Recurring, loans.NewOld(host.Kernel)}, nil
	}
}

// upkeep does the work on recurring items and loans for the parts of the App that still save by
// themselves.
type upkeep struct {
	recurring recurring.API
	loans     loans.OldAPI
}

func (u upkeep) Settle(ctx context.Context, payments []string) error {
	_, err := u.loans.Settle(ctx, payments)
	return err
}

func (u upkeep) Match(ctx context.Context) error {
	_, err := u.recurring.Match(ctx)
	return err
}

func (u upkeep) PostDue(ctx context.Context) ([]string, error) {
	posted, err := u.recurring.PostDue(ctx)
	var failed []string
	for _, notice := range posted.Notices {
		if notice.Code == recurring.NoticeNotPosted {
			failed = append(failed, fmt.Sprint(notice.Args[0]))
		}
	}
	return failed, err
}
