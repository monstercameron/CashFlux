// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"fmt"
	"io"

	"github.com/monstercameron/CashFlux/internal/appstate"
)

// OpenExample opens the example household in memory, apart from the one that is open in the app.
// Whoever asked calls forget when it is no longer needed.
func OpenExample() (host *Host, forget func() error, err error) {
	app, err := appstate.New(io.Discard, true)
	if err != nil {
		return nil, nil, fmt.Errorf("apphost: load the example: %w", err)
	}
	host, err = New(app, Options{})
	if err != nil {
		return nil, nil, errors.Join(err, app.Store().Close())
	}
	return host, app.Store().Close, nil
}
