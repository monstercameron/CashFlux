// SPDX-License-Identifier: MIT

package kernel

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/id"
)

// NewID returns a new record id. A form takes one when it opens and keeps it until it is saved.
func NewID() string { return id.New() }

// Today returns the household's current calendar day, in the form record dates are stored in.
func (k *Kernel) Today() time.Time { return dateutil.DayStart(k.Now()) }

// Today returns the household's calendar day at the time the command started.
func (tx *Tx) Today() time.Time { return dateutil.DayStart(tx.now) }
