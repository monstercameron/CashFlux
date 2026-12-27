// SPDX-License-Identifier: MIT

package sweep

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/savings"
)

func day(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }

// proved calls check with every line of numbers that formal/lean/generate/Accounts.lean wrote.
func proved(t *testing.T, name string, check func(t *testing.T, n []int64)) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", name))
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for line := range strings.Lines(string(raw)) {
		var n []int64
		for field := range strings.SplitSeq(strings.TrimSpace(line), "\t") {
			v, err := strconv.ParseInt(field, 10, 64)
			if err != nil {
				t.Fatalf("%q: %v", line, err)
			}
			n = append(n, v)
		}
		check(t, n)
		count++
	}
	if count < 300 {
		t.Fatalf("%s has only %d lines", name, count)
	}
}

func TestExcessMatchesTheProvedModel(t *testing.T) {
	proved(t, "sweep.tsv", func(t *testing.T, n []int64) {
		if got, err := Excess(n[0], n[1], n[2]); err != nil || got != n[3] {
			t.Errorf("Excess%v = %d, %v", n, got, err)
		}
	})
	if _, err := Excess(1, math.MaxInt64, 1); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("too much to keep: %v", err)
	}
}

func TestRoundUpsMatchTheProvedModel(t *testing.T) {
	proved(t, "round-up.tsv", func(t *testing.T, n []int64) {
		if got := savings.RoundUpDelta(n[0], n[1]); got != n[2] {
			t.Errorf("RoundUpDelta%v = %d", n, got)
		}
	})
}

func TestRoundUpsCountTheExpensesOfOneAccount(t *testing.T) {
	spend := func(account string, d int, amount int64) domain.Transaction {
		return domain.Transaction{AccountID: account, Date: day(d), Amount: money.New(amount, "USD")}
	}
	transfer, correction := spend("a", 5, -1_10), spend("a", 5, -1_10)
	transfer.TransferAccountID = "b"
	correction.BalanceCheckpointAt = day(5)
	all := []domain.Transaction{
		spend("a", 1, -3_47), spend("a", 31, -9_01), spend("a", 5, -2_00), // 0.53, 0.99 and nothing
		spend("a", 5, 1_10), spend("b", 5, -1_10), transfer, correction, spend("a", 32, -1_10),
	}
	got, err := RoundUps(all, "a", 100, day(1), day(32))
	if err != nil || got != 1_52 {
		t.Errorf("round-ups = %d, %v, want 152", got, err)
	}
	if _, err := RoundUps([]domain.Transaction{spend("a", 5, math.MinInt64)}, "a", 100, day(1), day(9)); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("an amount without a positive: %v", err)
	}
	half := []domain.Transaction{spend("a", 5, -1), spend("a", 5, -1), spend("a", 5, -1)}
	if _, err := RoundUps(half, "a", math.MaxInt64, day(1), day(9)); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("a sum that is too large: %v", err)
	}
}

func TestFits(t *testing.T) {
	checking := domain.Account{ID: "a", Type: domain.TypeChecking, Currency: "USD"}
	with := func(change func(*domain.Account)) domain.Account {
		other := domain.Account{ID: "b", Type: domain.TypeSavings, Currency: "USD"}
		change(&other)
		return other
	}
	for name, c := range map[string]struct {
		to   domain.Account
		want bool
	}{
		"savings":        {with(func(*domain.Account) {}), true},
		"a card":         {with(func(a *domain.Account) { a.Type, a.Class = domain.TypeCreditCard, domain.ClassLiability }), true},
		"itself":         {checking, false},
		"archived":       {with(func(a *domain.Account) { a.Archived = true }), false},
		"a house":        {with(func(a *domain.Account) { a.Type = domain.TypeProperty }), false},
		"other currency": {with(func(a *domain.Account) { a.Currency = "EUR" }), false},
	} {
		if got := Fits(checking, c.to); got != c.want {
			t.Errorf("to %s: %v, want %v", name, got, c.want)
		}
	}
	if Fits(with(func(a *domain.Account) { a.Type, a.Class = domain.TypeCreditCard, domain.ClassLiability }), checking) {
		t.Error("money can be swept out of a card")
	}
}

