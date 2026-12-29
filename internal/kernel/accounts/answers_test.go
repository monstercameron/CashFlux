// SPDX-License-Identifier: MIT

package accounts_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What a page asks about an amount, at zero and on both sides of it.
func TestAPageComparesNoAmounts(t *testing.T) {
	for minor, below := range map[int64]bool{-1: true, 0: false, 1: false} {
		above := minor > 0
		if got := (accounts.Opening{Cash: kernel.Total{Amount: usd(minor)}}).HasCash(); got != above {
			t.Errorf("cash of %d is there: %v", minor, got)
		}
		if got := (accounts.Concern{Balance: usd(minor)}).BelowZero(); got != below {
			t.Errorf("a balance of %d is below zero: %v", minor, got)
		}
		if got := (accounts.StatementRow{Amount: usd(minor)}).TakesOut(); got != below {
			t.Errorf("an entry of %d takes money out: %v", minor, got)
		}
	}
}

func TestWhichWaysMoneyWent(t *testing.T) {
	for _, c := range []struct {
		in, out int64
		want    accounts.Ways
	}{{0, 0, accounts.NoWay}, {1, 0, accounts.InOnly}, {0, 1, accounts.OutOnly}, {1, 1, accounts.BothWays}} {
		if got := (accounts.Details{In: usd(c.in), Out: usd(c.out)}).Flow(); got != c.want {
			t.Errorf("%d in and %d out: %q", c.in, c.out, got)
		}
		if got := (accounts.Details{Brought: usd(c.in), Took: usd(c.out)}).Transfers(); got != c.want {
			t.Errorf("%d brought and %d taken: %q", c.in, c.out, got)
		}
	}
}

func TestATransactionIsKnownByWhoWasPaid(t *testing.T) {
	for want, row := range map[string]accounts.StatementRow{
		"Grocer": {Payee: "Grocer", Description: "Food"}, "Food": {Description: "Food"}, "": {},
	} {
		if got := row.Name(); got != want {
			t.Errorf("%+v is known as %q", row, got)
		}
	}
}

func TestSharesWithARateStandFirst(t *testing.T) {
	a, b, c := accounts.Share{AccountID: "a"}, accounts.Share{AccountID: "b"}, accounts.Share{AccountID: "c", NoRate: true}
	for _, tt := range []struct {
		shares accounts.Shares
		want   int
	}{{nil, 0}, {accounts.Shares{a, b}, 2}, {accounts.Shares{a, b, c}, 2}, {accounts.Shares{c}, 0}} {
		got := tt.shares.WithRate()
		if len(got) != tt.want {
			t.Errorf("%d of %v have a rate, want %d", len(got), tt.shares, tt.want)
		}
	}
}

