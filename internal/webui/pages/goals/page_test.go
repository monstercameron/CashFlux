// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package goals_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/goals"
)

func TestAnswer(t *testing.T) {
	for name, tc := range map[string]struct {
		opening goals.Opening
		want    string
	}{
		"open":              {goals.Opening{Case: goals.Open, Amount: total(650_00), Free: usd(900_00), Spendable: usd(250_00)}, "Set aside $650 this month. After all goals, you can spend $250."},
		"open, member":      {goals.Opening{Case: goals.Open, Amount: total(650_00), Free: usd(900_00), Spendable: usd(250_00), Member: "Maya"}, "Set aside $650 this month for Maya and the household. After these goals, Maya can spend $250."},
		"partly":            {goals.Opening{Case: goals.Partly, Amount: total(150_00), Free: usd(900_00), Spendable: usd(250_00)}, "Set aside $150 more this month. After all goals, you can spend $250."},
		"partly, member":    {goals.Opening{Case: goals.Partly, Amount: total(150_00), Free: usd(900_00), Spendable: usd(250_00), Member: "Maya"}, "Set aside $150 more this month for Maya and the household. After these goals, Maya can spend $250."},
		"done":              {goals.Opening{Case: goals.Done, Amount: total(650_00)}, "This month is done: you have set aside $650."},
		"done, member":      {goals.Opening{Case: goals.Done, Amount: total(650_00), Member: "Maya"}, "This month is done for Maya and the household: $650 is set aside."},
		"lacking":           {goals.Opening{Case: goals.Lacking, Amount: total(80_00), Free: usd(20_00)}, "Your goals need $80 more this month than the $20 that is left after bills."},
		"lacking, member":   {goals.Opening{Case: goals.Lacking, Amount: total(80_00), Free: usd(20_00), Member: "Sam"}, "The goals of Sam and the household need $80 more this month than the $20 that is left after bills."},
		"no plan":           {goals.Opening{Case: goals.NoPlan, Amount: total(80_00), Target: total(900_00)}, "You have set aside $80 of the $900 your goals need."},
		"no plan, member":   {goals.Opening{Case: goals.NoPlan, Amount: total(80_00), Target: total(900_00), Member: "Sam"}, "The goals of Sam and the household have $80 of the $900 they need."},
		"paused":            {goals.Opening{Case: goals.AllPaused}, "All your goals that are not reached yet are paused."},
		"paused, member":    {goals.Opening{Case: goals.AllPaused, Member: "Sam"}, "All goals of Sam and the household that are not reached yet are paused."},
		"reached":           {goals.Opening{Case: goals.AllReached}, "All your goals are reached."},
		"reached, member":   {goals.Opening{Case: goals.AllReached, Member: "Sam"}, "All goals of Sam and the household are reached."},
		"others":            {goals.Opening{Case: goals.OtherKinds, Done: 1, Count: 3}, "1 of 3 goals are done."},
		"one other":         {goals.Opening{Case: goals.OtherKinds, Done: 0, Count: 1}, "0 of 1 goal is done."},
		"no rate":           {goals.Opening{Case: goals.NoRate, Amount: total(0, "CHF")}, "Add an exchange rate for CHF to see what your goals need."},
		"partial":           {goals.Opening{Case: goals.Open, Amount: total(650_00, "CHF", "SEK")}, "That leaves out amounts in CHF and SEK, which have no exchange rate."},
		"debts beside":      {goals.Opening{Case: goals.Open, Amount: total(650_00), Spendable: usd(250_00), Debts: total(708_65)}, "you can spend $250. Paying off debts takes another $708.65."},
		"debts counted":     {goals.Opening{Case: goals.Lacking, Amount: total(200_00), Free: usd(400_00), Debts: total(300_00)}, "Your goals need $200 more this month than the $400 that is left after bills. This counts $300 for paying off debts."},
		"done but debts":    {goals.Opening{Case: goals.Done, Amount: total(650_00), Debts: total(300_00)}, "This month is done: you have set aside $650. Paying off debts takes another $300."},
		"only debts":        {goals.Opening{Case: goals.Done, Amount: total(0), Debts: total(708_65)}, "Your goals ask for $708.65 this month, to pay off debts."},
		"debts of a member": {goals.Opening{Case: goals.Done, Amount: total(0), Debts: total(708_65), Member: "Sam"}, "The goals of Sam and the household ask for $708.65 this month, to pay off debts."},
		"account":           {goals.Opening{Case: goals.InAccount, Amount: total(50_00), Account: "Club", Free: usd(20_00)}, "Your goals have set aside $50 in Club, and $20 is free."},
		"too much":          {goals.Opening{Case: goals.OverAccount, Amount: total(50_00), Account: "Club", Balance: usd(20_00)}, "Your goals have set aside $50 in Club, which holds $20."},
		"account, member":   {goals.Opening{Case: goals.InAccount, Amount: total(50_00), Account: "Club", Free: usd(20_00), Member: "Sam"}, "Your goals have set aside $50 in Club, and $20 is free."},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t, "/goals", func(f *fake) { f.edit = func(p *goals.Page) { p.Opening = &tc.opening } })
			s.sees(tc.want)
		})
	}
}

