// SPDX-License-Identifier: MIT

package app

import "strings"

// isHostedPublicRoute reports whether path stays open on a hosted server before
// a person signs in. Only static disclosure pages (/about and /privacy, which
// show fixed text and the version with no household records) belong here.
func isHostedPublicRoute(path string) bool {
	clean := strings.TrimRight(strings.TrimSpace(path), "/")
	switch clean {
	case "/about", "/privacy":
		return true
	default:
		return false
	}
}
