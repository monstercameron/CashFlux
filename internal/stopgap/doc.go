// SPDX-License-Identifier: MIT

// Package stopgap holds the components CashFlux needs that GoWebFrameWidgets does
// not have yet. Each one follows the Widgets conventions (options struct, kit.Text
// labels, signals for state, --fw-* tokens only) so that a page can move to the
// real widget by changing one call.
//
// Every component names the upstream issue that will replace it. When that issue
// ships, move the callers over and delete the file. Do not add a component here
// without an issue, and do not add one that Widgets already covers:
// docs/port/COMPONENT_MAP.md lists what replaces what.
//
// The package has no syscall/js of its own apart from the element handle in
// handle_wasm.go, so it renders on the server and is tested with native Go.
package stopgap
