// SPDX-License-Identifier: MIT

package device

import "errors"

// Why a Drawer cannot give out the kept key of the AI service.
var (
	// ErrLocked means that CashFlux asks for its passcode. The key may be there.
	ErrLocked = errors.New("device: CashFlux is locked")
	// ErrUnreadableKey means that a key is there and cannot be read. A new one may replace it.
	ErrUnreadableKey = errors.New("device: the kept AI key cannot be read")
)