func TestDoneWithBehindGoalsNamesBothAndFreeMoney(t *testing.T) {
	// Report M-3: this month's part is set aside, yet 5 goals are behind, debts ask for $284.60,
	// and $31,539.10 is free. The opening must not say "This month is done" alone; it states both
	// honestly in one sentence and links to Allocate to use the free money.
	opening := goals.Opening{
		Case:      goals.Done,
		Amount:    total(650_00),
		Debts:     total(284_60),
		Spendable: usd(31539_10),
		Behind:    5,
	}
	s := open(t, "/goals", func(f *fake) { f.edit = func(p *goals.Page) { p.Opening = &opening } })
	s.sees("This month's $650 is set aside, but 5 goals are still behind, and $31,539.10 is free.",
		"Paying off debts takes another $284.60.")
	s.lacks("This month is done")
	link := s.Find("link", "Share out free money")
	if link == nil {
		t.Fatal("missing link to use free money")
	}
	if href, _ := link.Attr("href"); href != "/allocate" {
		t.Errorf("free money link goes to %q, want /allocate", href)
	}

	// Without free money, no Allocate link is shown; singular phrasing is used for 1 goal behind.
	oneBehind := goals.Opening{Case: goals.Done, Amount: total(650_00), Behind: 1, Member: "Maya"}
	s2 := open(t, "/goals", func(f *fake) { f.edit = func(p *goals.Page) { p.Opening = &oneBehind } })
	s2.sees("This month's $650 is set aside for Maya and the household, but 1 goal is still behind.")
	s2.lacks("Share out free money")
}

func TestConcerns(t *testing.T) {
	late := goals.Concern{Kind: goals.ConcernLate, GoalID: "laptop", Goal: "New laptop", Day: day(2026, 12, 15), NewDay: day(2027, 1, 31), Amount: usd(320_00)}
	noPlan, bill := late, late
	noPlan.NewDay, bill.NewDay, bill.BillID = time.Time{}, time.Time{}, "insurance"
	for name, tc := range map[string]struct {
		concern      goals.Concern
		text, action string
	}{
		"late":          {late, "New laptop was meant for Dec 15 and is $320 short.", "Move to Jan 31, 2027"},
		"late, no plan": {noPlan, "New laptop was meant for Dec 15 and is $320 short.", "Choose a new day"},
		"late bill":     {bill, "New laptop was meant for Dec 15 and is $320 short.", "See the bill"},
		"overbooked":    {goals.Concern{Kind: goals.ConcernOverbooked, AccountID: "club", Account: "Holiday Club", Amount: usd(600_00), Free: usd(520_00)}, "Your goals have set aside $600 in Holiday Club, which holds $520.", "Review goals in this account"},
		"shared":        {goals.Concern{Kind: goals.ConcernShared, Count: 2, Amount: usd(900_00), Free: usd(410_00)}, "2 goals need more than the $410 left in a typical future month after bills, spending, and debt payments.", "Change the order"},
		"unrated":       {goals.Concern{Kind: goals.ConcernUnrated, Currencies: []string{"CHF"}, Count: 2}, "There is no exchange rate for CHF, so 2 goals are not counted.", "Add rate"},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t, "/goals", func(f *fake) { f.edit = func(p *goals.Page) { p.Concerns = []goals.Concern{tc.concern} } })
			s.sees(tc.text, tc.action)
			s = open(t, "/goals", func(f *fake) {
				f.edit = func(p *goals.Page) { p.Concerns, p.CanEdit = []goals.Concern{tc.concern}, false }
			})
			s.sees(tc.text)
			if strings.Contains(s.Text(), tc.action) {
				t.Errorf("somebody who may only look is offered %q", tc.action)
			}
		})
	}
}

