// SPDX-License-Identifier: MIT

package syncstate

import (
	"testing"
	"time"
)

func TestWatchPaceWaitsLongerAfterEachFailure(t *testing.T) {
	var p WatchPace
	for _, want := range []time.Duration{0, 2, 4, 8, 10, 10} {
		if got := p.Pause(2, 10, 0.5); got != want {
			t.Fatalf("the pause is %d, want %d", got, want)
		}
		p.Failed()
	}
	p.Hurry()
	if got := p.Pause(2, 10, 0.5); got != 0 {
		t.Errorf("the pause after somebody came back is %d", got)
	}
	p.Failed()
	if p.Works() || p.Pause(2, 10, 0.5) != 0 {
		t.Error("a stream that works leaves something behind")
	}
}

func TestWatchPaceIsNotTheSameForEveryDevice(t *testing.T) {
	var p WatchPace
	if got := p.Pause(100, 1000, 0.9); got != 0 {
		t.Errorf("the first try waits %d", got)
	}
	p.Failed()
	for chance, want := range map[float64]time.Duration{0: 70, 0.5: 100} {
		if got := p.Pause(100, 1000, chance); got != want {
			t.Errorf("with chance %v the pause is %d, want %d", chance, got, want)
		}
	}
}

// A server that renews every sign-in and refuses each renewed one gets one try at once, and then the
// usual pauses. The person hears of it once.
func TestWatchPaceOfARenewedSignInThatIsRefused(t *testing.T) {
	var p WatchPace
	for n, want := range []time.Duration{0, 2, 4, 8, 16} {
		if told := p.Refused(); told != (n == 3) {
			t.Errorf("refusal %d: tell the person is %v", n+1, told)
		}
		if got := p.Pause(2, 100, 0.5); got != want {
			t.Errorf("refusal %d: the pause is %d, want %d", n+1, got, want)
		}
		if p.SignInAgain() != (n >= 3) {
			t.Errorf("refusal %d: sign in again is %v", n+1, p.SignInAgain())
		}
	}
	if !p.Works() || p.SignInAgain() || p.Pause(2, 100, 0.5) != 0 {
		t.Error("the stream works, and the refusals still count")
	}
	if p.Refused() || p.Pause(2, 100, 0.5) != 0 {
		t.Error("the next refusal is not the first")
	}
}

// Without a renewed sign-in there is nothing to try at once, and nothing to tell.
func TestWatchPaceWithoutARenewedSignIn(t *testing.T) {
	var p WatchPace
	for n, want := range []time.Duration{2, 4, 8, 16, 32, 64} {
		if p.Refused() {
			t.Errorf("refusal %d tells the person", n+1)
		}
		p.NotRenewed()
		if got := p.Pause(2, 100, 0.5); got != want {
			t.Errorf("refusal %d: the pause is %d, want %d", n+1, got, want)
		}
	}
	p.NotRenewed()
	if p.SignInAgain() {
		t.Error("the person was told")
	}
}
