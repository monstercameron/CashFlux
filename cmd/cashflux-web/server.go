// SPDX-License-Identifier: MIT

package main

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/adminclient"
	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
)

// adminServer wires the connection area into apphost.Options.Server so Admin
// asks the server through connection.Door without ever holding a credential.
// A nil or unconfigured tab leaves Admin in admin.NoServer without contacting
// any server.
func adminServer(tab connection.Tab) admin.Server {
	if tab == nil {
		tab = connection.NewTab(connection.Ports{})
	}
	return adminclient.Through(tab, tab)
}

// cookieValue returns the value of name from a document.cookie header string.
func cookieValue(raw, name string) string {
	if name == "" {
		return ""
	}
	for part := range strings.SplitSeq(raw, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && k == name {
			return v
		}
	}
	return ""
}
