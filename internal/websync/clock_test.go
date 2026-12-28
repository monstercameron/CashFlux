// SPDX-License-Identifier: MIT

package websync_test

import (
	"io"
	"os"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
)

// The devices of these tests do not go by the clock of the computer. What is due, which month it is and what counts
// as old would then depend on when somebody runs them, and a test that lets an hour pass failed in the last hour of
// a day. Their time begins at testStart and goes on from there. Only what waits for something, such as a deadline,
// and the server take the real time.

// testStart is when the tests begin. SYNC_TEST_START sets another time, such as 2026-12-31T23:59:58-05:00, to see
// that they pass then as well.
var testStart = func() time.Time {
	if at, err := time.Parse(time.RFC3339, os.Getenv("SYNC_TEST_START")); err == nil {
		return at
	}
	return time.Date(2026, 5, 14, 10, 0, 0, 0, time.UTC)
}()

var reallyBegan = time.Now()

// testNow is the time on the clock of a device.
func testNow() time.Time { return testStart.Add(time.Since(reallyBegan)) }

// newTestApp returns an app of a device, on that time.
func newTestApp(log io.Writer, sample bool) (*appstate.App, error) {
	app, err := appstate.New(log, sample)
	if err == nil {
		app.SetClock(testNow)
	}
	return app, err
}