func TestList(t *testing.T) {
	s := open(t, "/goals")
	s.sees("2 goals are behind", "$1,180 of $1,500 by Dec 15", "$320 short", "$3,200 of $5,000 by Jun 1, 2027", "Paused until Apr 1, 2027", "$52,480.50 of $140,000",
		"Needs an exchange rate for CHF", "1 of 3 steps by Mar 1, 2027", "4 in a row")
	s.lacks("Winter tires") // the picture has room for eight, and what is reached is folded
	s.lacks("Washing machine")
	s = open(t, "/goals?archived=1")
	s.sees("Washing machine", "Finished Oct 3")
}

// TestNoGoalIsLost checks that every goal stands either in the picture or in the list, and once.
func TestNoGoalIsLost(t *testing.T) {
	s := open(t, "/goals")
	s.Press("button", "Reached 1")
	s.sees("Winter tires")
	ways, rows := len(s.QueryAll("[data-way]")), 0
	for _, id := range []string{"laptop", "kitchen", "japan", "insurance", "porto", "emergency", "home", "ski", "bike", "tires", "papers", "pension", "weekends"} {
		rows += len(s.QueryAll(`[data-row="` + id + `"]`))
	}
	if ways != 8 || ways+rows != 13 {
		t.Errorf("%d goals in the picture and %d in the list", ways, rows)
	}
}

func TestMemberAndAccount(t *testing.T) {
	s := open(t, "/goals?member=maya")
	s.sees("New laptop")
	s.lacks("Japan trip")
	s = open(t, "/goals?account=club")
	s.sees("Your goals have set aside $600 in Holiday Club, which holds $520.", "Winter tires", "$80 more than it holds", "Take out")
	s.lacks("Japan trip")
	s.Press("button", "Back to goals")
	s.sees("Japan trip", "2 goals are behind")
	s = open(t, "/goals?group=account")
	s.sees("Not tied to an account", "Say where it is", "Rainy Day Savings", "Euro Savings", "€950.00")
}

func TestEmpty(t *testing.T) {
	none := func(p *goals.Page) {
		p.Opening, p.Concerns, p.Groups, p.Places, p.CanSetAside, p.CanOrder = nil, nil, nil, nil, false, false
	}
	s := open(t, "/goals", func(f *fake) { f.edit = none })
	s.sees("What are you saving for?", "Say how much you need and by when.")
	s.Press("button", "Trip")
	s.drawerSays("What is it for?")
	s.WaitFor("the idea in the form", func() bool { return s.Field("What is it for?").Value() == "Trip" })

	for address, want := range map[string]string{
		"/goals?member=maya":   "Maya and the household have no goals",
		"/goals?member=none":   "No goal belongs to the whole household",
		"/goals?account=euros": "No goal has money in this account",
		"/goals?group=account": "No goal has money set aside yet",
	} {
		open(t, address, func(f *fake) { f.edit = none }).sees(want)
	}
	look := open(t, "/goals", func(f *fake) { f.edit = func(p *goals.Page) { none(p); p.CanEdit = false } })
	look.sees("There are no goals yet")
	look.lacks("Add goal")
}

