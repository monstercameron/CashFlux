// SPDX-License-Identifier: MIT

package assistant

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
)

// lackKinds are the findings about an account that lacks money.
var lackKinds = map[dues.TroubleKind]FactKind{dues.Overdrawn: FoundOverdrawn, dues.RunningShort: FoundShort, dues.OverLimit: FoundOverLimit}

// lacking finds the accounts that lack money in one way. A shortage that was dismissed comes back when its day changes.
// One of today does not, because a late bill has to be paid today on every day: like an account that is overdrawn or over its
// limit it comes back in the next month.
func (b *books) lacking(kind dues.TroubleKind) ([]Finding, error) {
	troubles, err := b.troubled()
	if err != nil {
		return nil, err
	}
	var out []Finding
	for _, t := range troubles {
		if t.Kind != kind {
			continue
		}
		until := t.Day.Format("2006-01")
		if t.Day.After(b.Today) {
			until = t.Day.Format(time.DateOnly)
		}
		fact := lackKinds[kind]
		out = append(out, Finding{ID: string(fact) + ":" + t.Account.ID + ":" + until, RecordID: t.Account.ID,
			Says: Fact{Kind: fact, Name: t.Account.Name, Amount: t.Amount, Day: t.Day}})
	}
	return out, nil
}

// troubled asks once for the accounts that lack money.
func (b *books) troubled() ([]dues.Trouble, error) {
	if b.troubles == nil {
		troubles, err := b.Troubles(b.Today.AddDate(0, 0, shortDays))
		if err != nil {
			return nil, err
		}
		b.troubles = &troubles
	}
	return *b.troubles, nil
}
