// SPDX-License-Identifier: MIT

// Package randomtest holds the random test of the whole kernel. It stands apart from the other tests
// of apphost so that both run side by side: together they need too long with the race detector.
package randomtest
