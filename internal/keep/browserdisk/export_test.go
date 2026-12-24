// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserdisk

// ResetEraseForTest clears the latched erase state and optionally replaces leaveToWait for tests.
func ResetEraseForTest(leave func()) func() {
	eraseNoted.Store(false)
	eraseSent.Store(false)
	prev := leaveToWait
	if leave != nil {
		leaveToWait = leave
	}
	return func() {
		eraseNoted.Store(false)
		eraseSent.Store(false)
		leaveToWait = prev
	}
}
