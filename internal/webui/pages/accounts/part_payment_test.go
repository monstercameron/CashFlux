// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
)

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

// A payment before the statement closes is not for the bill after it, so the form does not mark that one as paid.
func TestTheFormOffersTheBillFromTheDayOnWhichAPaymentIsForIt(t *testing.T) {
	owed := sapphire()
	owed.DueDayOfMonth, owed.StatementDay, owed.MinPayment = 15, 20, usd(200_00) // today is March 16
	app, api := household(t, checking(), owed)
	s := open(t, app, api, "/accounts?open=transfer&account=checking&to=sapphire&amount=200.00")
	s.WaitFor("what the move does", has(s, "you owe $412.40 instead of $612.40"))
	if !lacks(s, "This pays the bill due")() {
		t.Error("a payment of today is for the bill of April")
	}
	enter(s, "Day", "2026-03-21")
	s.WaitFor("the bill of April", has(s, "This pays the bill due Apr 15"))
}

type blockReloadTransferAPI struct {
	accounts.API
	previews atomic.Int32
	release  chan struct{}
}

func (b *blockReloadTransferAPI) TransferForm(ctx context.Context, fromID, toID string) (accounts.TransferForm, error) {
	// Once the drawer opener has completed its initial TransferForm + PreviewTransfer fetch, block
	// the form's own secondary ReadBy reloads so only initialForm/initialPreview can draw.
	if b.previews.Load() > 0 {
		select {
		case <-b.release:
		case <-ctx.Done():
			return accounts.TransferForm{}, ctx.Err()
		}
	}
	return b.API.TransferForm(ctx, fromID, toID)
}

func (b *blockReloadTransferAPI) PreviewTransfer(ctx context.Context, move accounts.Transfer) (accounts.TransferPreview, error) {
	if b.previews.Add(1) > 1 {
		select {
		case <-b.release:
		case <-ctx.Done():
			return accounts.TransferPreview{}, ctx.Err()
		}
	}
	return b.API.PreviewTransfer(ctx, move)
}

// A prefilled transfer drawer shows the initial preview and bill right away from what the drawer
// loaded before the form's own async pair/effect queries finish.
func TestTransferShowsInitialPreviewAndBillBeforeAsyncReload(t *testing.T) {
	owed := sapphire()
	owed.DueDayOfMonth, owed.MinPayment = 28, usd(200_00)
	app, api := household(t, checking(), owed)
	blocked := &blockReloadTransferAPI{API: api, release: make(chan struct{})}
	defer close(blocked.release)
	s := open(t, app, blocked, "/accounts?open=transfer&account=checking&to=sapphire&amount=200.00")
	s.WaitFor("initial preview and bill", has(s, "you owe $412.40 instead of $612.40", "This pays the bill due"))
}

// Paying a loan shows the interest (and taxes and insurance, when set) that saving books alongside
// the payment, so the new balance makes sense even when interest exceeds the payment.
func TestMoveMoneyToLoanExplainsBookedInterest(t *testing.T) {
	loan := card("mortgage", "Home Mortgage", 200_000_00)
	loan.Type = domain.TypeMortgage
	loan = loan.WithRateAPR(6)
	loan.MinPayment, loan.DueDayOfMonth = usd(1_200_00), 28
	app, api := household(t, checking(), loan)

	s := open(t, app, api, "/accounts?open=transfer&account=checking&to=mortgage&amount=500.00")
	s.WaitFor("mortgage preview", has(s, "Home Mortgage: you owe $200,500 instead of $200,000"))
	if !has(s, "This also books $1,000 in interest.")() {
		t.Errorf("preview did not explain why owing rose: %s", s.Text())
	}

	escrow := usd(200_00)
	loan.PaymentIncludes = &escrow
	loan.MinPayment = usd(1_400_00)
	app2, api2 := household(t, checking(), loan)
	s2 := open(t, app2, api2, "/accounts?open=transfer&account=checking&to=mortgage&amount=1400.00")
	s2.WaitFor("mortgage preview with escrow", has(s2, "Home Mortgage: you owe $199,800 instead of $200,000"))
	if !has(s2, "This also books $1,000 in interest and $200 for taxes and insurance.")() {
		t.Errorf("preview did not explain interest and escrow: %s", s2.Text())
	}
}