func TestLoadingFails(t *testing.T) {
	asleep := &unlucky{}
	asleep.asleep.Store(true)
	s := open(t, "/goals", func(f *fake) { asleep.API = f.API; f.API = asleep })
	s.Find("button", "Try again")
	asleep.asleep.Store(false)
	s.Press("button", "Try again")
	s.sees("Japan trip")
}

// unlucky fails while it is asleep.
type unlucky struct {
	goals.API
	asleep atomic.Bool
}

func (u *unlucky) Page(ctx context.Context, view goals.View) (goals.Page, error) {
	if u.asleep.Load() {
		return goals.Page{}, errors.New("the disk is asleep")
	}
	return u.API.Page(ctx, view)
}

func TestAddresses(t *testing.T) {
	for address, want := range map[string][]string{
		"/goals?open=aside":            {"Set aside this month", "is free after bills.", "Japan trip"},
		"/goals?open=new":              {"Add goal", "What is it for?", "How much do you need?", "By when?"},
		"/goals?open=order":            {"The first goal gets its amount for the month first", "Kitchen renovation"},
		"/goals?open=roundups":         {"Round up what we spend", "$6.37 since Dec 1"},
		"/goals?open=japan":            {"Japan trip has $3,200 of $5,000.", "Set aside so far", "Where it is", "Another amount each month", "3 open to-dos", "Details"},
		"/goals?open=insurance":        {"This saves for Car insurance.", "See the bill"},
		"/goals?open=bike":             {"It is paused until Apr 1, 2027."},
		"/goals?open=tires":            {"It has what it needs.", "Finish goal"},
		"/goals?open=washer":           {"It was finished Oct 3.", "Open again"},
		"/goals?open=papers":           {"has 1 of 3 steps done.", "Renew the passports", "Add to-do"},
		"/goals?open=pension":          {"It is not done yet.", "Mark done"},
		"/goals?open=weekends":         {"has 7 of 12 check-ins.", "Check in"},
		"/goals?open=ski":              {"Needs an exchange rate for CHF"},
		"/goals?open=kitchen":          {"a typical future month only leaves $410.", "Change goal"},
		"/goals?open=emergency":        {"This counts 4.25% growth in a whole year."},
		"/goals?open=gone":             {"Close"},
		"/goals?edit=japan":            {"Edit goal", "How much do you need?"},
		"/goals?edit=insurance":        {"See the bill"},
		"/goals?aside=japan":           {"Set aside for Japan trip", "Where is it?"},
		"/goals?take=japan":            {"Take money out of Japan trip", "Not tied to an account, $1,200"},
		"/goals?take=weekends":         {"has 7 of 12 check-ins."},
		"/goals?locate=japan":          {"Where is the money for Japan trip?", "The goal keeps the same amount."},
		"/goals?locate=laptop":         {"New laptop has $1,180 of $1,500."},
		"/goals?pause=japan":           {"Pause Japan trip", "Start again on"},
		"/goals?open=japan&edit=japan": {"Edit goal"},
	} {
		t.Run(address, func(t *testing.T) { open(t, address).drawerSays(want...) })
	}
}

// What was spent from a goal is spread over the months after this one, and the drawer says so.
func TestMoneySpentFromAGoal(t *testing.T) {
	for want, change := range map[string]func(*goals.Goal){
		"on track for Jun 1, 2027: $300 this month, then $380 a month, because $400 was spent.": func(g *goals.Goal) {
			g.Later, g.Used = pointer(usd(380_00)), pointer(usd(400_00))
		},
		"on track for Jun 1, 2027: $300 this month, then $220 a month, because money came back.": func(g *goals.Goal) {
			g.Later, g.Used = pointer(usd(220_00)), pointer(usd(-400_00))
		},
		"After this month it takes $380 a month, because $400 was spent.": func(g *goals.Goal) {
			g.Standing, g.Later, g.Used = goals.Behind, pointer(usd(380_00)), pointer(usd(400_00))
		},
	} {
		s := open(t, "/goals?open=japan", func(f *fake) { f.editGoal = change })
		s.drawerSays(want)
		if strings.Contains(s.drawer(), "with $300 a month") {
			t.Errorf("the drawer says %q and that it takes $300 every month", want)
		}
	}
}

