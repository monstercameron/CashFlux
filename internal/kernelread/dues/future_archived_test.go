// SPDX-License-Identifier: MIT

package dues_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
)

func TestFutureBillNotInventedInPastMonths(t *testing.T) {
	f := home(t) // today is 2026-03-18
	kerneltest.Seed(t, f, kernel.Recurring,
		item("future", usd(-5000), domain.CadenceMonthly, day(4, 15), "chk"),
	)
	past := with(t, f, func(b dues.Book) ([]dues.Due, error) {
		return b.Between(day(1, 1), day(2, 28))
	})
	if len(past) != 0 {
		t.Errorf("future bill should not invent unconfirmed rows in past months, got %+v", past)
	}
}

func TestArchivedAccountBillIsOutsideCash(t *testing.T) {
	f := home(t)
	arch := account("oldchk", domain.TypeChecking, usd(100000))
	arch.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts, arch)
	kerneltest.Seed(t, f, kernel.Recurring,
		item("oldbill", usd(-2500), domain.CadenceMonthly, day(3, 20), "oldchk"),
	)
	list := with(t, f, func(b dues.Book) ([]dues.Due, error) {
		return b.Between(day(3, 19), day(3, 25))
	})
	if len(list) != 1 || !list[0].OutsideCash {
		t.Errorf("archived account bill should be OutsideCash, got %+v", list)
	}
}
