// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package wholeapp

import (
	"html"
	"io"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	framework "github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/webui"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// app is the whole app on a household, at a moment.
type app struct {
	host    *apphost.Host
	commits *design.Commits
	ui      *framework.App
}

// english is one for all households, because its texts take megabytes.
var english = i18n.DefaultBundle()

func newApp(tb testing.TB, records store.Dataset, now time.Time) *app {
	tb.Helper()
	runtime.GOMAXPROCS(1) // as in a browser, see webuitest
	state, err := appstate.New(io.Discard, false)
	if err != nil {
		tb.Fatal(err)
	}
	state.SetClock(func() time.Time { return now })
	if err := state.Store().Load(records); err != nil {
		tb.Fatal(err)
	}
	a := &app{commits: design.NewCommits()}
	observers := []kernel.Observer{a.commits}
	if a.host, err = apphost.New(state, apphost.Options{Observers: observers, Settings: device.New(state, device.Options{Observers: observers})}); err != nil {
		tb.Fatal(err)
	}
	a.ui = webui.New(a.host, a.commits, webui.Options{Translate: func(key string, args ...any) string { return english.T(i18n.English, key, args...) }})
	return a
}

// quiet leaves out what the test kit says about selectors, and lets a page be put away before the test ends: hundreds
// of open pages take gigabytes.
type quiet struct {
	testing.TB
	closing []func()
}

func (tb *quiet) Cleanup(f func()) { tb.closing = append(tb.closing, f) }

func (tb *quiet) close() {
	for _, f := range slices.Backward(tb.closing) {
		f()
	}
}

func (tb *quiet) Errorf(format string, args ...any) {
	if !strings.HasPrefix(format, "testkit: %s %q uses a selector") {
		tb.TB.Errorf(format, args...)
	}
}

// screen is what a page showed when it stood still.
type screen struct{ source string }

// open shows an address, waits until the page stands still, and puts it away again.
func (a *app) open(tb testing.TB, address string) *screen {
	tb.Helper()
	kit := &quiet{TB: tb}
	defer kit.close()
	env := testkit.New(kit, testkit.WithApp(a.ui), testkit.InitialURL(address), testkit.WithLocale("en"))
	env.SetReducedMotion(true)
	page := env.MountApp()
	last, same := "", 0
	for range 3000 {
		env.Flush()
		now := page.HTML()
		if now == last && !strings.Contains(now, `aria-busy="true"`) && !strings.Contains(now, "data-row-room") {
			if same++; same > 6 {
				return &screen{now}
			}
		} else {
			same = 0
		}
		last = now
		runtime.Gosched()
		time.Sleep(time.Millisecond)
	}
	tb.Fatalf("%s does not come to rest", address)
	return nil
}

var (
	unread = regexp.MustCompile(`(?s)<(style|script|svg)[^>]*>.*?</(style|script|svg)>`)
	blocks = regexp.MustCompile(`</?(div|p|li|ul|ol|tr|td|th|table|section|header|footer|main|nav|h[1-6]|dl|dt|dd|button|a|label|article|aside|form|fieldset|legend|option|summary|details|caption|figcaption|output)\b[^>]*>`)
	// Some places write $5.00 and others $5.
	noCents = regexp.MustCompile(`(\$[\d,]+)\.00\b`)
	marks   = regexp.MustCompile(`<[^>]*>`)
)

// says is the text of the page and of the drawer over it, without the frame around it, with one space between words
// and no cents in amounts that have none.
func (s *screen) says() string {
	source, drawer := s.source, ""
	if at := strings.Index(source, `role="dialog"`); at >= 0 {
		start, end := strings.LastIndex(source[:at], "<"), len(source)
		if main := strings.Index(source, "<main"); main > start {
			end = main
		}
		drawer = " =DRAWER= " + source[start:end]
	}
	if at := strings.Index(source, "<main"); at >= 0 {
		source = source[at:]
	}
	text := unread.ReplaceAllString(source+drawer, " ")
	text = marks.ReplaceAllString(blocks.ReplaceAllString(text, " "), "")
	text = strings.NewReplacer("\u2060", "", "\u00a0", " ", "\u202f", " ").Replace(html.UnescapeString(text))
	return noCents.ReplaceAllString(strings.Join(strings.Fields(text), " "), "$1")
}
