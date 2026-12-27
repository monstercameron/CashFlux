// SPDX-License-Identifier: MIT

package investments

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// target returns the account a holding is to move to. Nothing is converted, so it needs the same currency.
func (b *books) target(c *checks, h held, accountID string) (domain.Account, error) {
	to, ok := b.account(accountID)
	if !ok {
		return to, notFound(kernel.Accounts, accountID)
	}
	if to.Currency != h.account.Currency {
		c.Add("account", ProblemOtherAccount, h.account.Currency)
	}
	return to, nil
}

func (b *books) previewMove(holdingID, accountID string) (Move, error) {
	h, err := b.clear(holdingID)
	if err != nil {
		return Move{}, err
	}
	c := &checks{today: b.today}
	to, err := b.target(c, h, accountID)
	if err != nil {
		return Move{}, err
	}
	if to.ID == h.AccountID {
		return Move{}, kernel.ErrInvalid
	}
	if err := c.Err(); err != nil {
		return Move{}, err
	}
	if err := b.readBalances(); err != nil {
		return Move{}, err
	}
	var out Move
	left := slices.DeleteFunc(b.heldIn([]domain.Account{h.account}), func(other held) bool { return other.ID == h.ID })
	if out.From, err = b.moveSide(h.account, append(slices.Clone(left), h), left); err != nil {
		return Move{}, err
	}
	there := b.heldIn([]domain.Account{to})
	h.account = to
	out.To, err = b.moveSide(to, there, append(slices.Clone(there), h))
	return out, err
}

func (b *books) moveSide(account domain.Account, before, after []held) (MoveSide, error) {
	out := MoveSide{AccountID: account.ID, Account: account.Name, Balance: b.balances[account.ID]}
	var err error
	if out.Before, err = b.worth(account, before); err != nil {
		return out, err
	}
	if out.After, err = b.worth(account, after); err != nil {
		return out, tooLarge(err)
	}
	gap, err := b.exceeds(out.After.Amount, account)
	out.Behind = gap != nil
	return out, err
}