func TestViewer(t *testing.T) {
	looks := func(f *fake) {
		f.edit = func(p *goals.Page) { p.CanEdit = false }
		f.editGoal = func(g *goals.Goal) { g.CanEdit = false }
	}
	s := open(t, "/goals", looks)
	s.sees("Japan trip")
	for _, offer := range []string{"Mark done", "Check in", "Move to"} {
		s.lacks(offer)
	}
	for _, address := range []string{"/goals?open=japan", "/goals?edit=japan", "/goals?aside=japan", "/goals?take=japan", "/goals?locate=japan", "/goals?pause=japan"} {
		s := open(t, address, looks)
		s.drawerSays("Japan trip has $3,200 of $5,000.")
		if title := strings.TrimSpace(s.QueryAll(`[role="dialog"] h2`)[0].Text()); title != "Japan trip" {
			t.Errorf("%s shows drawer title %q to viewer, want %q", address, title, "Japan trip")
		}
		for _, button := range s.QueryAll(`[role="dialog"] button`) {
			if slices.Contains([]string{"Edit", "Pause", "Say where it is", "Use this amount", "Take back"}, strings.TrimSpace(button.Text())) {
				t.Errorf("%s offers %q to somebody who may only look", address, button.Text())
			}
		}
	}
	for _, address := range []string{"/goals?open=new", "/goals?open=aside", "/goals?open=order", "/goals?open=roundups"} {
		s := open(t, address, looks)
		s.drawerSays("Close")
		if len(s.QueryAll(`[role="dialog"] form`)) > 0 {
			t.Errorf("%s shows a form to somebody who may only look", address)
		}
	}
}

func TestGoalMonthsSingularAndRhythmHasNoPlaceholder(t *testing.T) {
	s := open(t, "/goals?open=japan", func(f *fake) {
		f.editGoal = func(g *goals.Goal) { g.Months, g.MonthsMet = 1, 1 }
	})
	s.drawerSays("1 of the last month had what it needed")
	s = open(t, "/goals?open=new")
	s.drawerSays("What is it for?")
	s.Press("button", "More choices")
	s.Press("radio", "Check-ins")
	s.WaitFor("rhythm select", func() bool { return s.Find("combobox", "How often?") != nil })
	for _, opt := range s.QueryAll(`[role="dialog"] select option`) {
		if strings.TrimSpace(opt.Text()) == "Choose one" {
			t.Errorf("unexpected Choose one placeholder option in goal form")
		}
	}
}

func TestNewGoalPrefillsByMonth(t *testing.T) {
	s := open(t, "/goals?open=new&amount=2400.00&by=2027-04")
	s.drawerSays("What is it for?")
	if got := s.Field("By when?").Value(); got != "2027-04-01" {
		t.Errorf("By when? = %q, want 2027-04-01", got)
	}
}

// R6-6: the header "Set aside" link and the chosen goal's "Set aside" button have distinct accessible
// names saying what each does.
func TestSetAsideControlsHaveDistinctAccessibleNames(t *testing.T) {
	s := open(t, "/goals")
	s.WaitFor("set aside controls", func() bool {
		return len(s.QueryAll("#aside")) == 1 && len(s.QueryAll("#trial-aside")) == 1
	})
	headLabel, _ := s.QueryAll("#aside")[0].Attr("aria-label")
	trialLabel, _ := s.QueryAll("#trial-aside")[0].Attr("aria-label")
	if headLabel != "Set aside this month" {
		t.Errorf("#aside aria-label = %q, want %q", headLabel, "Set aside this month")
	}
	if trialLabel != "Set aside for New laptop" {
		t.Errorf("#trial-aside aria-label = %q, want %q", trialLabel, "Set aside for New laptop")
	}
}
