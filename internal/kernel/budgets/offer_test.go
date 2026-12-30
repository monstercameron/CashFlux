// SPDX-License-Identifier: MIT

package budgets_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func offer(t *testing.T, api budgets.API, ask budgets.CoverAsk) budgets.CoverOffer {
	t.Helper()
	got, err := api.CoverOffer(t.Context(), ask)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func brief(o budgets.CoverOffer) (sources, moves []string) {
	for _, s := range o.Sources {
		sources = append(sources, fmt.Sprintf("%s %t %d kept %d gives %d after %d", s.ID, s.Chosen, s.Free.Amount, s.Kept.Amount, s.Gives.Amount, s.After.Amount))
	}
	for _, m := range o.Moves {
		moves = append(moves, fmt.Sprintf("%s %v %d", m.ToID, m.From, m.FromNext.Amount))
	}
	return sources, moves
}

// A budget that begins next month has no limit yet, so what was spent this month is not over it.
func TestNothingCoversABudgetThatHasNotBegun(t *testing.T) {
	next := limit("next", 9000)
	next.EffectiveFrom = date(time.April, 1)
	f, api := small(t, limit("food", 10000), next)
	kerneltest.Seed(t, f, kernel.Transactions, spend("1", "next", date(3, 2), 5000))
	if got := offer(t, api, budgets.CoverAsk{}); len(got.Moves) != 0 || !got.Total.Amount.IsZero() {
		t.Errorf("an offer for a budget of next month: %+v", got)
	}
}

// A budget for half a month that began on March 16th is over its limit in March, and March is looked at in
// May from its first day. The offer and the cover measure it as the page does.
func TestCoverInTheMonthABudgetBegan(t *testing.T) {
	food := limit("food", 10000)
	food.Period, food.EffectiveFrom = domain.PeriodSemimonthly, date(time.March, 16)
	f, api := small(t, food, limit("fun", 20000))
	kerneltest.Seed(t, f, kernel.Transactions, spend("1", "food", date(3, 25), 15000), spend("2", "fun", date(3, 26), 1000))
	f.Clock.Set(date(time.May, 10))
	march := date(time.March, 1)
	if l := line(t, page(t, api, budgets.View{From: march, To: date(time.March, 31)}), "food"); l.Standing != budgets.OverLimit || l.By.Amount != 5000 {
		t.Errorf("the page says %s by %v", l.Standing, l.By)
	}
	for name, ask := range map[string]budgets.CoverAsk{"every budget": {Day: march}, "this budget": {Day: march, To: map[string]money.Money{"food": {}}}} {
		got := offer(t, api, ask)
		if len(got.Moves) != 1 || got.Moves[0].ToID != "food" || got.Total.Amount.Amount != 5000 || !got.Short.Amount.IsZero() {
			t.Errorf("%s: %+v", name, got)
		}
	}
	move := budgets.Move{ToID: "food", Stamp: form(t, api, "food", march).Stamp, From: map[string]money.Money{"fun": usd(5000)}}
	if _, err := api.Cover(t.Context(), budgets.Cover{Day: march, Moves: []budgets.Move{move}}); err != nil {
		t.Fatal(err)
	}
	after := page(t, api, budgets.View{From: march, To: date(time.March, 31)})
	if food, fun := line(t, after, "food"), line(t, after, "fun"); food.Limit.Amount != 15000 || food.Standing == budgets.OverLimit || fun.Limit.Amount != 15000 {
		t.Errorf("after the cover: %+v, %+v", food, fun)
	}
	now := page(t, api, budgets.View{})
	if food, fun := line(t, now, "food"), line(t, now, "fun"); food.Limit.Amount != 10000 || fun.Limit.Amount != 20000 {
		t.Errorf("the cover of March changed May: %+v, %+v", food, fun)
	}
}

func TestCoverOffer(t *testing.T) {
	anas := limit("anas", 90000)
	anas.OwnerID = "ana"
	f, api := small(t, limit("food", 10000), limit("fun", 5000), limit("rent", 20000), limit("clothes", 8001), limit("kids", 6001), limit("tight", 3001), anas,
		saving("pot", 9000), domain.Budget{ID: "paris", Limit: money.New(5000, "EUR")}, domain.Budget{ID: "zloty", Limit: money.New(1, "PLN")})
	kerneltest.Seed(t, f, kernel.Transactions, spend("1", "food", date(3, 2), 13800), spend("2", "fun", date(3, 2), 5200), spend("3", "rent", date(3, 2), 12000), spend("4", "tight", date(3, 17), 2500))
	kerneltest.Seed(t, f, kernel.Recurring, due("rent", date(3, 2), 12000), due("kids", date(3, 28), 1000))
	billsPaid(t, f)
	for _, tt := range []struct {
		name           string
		ask            budgets.CoverAsk
		sources, moves []string
		total, short   int64
		// lacking is by what food and fun stay over, which is more than short when less was asked for.
		lacking int64
	}{
		{name: "one, chosen by the kernel", ask: budgets.CoverAsk{MemberID: "ben", To: map[string]money.Money{"food": {}}},
			sources: []string{"clothes true 8000 kept 0 gives 3800 after 4201", "rent false 8000 kept 0 gives 0 after 8000", "kids false 5000 kept 1000 gives 0 after 6001", "tight false 501 kept 0 gives 0 after 501"},
			moves:   []string{"food map[clothes:3800 USD] 0"}, total: 3800},
		{name: "chosen by a person, by what each has", ask: budgets.CoverAsk{MemberID: "ben", To: map[string]money.Money{"food": usd(1300)}, FromIDs: []string{"kids", "clothes"}},
			sources: []string{"clothes true 8000 kept 0 gives 800 after 7201", "rent false 8000 kept 0 gives 0 after 8000", "kids true 5000 kept 1000 gives 500 after 5501", "tight false 501 kept 0 gives 0 after 501"},
			moves:   []string{"food map[clothes:800 USD kids:500 USD] 0"}, total: 1300, lacking: 2500},
		{name: "not enough", ask: budgets.CoverAsk{MemberID: "ben", To: map[string]money.Money{"food": usd(700)}, FromIDs: []string{"tight"}},
			sources: []string{"clothes false 8000 kept 0 gives 0 after 8001", "rent false 8000 kept 0 gives 0 after 8000", "kids false 5000 kept 1000 gives 0 after 6001", "tight true 501 kept 0 gives 501 after 0"},
			moves:   []string{"food map[tight:501 USD] 0"}, total: 501, short: 199, lacking: 3299},
		{name: "nobody chosen", ask: budgets.CoverAsk{MemberID: "ben", To: map[string]money.Money{"food": usd(700)}, FromIDs: []string{}},
			sources: []string{"clothes false 8000 kept 0 gives 0 after 8001", "rent false 8000 kept 0 gives 0 after 8000", "kids false 5000 kept 1000 gives 0 after 6001", "tight false 501 kept 0 gives 0 after 501"}, short: 700, lacking: 3800},
		{name: "everything that is over", ask: budgets.CoverAsk{MemberID: "ben", FromIDs: []string{"clothes", "kids"}},
			sources: []string{"clothes true 8000 kept 0 gives 2461 after 5540", "rent false 8000 kept 0 gives 0 after 8000", "kids true 5000 kept 1000 gives 1539 after 4462", "tight false 501 kept 0 gives 0 after 501"},
			moves:   []string{"food map[clothes:2461 USD kids:1339 USD] 0", "fun map[kids:200 USD] 0"}, total: 4000},
		{name: "from next month", ask: budgets.CoverAsk{MemberID: "ben", To: map[string]money.Money{"food": {}, "fun": usd(6000)}, FromNext: true},
			moves: []string{"food map[] 3800", "fun map[] 4999"}, total: 8799, short: 1001, lacking: 1001},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := offer(t, api, tt.ask)
			sources, moves := brief(got)
			if !slices.Equal(sources, tt.sources) || !slices.Equal(moves, tt.moves) {
				t.Errorf("sources %q\nwant    %q\nmoves %q\nwant  %q", sources, tt.sources, moves, tt.moves)
			}
			if !reflect.DeepEqual(got.Total, total(tt.total)) || !reflect.DeepEqual(got.Short, total(tt.short)) {
				t.Errorf("total %v, short %v", got.Total, got.Short)
			}
			if !reflect.DeepEqual(got.Lacking, total(tt.lacking)) {
				t.Errorf("lacking %v, want %d", got.Lacking, tt.lacking)
			}
			if len(got.Moves) > 0 {
				receipt, err := api.Cover(t.Context(), budgets.Cover{Moves: got.Moves})
				if err != nil {
					t.Fatalf("the offer cannot be done: %v", err)
				}
				if _, err := f.Undo(t.Context(), receipt); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	// The most free first: Ana's budget is in everybody's view.
	if got, _ := brief(offer(t, api, budgets.CoverAsk{})); !strings.HasPrefix(got[0], "anas true 89999") {
		t.Errorf("sources %q", got)
	}
	for name, tt := range map[string]struct {
		ask  budgets.CoverAsk
		want string
	}{
		"a savings budget":        {budgets.CoverAsk{To: map[string]money.Money{"pot": usd(5)}}, budgets.ProblemSource},
		"somebody else's":         {budgets.CoverAsk{MemberID: "ben", To: map[string]money.Money{"anas": usd(5)}}, budgets.ProblemSource},
		"no figures":              {budgets.CoverAsk{To: map[string]money.Money{"zloty": {}}}, budgets.ProblemUnavailable},
		"the wrong currency":      {budgets.CoverAsk{To: map[string]money.Money{"food": money.New(5, "EUR")}}, budgets.ProblemCurrency},
		"less than nothing":       {budgets.CoverAsk{To: map[string]money.Money{"food": usd(-5)}}, budgets.ProblemAmount},
		"one that does not exist": {budgets.CoverAsk{To: map[string]money.Money{"gone": usd(5)}}, ""},
	} {
		if _, err := api.CoverOffer(t.Context(), tt.ask); err == nil || tt.want != "" && !slices.Equal(codes(err), []string{tt.want}) {
			t.Errorf("%s: %v", name, err)
		}
	}
	savePrefs(t, f, `{"budgetRolloverLeftover":true}`)
	if _, err := api.CoverOffer(t.Context(), budgets.CoverAsk{To: map[string]money.Money{"food": {}}, FromNext: true}); !slices.Equal(codes(err), []string{budgets.ProblemFromNext}) {
		t.Errorf("from next month although leftover is added to it: %v", err)
	}
}

// Whatever is over and whoever is asked: an offer can be done as it is, brings what it says, and
// leaves the budgets together with the same money.
func TestCoverOffersCanBeDone(t *testing.T) {
	random := uint64(7)
	pick := func(n int64) int64 {
		random = random*6364136223846793005 + 1442695040888963407
		return int64(random>>33) % n
	}
	moved, short := 0, 0
	for round := range 60 {
		var list []domain.Budget
		for i := range 6 {
			b := limit(fmt.Sprint("b", i), 1+pick(20000))
			if pick(3) == 0 {
				b.Limit = money.New(b.Limit.Amount, "EUR")
			}
			b.Period = []domain.Period{domain.PeriodWeekly, domain.PeriodMonthly, domain.PeriodYearly}[pick(3)]
			list = append(list, b)
		}
		f, api := small(t, list...)
		for i := range 6 {
			kerneltest.Seed(t, f, kernel.Transactions, spend(fmt.Sprint("t", i), fmt.Sprint("b", i), date(3, 16), 1+pick(20000)))
		}
		ask := budgets.CoverAsk{}
		if pick(2) == 0 {
			ask.FromIDs = []string{"b0", "b2", "b4"}
		}
		before := page(t, api, budgets.View{})
		got := offer(t, api, ask)
		if len(got.Moves) == 0 {
			continue
		}
		if _, err := api.Cover(t.Context(), budgets.Cover{Moves: got.Moves}); err != nil {
			t.Fatalf("round %d: %v\n%+v", round, err, got)
		}
		moved++
		after, sums := page(t, api, budgets.View{}), map[string]int64{}
		for _, l := range before.Budgets {
			sums[l.Limit.Currency] -= l.Limit.Amount
		}
		over := false
		for _, l := range after.Budgets {
			sums[l.Limit.Currency] += l.Limit.Amount
			over = over || l.Standing == budgets.OverLimit
		}
		if sums["USD"] != 0 || sums["EUR"] != 0 {
			t.Errorf("round %d: the budgets changed by %v", round, sums)
		}
		if over != got.Short.Amount.IsPositive() {
			t.Errorf("round %d: short %v, still over %t", round, got.Short, over)
		}
		if over {
			short++
		}
		for _, s := range got.Sources {
			if l := line(t, after, s.ID); s.After != l.LeftAfterTransfer() || s.Gives.Amount > s.Free.Amount || s.Gives.Amount > 0 && min(l.Free.Amount, l.Limit.Amount-1) != s.Free.Amount-s.Gives.Amount {
				t.Errorf("round %d: %s has %v left, the offer said %+v", round, s.ID, l.LeftAfterTransfer(), s)
			}
		}
	}
	if moved < 20 || short < 5 {
		t.Errorf("%d offers done, %d too short: the test shows too little", moved, short)
	}
}

// The next period is offered only where asking for it works: not for an envelope or a budget that carries over, nor
// while what a month leaves is added to the next one's income.
func TestTheNextPeriodIsOfferedOnlyWhenItCanGive(t *testing.T) {
	carries := limit("food", 10000)
	carries.Rollover = true
	for name, c := range map[string]struct {
		food   domain.Budget
		pooled bool
		gives  bool
	}{
		"a plain budget":       {food: limit("food", 10000), gives: true},
		"it carries over":      {food: carries},
		"leftovers are income": {food: limit("food", 10000), pooled: true},
	} {
		f, api := small(t, c.food, limit("fun", 9000))
		kerneltest.Seed(t, f, kernel.Transactions, spend("1", "food", date(3, 2), 30000))
		if _, err := api.SetPoolLeftover(t.Context(), c.pooled); err != nil {
			t.Fatal(err)
		}
		if got := offer(t, api, budgets.CoverAsk{}).NextGives; got != c.gives {
			t.Errorf("%s: the next period can give: %t", name, got)
		}
		if _, err := api.CoverOffer(t.Context(), budgets.CoverAsk{FromNext: true}); (err == nil) != c.gives {
			t.Errorf("%s: asking for it: %v", name, err)
		}
	}
}

func TestCoverOfferReportsBrokenRecords(t *testing.T) {
	for _, table := range []string{"budgets", "transactions", "recurring"} {
		f, api := small(t, limit("food", 100))
		f.Unreadable("an offer needs every record")
		f.Store.Write(t, table, "broken", "not a record")
		if _, err := api.CoverOffer(t.Context(), budgets.CoverAsk{Day: time.Time{}}); err == nil {
			t.Errorf("%s: nothing was reported", table)
		}
	}
}

func TestCoverAndOfferRejectTrackingOnlyDestination(t *testing.T) {
	watch := limit("watch", 10000)
	watch.TrackingOnly = true
	f, api := small(t, limit("food", 40000), watch)
	before := f.Store.Dump()

	if _, err := api.CoverOffer(t.Context(), budgets.CoverAsk{
		To: map[string]money.Money{"watch": usd(5000)},
	}); !slices.Equal(codes(err), []string{budgets.ProblemSource}) {
		t.Fatalf("CoverOffer(tracking-only) = %v, want %s", err, budgets.ProblemSource)
	}

	st := stamps(t, api)
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Moves: []budgets.Move{{
			ToID:  "watch",
			Stamp: st["watch"],
			From:  map[string]money.Money{"food": usd(5000)},
		}},
	}); !slices.Equal(codes(err), []string{budgets.ProblemSource}) {
		t.Fatalf("Cover(tracking-only) = %v, want %s", err, budgets.ProblemSource)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatal("refused cover into tracking-only budget mutated store")
	}
}
