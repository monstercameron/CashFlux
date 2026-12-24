// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package notifications

import "context"

func afterFirstPicture(_ context.Context, run func()) { run() }