func TestDueCountsCalendarDays(t *testing.T) {
	west, east := time.FixedZone("west", -7*3600), time.FixedZone("east", 14*3600)
	for name, c := range map[string]struct {
		last  string
		today time.Time
		want  bool
	}{
		"never":                     {"", day(1), true},
		"not a date":                {"soon", day(1), true},
		"a day early":               {"2026-03-01T00:00:00Z", time.Date(2026, 3, 30, 23, 59, 0, 0, time.UTC), false},
		"on the day":                {"2026-03-01", day(31), true},
		"a day early in the west":   {"2026-03-01T00:00:00Z", time.Date(2026, 3, 30, 20, 0, 0, 0, west), false},
		"on the day in the east":    {"2026-03-01T00:00:00Z", time.Date(2026, 3, 31, 0, 30, 0, 0, east), true},
		"written in the east":       {"2026-03-02T01:00:00+14:00", time.Date(2026, 3, 31, 23, 59, 0, 0, time.UTC), false},
		"written in the west":       {"2026-03-01T23:00:00-07:00", day(31), true},
		"written in the east, then": {"2026-03-02T01:00:00+14:00", day(32), true},
	} {
		if got := Due(domain.SweepRule{Enabled: true, LastProposed: c.last}, c.today); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if Due(domain.SweepRule{}, day(1)) {
		t.Error("a paused rule is due")
	}
}

func TestReserved(t *testing.T) {
	account := domain.Account{ID: "a", Currency: "USD"}
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.5})}
	goal := func(amounts ...money.Money) domain.Goal {
		g := domain.Goal{ID: "g"}
		for _, amount := range amounts {
			g.Allocations = append(g.Allocations, domain.GoalAllocation{AccountID: "a", Amount: amount})
		}
		return g
	}
	earmark := func(account string, amount money.Money) domain.Earmark {
		return domain.Earmark{DestinationID: account, Amount: amount, Currency: "USD"}
	}
	got, err := Reserved(account, []domain.Goal{goal(money.New(10_00, "USD"), money.New(2_00, "EUR"))},
		[]domain.Earmark{earmark("a", money.New(5_00, "")), earmark("b", money.New(9_00, "USD"))}, nil, rates)
	if err != nil || got != money.New(18_00, "USD") {
		t.Errorf("reserved = %v, %v, want 18.00", got, err)
	}
	planned := func(from, to string, amount money.Money) domain.Earmark {
		e := earmark(to, amount)
		e.FromID = from
		return e
	}
	// The money for the card is still here. What comes from elsewhere is not here yet.
	// A waiting transfer to an archived destination counts nowhere.
	accounts := map[string]domain.Account{
		"a":        account,
		"card":     {ID: "card", Currency: "USD", Class: domain.ClassLiability},
		"b":        {ID: "b", Currency: "USD"},
		"archived": {ID: "archived", Currency: "USD", Archived: true},
	}
	got, err = Reserved(account, nil, []domain.Earmark{
		planned("a", "card", money.New(600_00, "USD")),
		planned("a", "b", money.New(50_00, "USD")),
		planned("a", "archived", money.New(200_00, "USD")),
		planned("b", "a", money.New(9_00, "USD")),
	}, accounts, rates)
	if err != nil || got != money.New(650_00, "USD") {
		t.Errorf("with transfers that wait, reserved = %v, %v, want 650.00", got, err)
	}
	yen := money.New(1, "JPY")
	most := money.New(math.MaxInt64, "USD")
	for name, c := range map[string]struct {
		goals    []domain.Goal
		earmarks []domain.Earmark
	}{
		"a goal in a currency without a rate": {[]domain.Goal{goal(yen)}, nil},
		"a plan in a currency without a rate": {nil, []domain.Earmark{earmark("a", yen)}},
		"more than there can be":              {[]domain.Goal{goal(most)}, []domain.Earmark{earmark("a", most)}},
		"more than can leave":                 {nil, []domain.Earmark{planned("a", "b", most), planned("a", "c", most)}},
	} {
		if got, err := Reserved(account, c.goals, c.earmarks, nil, rates); err == nil {
			t.Errorf("%s: %v without an error", name, got)
		}
	}
}

func TestUnitIsAWholeUnitOrAHundred(t *testing.T) {
	for _, tt := range []struct {
		code  string
		units currency.Units
		want  int64
	}{
		{"USD", nil, 100}, {"KWD", nil, 1000}, {"KRW", nil, 100}, {"JPY", nil, 100},
		{"KWD", currency.Units{"KWD"}, 100}, {"KRW", currency.Units{"KRW"}, 100},
	} {
		if got := Unit(tt.code, tt.units); got != tt.want {
			t.Errorf("Unit(%s, %v) = %d, want %d", tt.code, tt.units, got, tt.want)
		}
	}
}
