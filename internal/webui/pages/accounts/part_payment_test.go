// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import "testing"

// Paying a part of what is due must not make the bill disappear.
func TestPayingAPartSaysWhatIsLeft(t *testing.T) {
	owed := sapphire()
	owed.DueDayOfMonth, owed.MinPayment = 28, usd(200_00)
	app, api := household(t, checking(), owed)
	s := open(t, app, api, "/accounts?open=transfer&account=checking&to=sapphire&amount=200.00")
	s.WaitFor("the switch", has(s, "This pays the bill due"))
	enter(s, "Amount", "50")
	s.WaitFor("what is left", has(s, "$150 of it is still to be paid."))
	if !lacks(s, "This pays the bill due")() {
		t.Error("the form still says that a part pays the bill")
	}
	s.Press("button", "Move money")
	s.WaitFor("the message", has(s, "Money moved"))
	form, err := api.TransferForm(t.Context(), "checking", "sapphire")
	if err != nil || form.Bill == nil || form.Bill.Amount != usd(150_00) {
		t.Fatalf("the bill is %+v, %v", form.Bill, err)
	}
}

func TestMoveMoneyWithOneAccountSaysWhatIsMissing(t *testing.T) {
	app, api := household(t, sapphire())
	s := open(t, app, api, "/accounts?open=transfer&to=sapphire&amount=25.00")
	s.WaitFor("what is missing", has(s, "Add another account first"))
	if fields := s.QueryAll(`[role="dialog"] select, [role="dialog"] input`); len(fields) != 0 {
		t.Errorf("a form with %d fields is shown although there is no second account", len(fields))
	}
	inDrawer(s, "Add account")
	s.WaitFor("the form for an account", has(s, "How much is in it now?"))
}

// Without any account there is no "other" one to add.
func TestMoveMoneyWithoutAccountsAsksForTwo(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/accounts?open=transfer")
	s.WaitFor("what is missing", has(s, "Add two accounts first", "the account it comes from and the one it goes to"))
}
