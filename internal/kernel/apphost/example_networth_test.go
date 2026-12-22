// SPDX-License-Identifier: MIT

package apphost

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/attribution"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
)

// legs are the steps of the new page as the old screen names them.
var legs = map[networth.StepKind]attribution.LegKind{
	networth.Kept: attribution.LegMoneyKept, networth.Market: attribution.LegMarketMovement, networth.Paid: attribution.LegDebtPaidDown,
	networth.Borrowed: attribution.LegNewDebt, networth.Values: attribution.LegRevaluation, networth.Rounding: attribution.LegResidual,
}

// TestNetWorthOfTheExample holds the page against the old screen, against sums of its own and against
// what is recorded, for every time range.
func TestNetWorthOfTheExample(t *testing.T) {
	e := theExample(t)
	api, before := networth.New(e.Kernel), networth.NewOld(e.Kernel)
	var out bytes.Buffer
	for _, months := range networth.Windows() {
		view := networth.View{Months: months, Adjustment: corrected}
		page, err := api.Page(t.Context(), view)
		if err != nil {
			t.Fatal(err)
		}
		old, err := before.OldPage(t.Context(), view)
		if err != nil {
			t.Fatal(err)
		}
		e.likeTheOldScreen(t, page, old)
		e.history(t, api, page)
		writeNetWorth(&out, page, old)
	}
	compareWithRecorded(t, "networth.txt", &out)
}

func (e *example) likeTheOldScreen(t *testing.T, page networth.Page, old networth.OldPage) {
	t.Helper()
	if old.Net.Amount != page.Net.Amount || old.Assets.Amount != page.Own.Total.Amount || old.Debts.Amount != page.Owe.Total.Amount {
		t.Errorf("%d months: the old screen has %v, %v, %v and the new page %v, %v, %v", page.Window.Months, old.Net, old.Assets, old.Debts, page.Net, page.Own.Total, page.Owe.Total)
	}
	// The old screen begins on the first of a month, also when the first record is later.
	if !old.Window.From.Equal(page.Window.From) && (page.Window.Months != networth.AllTime || old.Window.From.After(page.Window.From)) {
		t.Errorf("%d months: the old screen begins on %v and the new page on %v", page.Window.Months, old.Window.From, page.Window.From)
	}
	if old.Bridge.StartMinor != page.Start.Amount || old.Bridge.EndMinor != page.Net.Amount.Amount {
		t.Errorf("%d months: the old screen goes from %d to %d and the new page from %v to %v", page.Window.Months, old.Bridge.StartMinor, old.Bridge.EndMinor, page.Start, page.Net)
	}
	steps := map[attribution.LegKind]int64{}
	for _, step := range page.Steps {
		steps[legs[step.Kind]] = step.Amount.Amount
	}
	for _, leg := range attribution.BridgeLegOrder {
		if old.Bridge.Leg(leg) != steps[leg] {
			t.Errorf("%d months: %s was %d and is %d", page.Window.Months, leg, old.Bridge.Leg(leg), steps[leg])
		}
	}
	points := map[string]networth.Point{}
	for _, point := range page.Points[:len(page.Points)-1] {
		points[day(point.Day)] = point
	}
	for _, was := range old.Points[:len(old.Points)-1] {
		if was.At.Before(page.Window.From) {
			continue
		}
		if is, ok := points[day(was.At)]; !ok || is.Net.Amount != was.NetMinor || is.Own.Amount != was.AssetsMinor || is.Owe.Amount != was.LiabilitiesMinor {
			t.Errorf("%d months: on %s the old screen has %d, %d, %d and the new page %+v", page.Window.Months, day(was.At), was.NetMinor, was.AssetsMinor, was.LiabilitiesMinor, is)
		}
	}
}

// history checks each point against sums of its own, and that every stretch begins and ends with
// the amounts of the picture.
func (e *example) history(t *testing.T, api networth.API, page networth.Page) {
	t.Helper()
	last := len(page.Points) - 1
	for i, point := range page.Points {
		cutoff := point.Day
		if i == last {
			cutoff = e.tomorrow
		}
		if own, owe := e.sheet(t, cutoff); point.Own.Amount != own || point.Owe.Amount != owe || point.Net.Amount != own-owe {
			t.Errorf("%d months: %s is %+v, and the accounts add up to %d and %d", page.Window.Months, day(point.Day), point, own, owe)
		}
		if i == 0 {
			continue
		}
		e.stretch(t, api, page.Points[i-1], point)
		e.stretch(t, api, page.Points[0], point)
	}
}

func (e *example) stretch(t *testing.T, api networth.API, from, to networth.Point) {
	t.Helper()
	change, err := api.Between(t.Context(), networth.Stretch{From: from.Day, To: to.Day, Adjustment: corrected})
	if err != nil {
		t.Fatalf("%s to %s: %v", day(from.Day), day(to.Day), err)
	}
	sum := change.Start.Amount
	for _, step := range change.Steps {
		sum += step.Amount.Amount
	}
	if change.Start != from.Net || change.End != to.Net || sum != to.Net.Amount {
		t.Errorf("%s to %s: from %v to %v and the steps lead to %d; the picture has %v and %v", day(from.Day), day(to.Day), change.Start, change.End, sum, from.Net, to.Net)
	}
}

func writeNetWorth(out *bytes.Buffer, page networth.Page, old networth.OldPage) {
	fmt.Fprintf(out, "%d months, %s to %s: %v to %s, %s %v\n", page.Window.Months, day(page.Window.From), day(page.Window.To), page.Start, total(page.Net), page.Answer.Way, page.Answer.Change)
	for _, step := range page.Steps {
		fmt.Fprintf(out, "  %-9s %v\n", step.Kind, step.Amount)
	}
	if page.Window.Months == 1 { // Each day of this month, which would hide the months below.
		return
	}
	for _, point := range page.Points {
		fmt.Fprintf(out, "  %s %v = %v - %v\n", day(point.Day), point.Net, point.Own, point.Owe)
	}
	if page.Window.Months != networth.AllTime {
		return
	}
	for _, account := range page.Accounts {
		fmt.Fprintf(out, "  %s (%s): holds %v, counts %v of its side %d%%, checked %s", account.Name, account.Kind, account.Held, account.End, account.Percent, day(account.Checked))
		for _, note := range []struct {
			set  bool
			text string
		}{{account.Owed, "owed"}, {account.Old, "old"}, {account.Stated, "stated"}, {account.LeftOut != "", "left out: " + string(account.LeftOut)}} {
			if note.set {
				out.WriteString(", " + note.text)
			}
		}
		out.WriteByte('\n')
	}
	reserve := page.Reserve
	fmt.Fprintf(out, "  reserve %v, a month costs %s over %d months, lasts %d tenths of a month\n", reserve.Cash, total(reserve.Spending), reserve.Months, reserve.Tenths)
	rest := old.Quality
	fmt.Fprintf(out, "  %d accounts counted, %d to check, longest unchecked by hand %q, largest %q with %d of 10000\n", rest.AccountsIncluded, len(rest.Stale), rest.OldestManual.Name, rest.Dominant.Name, rest.Dominant.ShareOfSideBips)
}
