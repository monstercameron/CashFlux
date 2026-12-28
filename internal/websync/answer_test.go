// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// The app closes at some moment while it saves the answer to a question. It then has the whole answer or
// nothing of it. With a part of it, a device showed the household of the others while its removal of an
// account still waited, and the next answer put a payment on an account that was gone.
func TestAnAnswerIsSavedWholeOrNotAtAll(t *testing.T) {
	const moments = 12
	for _, how := range []settings.Resolution{settings.ResolveServer, settings.ResolveCombine, settings.ResolveHere} {
		for left := range moments + 1 {
			homeStory(t, fmt.Sprintf("%s, closed after %d", how, left), 2, func(r *homeRun) {
				r.must(0, "pays from the account", homeBuy("late", "spare", "USD", "c0", 15_98, r.first))
				a, b := r.devs[0], r.devs[1]
				a.must("save", a.keeper.Save(r.ctx))
				a.sync(r.ctx)
				r.must(1, "removes the account", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
					return h.Accounts.Remove(ctx, "spare")
				})
				b.must("save", b.keeper.Save(r.ctx))
				b.sync(r.ctx)
				asked, err := b.syncer.Conflict(r.ctx)
				b.must("conflict", err)
				before, writes := homeBooks(b.data()), 0
				b.drawer.setFailSet(func(map[string]string) error {
					if writes++; writes > left {
						return errors.New("the app is closed")
					}
					return nil
				})
				_ = b.syncer.Resolve(r.ctx, asked.ID, how)
				if left == moments && writes > left {
					t.Errorf("an answer is %d writes, and this test closes the app only at %d of them", writes, moments)
				}
				b = r.reopen(1)
				open, err := b.syncer.Conflict(r.ctx)
				b.must("conflict", err)
				same := len(homeDiff(before, homeBooks(b.data()))) == 0
				if open.ID != "" && !same {
					t.Errorf("the question is still there, and the household is another one")
				}
				if open.ID == "" && how != settings.ResolveHere && same {
					t.Errorf("the question is gone, and the household is as before")
				}
				r.meet()
				for i, d := range r.devs {
					has := map[string]bool{}
					for _, x := range d.data().Accounts {
						has[x.ID] = true
					}
					for _, x := range d.data().Transactions {
						if !has[x.AccountID] {
							t.Errorf("device %c has the payment %s on the account %s, which is gone", 'a'+i, x.ID, x.AccountID)
						}
					}
				}
			})
		}
	}
}
