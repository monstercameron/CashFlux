// SPDX-License-Identifier: MIT

package apphost_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
)

// The example is a household with something in it, and each one opened is a household of its own.
func TestOpenExample(t *testing.T) {
	for range 2 {
		host, forget, err := apphost.OpenExample()
		if err != nil {
			t.Fatal(err)
		}
		page, err := host.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil || page.Empty {
			t.Errorf("the example has nothing in it (%v)", err)
		}
		if err := forget(); err != nil {
			t.Error(err)
		}
	}
}
