// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// sendTogether syncs all devices at once and lets none of them send before each of them wants to: all have read the
// same state of the server by then, and each believes that it is the only one with something new.
func sendTogether(ctx context.Context, t *testing.T, devs []*reviewDevice) {
	t.Helper()
	var ready, done sync.WaitGroup
	ready.Add(len(devs))
	open := make(chan struct{})
	go func() {
		ready.Wait()
		close(open)
	}()
	for _, d := range devs {
		d.must("save", d.keeper.Save(ctx))
		var first sync.Once
		d.caller.setHook(func(callCtx context.Context, method string) error {
			if method != backendrpc.MethodBlobSyncAppendChanges {
				return nil
			}
			first.Do(ready.Done)
			select {
			case <-open:
				return nil
			case <-callCtx.Done():
				return callCtx.Err()
			case <-time.After(time.Minute):
				t.Error("not every device wanted to send")
				return nil
			}
		})
		done.Go(func() {
			if err := d.syncer.SyncNow(ctx); err != nil {
				t.Logf("%s: %v", d.devID, err) // it may have to come back, which the test does next
			}
		})
	}
	done.Wait()
	for _, d := range devs {
		d.caller.setHook(nil)
	}
}

// Devices send at the very same moment. The server takes one after the other, and whoever comes second learns of the
// first before its changes count. So a due date has one payment, and a line of a file is there once. It ends like one
// sync after the other, also with the question that there is then.
func TestDevicesThatSendAtTheSameMoment(t *testing.T) {
	type step = func(context.Context, *reviewDevice)
	pay := func(ctx context.Context, d *reviewDevice) {
		_, err := d.host.Recurring.Pay(ctx, recurring.Payment{ID: "auto0", Due: reviewDay(9)})
		d.must("pay", err)
	}
	post := func(ctx context.Context, d *reviewDevice) {
		_, err := d.host.Recurring.PostDue(ctx)
		d.must("post", err)
	}
	file := func(ctx context.Context, d *reviewDevice) {
		d.addFile(ctx, "file-"+d.devID, "chk", bankCSV(statement...), nil)
	}
	const once, all = -12_00, 2 * (-12_00 - 12_01 - 12_02) // the three bills are due every week, and two weeks are open
	var lines int64
	for _, l := range statement {
		lines += int64(l.dollars) * 100
	}
	for _, c := range []struct {
		name string
		do   []step // of each device
		new  int    // payments that are there afterwards
		sum  int64  // and what they come to
		asks bool   // the payment by hand has another day than the booking of the app, so somebody has to say which
	}{
		{"both pay one bill by hand", []step{pay, pay}, 1, once, false},
		{"both post what is due", []step{post, post}, 6, all, false},
		{"one pays, the other posts", []step{pay, post}, 6, all, true},
		{"three post what is due", []step{post, post, post}, 6, all, false},
		{"both add one file", []step{file, file}, len(statement), lines, false},
		{"one pays, one posts, one adds a file", []step{pay, post, file}, 6 + len(statement), all + lines, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			devs := reviewCluster(t, ctx, "same", seedReviewHouseholdWithAutopost(t), []string{"c", "d"}[:len(c.do)-2]...)
			was := map[string]bool{}
			for _, x := range devs[0].data().Transactions {
				was[x.ID] = true
			}
			for i, do := range c.do {
				do(ctx, devs[i])
			}
			sendTogether(ctx, t, devs)
			if c.asks {
				settled := 0
				for range 2 {
					for _, d := range devs {
						if d.sync(ctx) == settings.SyncConflict {
							settled++
							d.must("combine", d.combine(ctx))
						}
					}
				}
				if settled != 1 {
					t.Errorf("%d questions, want 1", settled)
				}
				post(ctx, devs[0]) // as the app does whenever it opens: it books what gave way
			}
			meet(ctx, t, devs)
			for _, d := range devs {
				n, sum := 0, int64(0)
				for _, x := range d.data().Transactions {
					if !was[x.ID] {
						n, sum = n+1, sum+x.Amount.Amount
					}
				}
				if n != c.new || sum != c.sum {
					t.Errorf("%s has %d new payments of %d, want %d of %d", d.devID, n, sum, c.new, c.sum)
				}
			}
		})
	}
}