// The form says that no account has enough only when that is certain.
func TestNobodyHasTheMoney(t *testing.T) {
	cash := func(id string, held money.Money) accounts.TransferChoice {
		return accounts.TransferChoice{AccountID: id, Kind: accountkind.Cash, Currency: held.Currency, Balance: &held}
	}
	abroad := cash("abroad", money.New(9_00, "EUR")) // without a rate
	for name, c := range map[string]struct {
		choices []accounts.TransferChoice
		minor   int64
		want    bool
	}{
		"one has it":            {[]accounts.TransferChoice{cash("a", usd(5_00))}, 5_00, false},
		"none has as much":      {[]accounts.TransferChoice{cash("a", usd(4_99))}, 5_00, true},
		"one may have it":       {[]accounts.TransferChoice{cash("a", usd(4_99)), abroad}, 5_00, false},
		"only the other has it": {[]accounts.TransferChoice{cash("to", usd(5_00))}, 5_00, true},
		"nothing is asked for":  {nil, 0, false},
		"no amount at all":      {nil, -1, false},
	} {
		if got := (accounts.TransferForm{Accounts: c.choices}).NobodyHas("to", usd(c.minor)); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A bank that is typed is the one of the directory with that name, however it is written.
func TestABankIsKnownByItsName(t *testing.T) {
	form := accounts.Form{Institutions: []accounts.InstitutionDraft{{Name: "Only a name"}, {ID: "damaged"}, {ID: "b1", Name: "First Bank"}}}
	for text, want := range map[string][2]string{
		"b1": {"b1", ""}, " first bank ": {"b1", ""}, "First": {"", "First"}, "Only a name": {"", "Only a name"}, " ": {"", ""}, "": {"", ""},
	} {
		if id, name := form.Bank(text); [2]string{id, name} != want {
			t.Errorf("%q is %q %q, want %q", text, id, name, want)
		}
	}
}

// Nothing but a website may become a link.
func TestTheWebsiteOfABank(t *testing.T) {
	for text, want := range map[string]string{
		"bank.example": "https://bank.example", " http://bank.example/help ": "http://bank.example/help",
		"": "", "javascript:alert(1)": "", "ftp://bank.example": "", "https://": "", "my bank": "", "bank.example/%zz": "",
	} {
		got := ""
		if site := (accounts.InstitutionDraft{SupportURL: text}).Site(); site != nil {
			got = site.String()
		}
		if got != want {
			t.Errorf("%q becomes %q, want %q", text, got, want)
		}
	}
}

// New transactions can start on what takes money. A house that was chosen once can be let go.
func TestWhereNewTransactionsCanStart(t *testing.T) {
	for _, c := range []struct {
		kind             domain.AccountType
		chosen, archived bool
		want             bool
	}{
		{domain.TypeChecking, false, false, true}, {domain.TypeInvestment, false, false, true},
		{domain.TypeProperty, false, false, false}, {domain.TypeVehicle, false, false, false}, {domain.TypeProperty, true, false, true},
		{domain.TypeChecking, true, true, false},
	} {
		d := accounts.Details{Row: accounts.Row{Type: c.kind}, IsMember: true, Mine: c.chosen, Everyones: c.chosen, Archived: c.archived}
		d.Form.CanEdit = true
		if d.CanBeMine() != c.want || d.CanBeEveryones() != c.want {
			t.Errorf("%+v: mine %v, everyone's %v", c, d.CanBeMine(), d.CanBeEveryones())
		}
	}
}

// What is on the screen is the balance of today, so only a reading of today without an amount says that it is right.
func TestWhatAReadingConfirms(t *testing.T) {
	five := usd(5_00)
	for _, c := range []struct {
		reading           accounts.Reading
		ofToday, confirms bool
	}{
		{accounts.Reading{Day: day(18)}, true, true}, {accounts.Reading{Day: day(18), Amount: &five}, true, false},
		{accounts.Reading{Day: day(17)}, false, false}, {accounts.Reading{Day: day(17), Amount: &five}, false, false},
	} {
		if got := c.reading.OfToday(day(18)); got != c.ofToday {
			t.Errorf("%+v is of today: %v", c.reading, got)
		}
		if got := c.reading.Confirms(day(18)); got != c.confirms {
			t.Errorf("%+v confirms: %v", c.reading, got)
		}
	}
}

func TestTheAnswersToADebt(t *testing.T) {
	shown, typed, later := usd(-495_00), usd(-505_00), usd(-600_00)
	full := accounts.DebtFull{After: later, Shown: &later, Typed: &later}
	asShown := accounts.DebtAnswer{Reading: accounts.DebtAsShown, Balance: shown, Stays: true, Expected: later}
	asTyped := accounts.DebtAnswer{Reading: accounts.DebtAsTyped, Balance: typed, Expected: later}
	for name, c := range map[string]struct {
		row  accounts.DebtRepairRow
		want []accounts.DebtAnswer
	}{
		"both are possible":     {accounts.DebtRepairRow{State: accounts.DebtAsks, Shown: &shown, Typed: &typed}, []accounts.DebtAnswer{asShown, asTyped}},
		"one is possible":       {accounts.DebtRepairRow{State: accounts.DebtAsks, Typed: &typed}, []accounts.DebtAnswer{asTyped}},
		"something comes first": {accounts.DebtRepairRow{State: accounts.DebtAsks}, nil},
		"it was taken back": {accounts.DebtRepairRow{State: accounts.DebtLeft, After: typed, Shown: &shown},
			[]accounts.DebtAnswer{{Reading: accounts.DebtUndecided, Balance: typed, Expected: later}}},
	} {
		c.row.Before, c.row.Full = shown, full
		if got := c.row.Answers(); !slices.Equal(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}
