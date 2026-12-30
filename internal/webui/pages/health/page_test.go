// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package health_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/health"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// fixed answers with one page, or with an error.
type fixed struct {
	page health.Page
	err  error
}

func (f fixed) Page(context.Context) (health.Page, error) { return f.page, f.err }

// changed is the example with something different.
func changed(t *testing.T, change func(*health.Page)) health.API {
	t.Helper()
	p, err := page.Example().Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	change(&p)
	return fixed{page: p}
}

func open(t *testing.T, api health.API, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/health", address, page.Page(api), page.Copy)
}

func has(s *webuitest.Screen, text string) bool { return strings.Contains(s.Text(), text) }

func sees(t *testing.T, s *webuitest.Screen, texts ...string) {
	t.Helper()
	for _, text := range texts {
		s.WaitFor(text, func() bool { return has(s, text) })
	}
}

func linksTo(t *testing.T, s *webuitest.Screen, name, address string) {
	t.Helper()
	if href, _ := s.Find("link", name).Attr("href"); href != address {
		t.Errorf("%s leads to %q, want %q", name, href, address)
	}
}

func usd(cents int64) money.Money { return money.New(cents, "USD") }

func on(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func TestTheJudgementAndWhatItIsMadeOf(t *testing.T) {
	s := open(t, page.Example(), "/health")
	sees(t, s, "Your money health is 66 out of 100, and that is good.", "The biggest gap: your cash and savings would last 2.3 months.",
		"What counts", "Would last 2.3 months", "Good from 3 months", "12 of 25", "2 went over", "3 points better than a month ago.",
		"12% of what came in, Sep to Nov", "14% of average income, Sep to Nov",
		"20% less income", "Your cash would last 25 months", "A bill of $2,000", "$6,096 of your cash would be left",
		"Card rates up 5 points", "$9.10 more interest a month, $109.25 a year")
	if s.Title() != "Health" {
		t.Errorf("title %q", s.Title())
	}
	if has(s, "Not counted") {
		t.Error("everything counts, so there is nothing to list as left out")
	}
	linksTo(t, s, "See what to do first", "/plan")
	linksTo(t, s, "How this is worked out", "/health?open=score")
	linksTo(t, s, "Cash to fall back on", "/health?open=reserve")
}

func TestEveryAnswer(t *testing.T) {
	score := func(points int, band health.Band, gap health.FactorKind) func(*health.Page) {
		return func(p *health.Page) { p.Score = &health.Score{Points: points, Band: band, Gap: gap} }
	}
	for name, tt := range map[string]struct {
		change func(*health.Page)
		want   string
	}{
		"excellent": {score(86, health.Excellent, health.KeptFactor), "86 out of 100, and that is excellent. The biggest gap: you kept 12% of what came in, Sep to Nov."},
		"fair":      {score(48, health.Fair, health.CardsFactor), "48 out of 100, and that is fair. The biggest gap: you use 42% of your card limits."},
		"weak":      {score(30, health.Weak, health.BudgetsFactor), "30 out of 100, and that is low. The biggest gap: 2 of your 10 budgets went over."},
		"critical":  {score(18, health.Critical, health.PaymentsFactor), "18 out of 100, and that is very low. The biggest gap: debt payments take 14% of average income, Sep to Nov."},
		"full":      {score(100, health.Excellent, ""), "100 out of 100, and that is excellent. Nothing holds it back."},
		"net worth": {score(66, health.Good, health.WorthFactor), "The biggest gap: your net worth grew 3.1% in 6 months."},
		"net worth fell": {func(p *health.Page) {
			score(60, health.Good, health.WorthFactor)(p)
			p.Worth.Way = health.Down
		}, "your net worth fell 3.1% in 6 months."},
		"overspending": {func(p *health.Page) {
			score(30, health.Weak, health.KeptFactor)(p)
			p.Kept.Case, p.Kept.Left = health.Overspends, usd(150000)
		}, "The biggest gap: $1,500 a month more goes out than comes in."},
		"no income": {func(p *health.Page) {
			score(30, health.Weak, health.KeptFactor)(p)
			p.Kept.Case = health.NothingIn
		}, "The biggest gap: nothing has come in lately."},
		"no cash": {func(p *health.Page) { p.Reserve.Cash = usd(-100) }, "The biggest gap: you have no cash to fall back on."},
		"debts without income": {func(p *health.Page) {
			score(30, health.Weak, health.PaymentsFactor)(p)
			p.Payments.Case = health.PaysFromNothing
		}, "The biggest gap: debts ask for $560 a month, and nothing has come in lately."},
		"no rate": {func(p *health.Page) { p.Missing = []string{"CHF", "NOK"} }, "and that is good. Amounts in CHF and NOK are not part of that, because they have no exchange rate. The biggest gap: your cash"},
		"too early": {func(p *health.Page) { p.Score, p.Ready = nil, on(12, 23).AddDate(0, 0, 9) },
			"Your first score comes after a whole month of records: Jan 1, 2027."},
		"too little": {func(p *health.Page) { p.Score = nil }, "There is too little here for a score yet. It needs at least two of the lines below."},
	} {
		t.Run(name, func(t *testing.T) { sees(t, open(t, changed(t, tt.change), "/health"), tt.want) })
	}
}

func TestSpendingMoreThanComesIn(t *testing.T) {
	s := open(t, changed(t, func(p *health.Page) { p.Score.Deducted = 15 }), "/health")
	sees(t, s, "More going out than coming in", "\u221215")
}

func TestWithoutDebtsThereIsNoTargetForThem(t *testing.T) {
	s := open(t, changed(t, func(p *health.Page) { p.Payments = &health.Payments{Case: health.NoDebts} }), "/health")
	sees(t, s, "You have no debts", "20 of 20")
	if has(s, "Good up to 36%") {
		t.Error("names a target for debts that are not there")
	}
}

func TestWhatIsNotCounted(t *testing.T) {
	left := []health.NotCounted{
		{Kind: health.BudgetsFactor, Reason: health.NoBudgets}, {Kind: health.CardsFactor, Reason: health.NoLimits, AccountID: "visa"},
		{Kind: health.PaymentsFactor, Reason: health.NoRate, Missing: []string{"CHF"}}, {Kind: health.WorthFactor, Reason: health.NoStart, Day: on(7, 1)},
	}
	without := func(p *health.Page) { p.Factors, p.NotCounted = p.Factors[:2], left }
	s := open(t, changed(t, without), "/health")
	sees(t, s, "Not counted", "You have no budgets", "No card has a limit entered",
		"No exchange rate for CHF", "No records from Jul 1 to compare with")
	linksTo(t, s, "Add budget", "/budgets?open=new")
	linksTo(t, s, "Add limit", "/accounts?edit=visa")
	linksTo(t, s, "Add rate for Debt payments", "/settings?view=currencies")

	s = open(t, changed(t, func(p *health.Page) { without(p); p.CanEdit = false; p.Missing = []string{"CHF"} }), "/health")
	sees(t, s, "Not counted")
	if has(s, "Add budget") || has(s, "Add rate") {
		t.Error("a member who may only look is offered changes")
	}
}

// Every reason has words of its own.
func TestEveryReason(t *testing.T) {
	for _, reason := range []health.Reason{
		health.NoMonth, health.NothingMoved, health.NoSpending, health.NoPayments, health.NoBudgets, health.NoCards, health.NoLimits,
		health.NoStart, health.Below, health.NoRate, health.Unread,
	} {
		if page.Copy.Messages["web.health.left."+string(reason)] == "" {
			t.Errorf("no words for %s", reason)
		}
	}
}

func TestBeforeThereIsAScore(t *testing.T) {
	s := open(t, changed(t, func(p *health.Page) {
		p.Score, p.History, p.Change, p.Shocks = nil, nil, health.Change{}, nil
		p.Factors = []health.Factor{{Kind: health.CardsFactor}}
		p.NotCounted = []health.NotCounted{{Kind: health.KeptFactor, Reason: health.NoMonth}}
	}), "/health")
	sees(t, s, "42% of your limits", "No whole month of records yet")
	for _, text := range []string{"Try a change", "If something goes wrong", "0 of 0"} {
		if has(s, text) {
			t.Errorf("shows %q without a score", text)
		}
	}
}

func TestTheFirstMonthHasNothingToCompare(t *testing.T) {
	s := open(t, changed(t, func(p *health.Page) { p.History, p.Change = nil, health.Change{} }), "/health")
	sees(t, s, "Next month you can compare.")
}

func TestEmpty(t *testing.T) {
	s := open(t, fixed{page: health.Page{Empty: true, CanEdit: true}}, "/health")
	sees(t, s, "See how your money is doing")
	linksTo(t, s, "Add account", "/accounts?open=new")
	s = open(t, fixed{page: health.Page{Empty: true}}, "/health")
	sees(t, s, "See how your money is doing")
	if has(s, "Add account") {
		t.Error("a member who may only look cannot add an account")
	}
}

func TestFailed(t *testing.T) {
	s := open(t, fixed{err: errors.New("disk")}, "/health")
	s.Find("button", "Try again")
}

// Every address opens its drawer directly.
func TestDrawers(t *testing.T) {
	for word, want := range map[string][]string{
		"score":    {"Six things together make 100 points.", "80 to 100", "It is not a credit score."},
		"kept":     {"You kept $480 a month, 12% of what came in, Sep to Nov.", "November 2026", "$640 a month lately, usually $480", "Bills and subscriptions take $1,480", "last 3 whole months"},
		"reserve":  {"Your cash and savings would last 2.3 months without income.", "To reach 3 months", "$2,464", "Rainy day savings", "Loan payments are included, and what you pay to a card beyond what you bought with it."},
		"payments": {"$560 a month goes to debts, 14% of average income, Sep to Nov.", "No payment entered", "20 of 20"},
		"budgets":  {"You kept 8 of 10 budgets.", "$38 over", "In the time that runs now."},
		"cards":    {"You owe $2,100 on cards, 42% of your limits.", "$1,780 of $3,000", "No limit entered, so it is not counted"},
		"worth":    {"Your net worth is $187,642, 3.1% more than on Jul 1.", "$182,000"},
		"pay":      {"With 20% less income your cash would last 25 months.", "$80 a month to spare", "Has to be paid a month"},
		"bill":     {"A bill of $2,000 would leave $6,096 of your cash.", "$1,096 left"},
		"rates":    {"If card rates went up 5 points, you would pay $9.10 more interest a month.", "+$18.21 a month"},
	} {
		t.Run(word, func(t *testing.T) {
			s := open(t, page.Example(), "/health?open="+word)
			sees(t, s, want...)
		})
	}
}

func TestADrawerWithNothingToSay(t *testing.T) {
	for _, api := range []health.API{changed(t, func(p *health.Page) { p.Factors = p.Factors[1:] }), changed(t, func(p *health.Page) { p.Reserve = nil; p.Factors = nil })} {
		sees(t, open(t, api, "/health?open=reserve"), "This no longer exists")
	}
	sees(t, open(t, page.Example(), "/health?open=nonsense"), "This no longer exists")
}

func TestLinksToTheRecords(t *testing.T) {
	s := open(t, page.Example(), "/health?open=kept")
	linksTo(t, s, "Groceries", "/transactions?category=food&from=2026-09-01&to=2026-11-30")
	s = open(t, changed(t, func(p *health.Page) { p.Budgets.Last, p.Budgets.Month = true, on(11, 1) }), "/health?open=budgets")
	sees(t, s, "In the last month, because this one has just started.")
	linksTo(t, s, "Eating out", "/budgets?month=2026-11&open=out")
}

func TestABillThatCannotBePaid(t *testing.T) {
	interest := usd(1234)
	s := open(t, changed(t, func(p *health.Page) {
		p.Shocks[1].Sizes[1] = health.Outcome{Bill: usd(900000), Case: health.Owes, Amount: usd(90400), Interest: &interest}
	}), "/health?open=bill")
	sees(t, s, "A bill of $9,000 would take all of your cash and put you $904 in debt. On a card that costs about $12.34 of interest a month.", "$904 of debt")
}

func TestClosingADrawer(t *testing.T) {
	s := open(t, page.Example(), "/health")
	s.Press("link", "Cash to fall back on")
	sees(t, s, "How points are given")
	s.Press("button", "Close")
	s.WaitFor("the closed drawer", func() bool { return !has(s, "How points are given") })
}

// With one whole month there is nothing to go from and to.
func TestSharesOfASingleMonth(t *testing.T) {
	s := open(t, changed(t, func(p *health.Page) { p.Months = p.Months[len(p.Months)-1:] }), "/health")
	sees(t, s, "12% of what came in, Nov", "14% of average income, Nov")
}

// A household whose records are young has no line from before them, and no month to compare with.
func TestTheFirstScore(t *testing.T) {
	s := open(t, changed(t, func(p *health.Page) { p.History, p.Change = nil, health.Change{} }), "/health")
	sees(t, s, "Next month you can compare.")
	if len(s.QueryAll("[data-months]")) != 0 || has(s, "than a month ago") {
		t.Error("tells of months that are not known")
	}
}

// Every part of the dial has a short name, and a row in the list below lights up its part.
func TestARowAndItsPart(t *testing.T) {
	s := open(t, page.Example(), "/health")
	s.WaitFor("the dial", func() bool { return len(s.QueryAll("[data-dial]")) > 0 })
	for _, name := range []string{"Income kept", "Cash", "Debts", "Budgets", "Cards", "Net worth"} {
		if !strings.Contains(s.QueryAll("[data-dial]")[0].Text(), name) {
			t.Errorf("no part of the dial is called %q", name)
		}
	}
	lit := func() string {
		var out []string
		for _, part := range s.QueryAll(`[data-segment][data-on="true"]`) {
			name, _ := part.Attr("data-segment")
			out = append(out, name)
		}
		return strings.Join(out, " ")
	}
	s.QueryAll(`[data-row="cards"]`)[0].DispatchEventData("pointerover", testkit.EventData{})
	s.Flush()
	if got := lit(); got != "cards" {
		t.Errorf("the row of the cards lights up %q", got)
	}
	s.Find("slider", "Most to gain: Cash to fall back on").KeyDown("Home")
	s.Flush()
	if got, _ := s.QueryAll(`[data-row="reserve"]`)[0].Attr("data-pointed"); lit() != "reserve" || got != "true" {
		t.Errorf("the first part of the dial lights up %q, its row says %q", lit(), got)
	}
}

// Trying a change draws the score it would give, with what it takes, and saves nothing.
func TestTryingAChange(t *testing.T) {
	s := open(t, page.Example(), "/health")
	sees(t, s, "Most to gain: Cash to fall back on", "Trying changes saves nothing to your data.", "Move the slider to see what this alone would do to your score.", "Good: 3 months", "Today", "Nothing is saved.")
	if text := s.Text(); strings.Contains(text, "Money you keep") || strings.Contains(text, "Kept of average income") {
		t.Errorf("conflicting savings-rate label still shown:\n%s", text)
	}
	if text := s.Text(); !(strings.Index(text, "Trying changes saves nothing to your data.") < strings.Index(text, "Good: 3 months")) {
		t.Errorf("unsaved-changes notice should appear before the slider marks:\n%s", text)
	}
	slide := func(part, stop string) { s.Find("slider", part).Input(stop); s.Flush() }
	pick := func(part string) { s.Find("combobox", "Try a change").Change(part); s.Flush() }
	slide("Cash and savings that last", "1")
	sees(t, s, "Your score would be 69, and that is good. That takes $2,464 more in cash and savings.", "66 today", "15 of 25", "With 3 months")
	slide("Cash and savings that last", "4")
	sees(t, s, "Your score would be 79, and that is good. That takes $13,024 more in cash and savings.", "25 of 25")

	// Another part starts from today again, and labels its target mark with its own value.
	pick("cards")
	sees(t, s, "Move the slider to see", "Good: 30%")
	if has(s, "66 today") {
		t.Error("the change of the part before is still drawn")
	}
	// Less is on the left, so today is at the right end.
	slide("Card limits in use", "0")
	sees(t, s, "Your score would be 71, and that is good. That is $1,600 less owed on cards.")
	// The savings-rate factor uses one unified name across dial, factor list, select and slider.
	pick("kept")
	sees(t, s, "Good: 20%")
	s.Find("slider", "Share of income kept")
	pick("payments")
	sees(t, s, "This part has all of its points, so there is nothing to try.")
	if has(s, "Trying changes saves nothing to your data.") {
		t.Error("unsaved-changes notice should hide when there is no slider to try")
	}
}

// Loan payments that are transfers are not in what goes out, so the drawer names them.
func TestLoanPaymentsAreNamed(t *testing.T) {
	s := open(t, changed(t, func(p *health.Page) { loans := usd(2_900_00); p.Kept.Debts = &loans }), "/health?open=kept")
	sees(t, s, "You kept $480 a month, 12% of what came in, Sep to Nov. That is before $2,900 that paid off debts.", "Paid to debts, not in this", "does not count as going out")
}

// Money without an exchange rate is not in what a shock starts from, and both places say so.
func TestAShockWithoutARate(t *testing.T) {
	for _, address := range []string{"/health", "/health?open=" + string(health.PayCut)} {
		s := open(t, changed(t, func(p *health.Page) { p.Shocks[0].Missing = []string{"CHF"} }), address)
		sees(t, s, "Amounts in CHF are left out: they have no exchange rate.")
	}
}

// A good score with a part that has no points is not simply good.
func TestAGoodScoreWithABigGap(t *testing.T) {
	s := open(t, changed(t, func(p *health.Page) { p.Factors[0].Points, p.Factors[0].Rating = 0, health.NoPoints }), "/health")
	sees(t, s, "Your money health is 66 out of 100: good, with a big gap.")
}

func TestNoAmountAloneWouldDo(t *testing.T) {
	s := open(t, changed(t, func(p *health.Page) { p.Trials = p.Trials[1:] }), "/health")
	sees(t, s, "No amount alone would change this part.")
}

func TestAllPoints(t *testing.T) {
	s := open(t, changed(t, func(p *health.Page) {
		p.Score, p.Trials = &health.Score{Points: 100, Band: health.Excellent}, nil
		for i := range p.Factors {
			p.Factors[i].Points = p.Factors[i].Of
		}
	}), "/health")
	sees(t, s, "Every part has all of its points")
}

// The points of the parts, less what is taken off, are the score, in the example and at each stop.
func TestThePartsAddUp(t *testing.T) {
	p, err := page.Example().Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	sum := 0
	for _, f := range p.Factors {
		sum += f.Points
	}
	if sum-p.Score.Deducted != p.Score.Points {
		t.Errorf("the parts add up to %d, the score is %d", sum, p.Score.Points)
	}
	for _, trial := range p.Trials {
		if trial.Stops[0].Points != p.Score.Points {
			t.Errorf("%s starts at %d and not at the score", trial.Kind, trial.Stops[0].Points)
		}
	}
}

func TestNoRateButtonsHaveDistinctLabels(t *testing.T) {
	s := open(t, changed(t, func(p *health.Page) {
		p.NotCounted = []health.NotCounted{
			{Kind: health.KeptFactor, Reason: health.NoRate, Missing: []string{"CHF"}},
			{Kind: health.ReserveFactor, Reason: health.NoRate, Missing: []string{"JPY"}},
		}
	}), "/health")
	sees(t, s, "Not counted")
	if href, _ := s.Find("link", "Add rate for Share of income kept").Attr("href"); href != "/settings?view=currencies" {
		t.Errorf("first Add rate href = %q", href)
	}
	if href, _ := s.Find("link", "Add rate for Cash to fall back on").Attr("href"); href != "/settings?view=currencies" {
		t.Errorf("second Add rate href = %q", href)
	}
}
