// SPDX-License-Identifier: MIT

package aiservice

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

// whys are the failures that a person can do something about, by what they are to the kernel.
var whys = map[ai.Cause]error{
	ai.CauseOff: aidesk.ErrNotSent, ai.CauseNotSent: aidesk.ErrNotSent, ai.CauseStopped: aidesk.ErrStopped,
	ai.CauseKey: aidesk.ErrKey, ai.CauseNotReached: aidesk.ErrOffline, ai.CauseNoCredit: aidesk.ErrCredit,
	ai.CauseBusy: aidesk.ErrBusy, ai.CauseGaveUp: aidesk.ErrBusy, ai.CauseModel: aidesk.ErrModel,
	ai.CauseCut: aidesk.ErrLong,
}

// WhyFailed sorts a failure by its cause. The service writes some of the words, so they decide nothing.
func WhyFailed(why ai.Failure) error {
	kind, known := whys[why.Cause]
	if !known {
		kind = aidesk.ErrService
	}
	err := fmt.Errorf("%w: %q", kind, why.Message)
	if why.Free() {
		return fmt.Errorf("%w: %w", aidesk.ErrDeclined, err)
	}
	return err
}
