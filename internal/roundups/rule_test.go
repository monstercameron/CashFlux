// SPDX-License-Identifier: MIT

package roundups

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func on(day int) time.Time { return time.Date(2026, 3, day, 0, 0, 0, 0, time.UTC) }

func bought(id string, day int, minor int64, code string) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "checking", Date: on(day), Amount: money.New(minor, code)}
}

func waits(r Rule, all []domain.Transaction, today int) (sum int64, ofToday []string) {
	change, ofToday := r.Waiting(all, func(id string) bool { return id == "returned" }, on(today), nil)
	for _, m := range change {
		sum += m.Amount
	}
	return sum, ofToday
}

func TestEveryPurchaseWaitsOnce(t *testing.T) {
	all := []domain.Transaction{bought("a", 10, -450, "USD"), bought("b", 18, -1999, "USD")}
	rule := Rule{Enabled: true}.Starting(on(10))
	sum, ofToday := waits(rule, all, 18)
	if sum != 51 || !slices.Equal(ofToday, []string{"b"}) {
		t.Fatalf("got %d and %v", sum, ofToday)
	}
	rule = rule.Starting(on(18), ofToday...)
	if sum, _ = waits(rule, all, 18); sum != 0 {
		t.Errorf("%d waits again after it was set aside", sum)
	}
	all = append(all, bought("c", 18, -310, "USD"))
	if sum, _ = waits(rule, all, 19); sum != 90 {
		t.Errorf("a purchase entered later the same day waits with %d, want 90", sum)
	}
}

func TestWhatDoesNotWait(t *testing.T) {
	transfer := bought("transfer", 12, -450, "USD")
	transfer.TransferAccountID = "savings"
	elsewhere := bought("elsewhere", 12, -450, "USD")
	elsewhere.AccountID = "card"
	all := []domain.Transaction{transfer, elsewhere, bought("income", 12, 450, "USD"), bought("whole", 12, -500, "USD"),
		bought("returned", 12, -450, "USD"), bought("tomorrow", 19, -450, "USD"), bought("before", 9, -450, "USD"), bought("yen", 12, -451, "JPY")}
	rule := Rule{Enabled: true, AccountIDs: []string{"checking"}}.Starting(on(10))
	if sum, ofToday := waits(rule, all, 18); sum != 0 || ofToday != nil {
		t.Errorf("got %d and %v, want nothing", sum, ofToday)
	}
	rule.Enabled = false
	if sum, _ := waits(rule, []domain.Transaction{bought("a", 12, -450, "USD")}, 18); sum != 0 {
		t.Error("a rule that is off collects")
	}
	if got := upToWhole(money.New(math.MinInt64, "USD"), nil); got.Amount != 92 {
		t.Errorf("the largest purchase lacks %v", got)
	}
}

func TestRulesOfOlderVersions(t *testing.T) {
	rule, err := ParseRule(`{"enabled":true,"targetGoalId":"trip","cadence":"weekly","accountIds":["checking"],"lastSweepStamp":"2026-03-10T18:30:00Z"}`)
	if err != nil || !rule.Enabled || rule.TargetGoalID != "trip" {
		t.Fatalf("got %+v, %v", rule, err)
	}
	if got := rule.From(on(18)); !got.Equal(on(11)) {
		t.Errorf("it goes on from %v", got)
	}
	if got := (Rule{}).From(on(18)); !got.Equal(on(1)) {
		t.Errorf("a rule that was never used begins on %v", got)
	}
	raw, err := rule.Starting(on(18), "x").Encode()
	if err != nil {
		t.Fatal(err)
	}
	again, err := ParseRule(raw)
	if err != nil || !again.From(on(20)).Equal(on(18)) || !slices.Equal(again.Counted, []string{"x"}) || again.Cadence != "weekly" {
		t.Errorf("got %+v, %v", again, err)
	}
	if _, err := ParseRule("{"); err == nil {
		t.Error("a broken rule was read")
	}
	if empty, err := ParseRule(" "); err != nil || empty.Enabled {
		t.Errorf("got %+v, %v", empty, err)
	}
}
