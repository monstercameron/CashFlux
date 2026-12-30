// SPDX-License-Identifier: MIT

package accounts_test

import (
	"reflect"
	"sync"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// TestEveryCommandSentTwiceDoesItOnce sends each command twice at the same moment, as a second press or a second window
// does. The household is as after one of them, the history says it once, and at least one of the two is told that it worked.
func TestEveryCommandSentTwiceDoesItOnce(t *testing.T) {
	_, api := busy(t)
	for i, named := range calls(t, api) {
		t.Run(named.command, func(t *testing.T) {
			f, api := busy(t)
			c := calls(t, api)[i]
			_, alone := c.send(t, api, c.values())
			once, saidOnce := beside(f.Store.Dump())

			f, api = busy(t)
			c = calls(t, api)[i]
			var both sync.WaitGroup
			var errs [2]error
			for k := range errs {
				both.Go(func() { _, errs[k] = c.send(t, api, c.values()) })
			}
			both.Wait()
			twice, saidTwice := beside(f.Store.Dump())
			if !reflect.DeepEqual(once, twice) || saidOnce != saidTwice {
				t.Errorf("twice is not like once, and the history has %d entries instead of %d", saidTwice, saidOnce)
			}
			if alone == nil && errs[0] != nil && errs[1] != nil {
				t.Errorf("both were refused: %v and %v", errs[0], errs[1])
			}
		})
	}
}

// beside takes the history out of a dump and counts its entries, whose ids and times are never the same.
func beside(dump map[string]map[string]string) (map[string]map[string]string, int) {
	entries := len(dump[kernel.History.Table()])
	delete(dump, kernel.History.Table())
	return dump, entries
}
