// SPDX-License-Identifier: MIT

package notifications

import (
	"encoding/json"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/notifyfeed"
)

// cache keeps what makes a Check after every change cheap: the two long lists as they were last decoded, and
// the last Check that found nothing to do.
type cache struct {
	mu        sync.Mutex
	items     *decoded[[]notifyfeed.Item]
	delivered *decoded[notify.DeliveredLog]
	clean     *cleanCheck
	findRuns  int64
}

// decoded is a stored text and what it says.
type decoded[T any] struct {
	raw   string
	value T
}

// decodeOnce returns what raw says. It only decodes it when it is not the text of the last time.
func decodeOnce[T any](last **decoded[T], raw string, decode func() T) T {
	if *last == nil || (*last).raw != raw {
		*last = &decoded[T]{raw: raw, value: decode()}
	}
	return (*last).value
}

// storedItems are the alerts as they are stored, to change some of them. One for somebody who is gone keeps
// that id, because an Undo can bring the person back.
func (s service) storedItems(r kernel.Reader) ([]notifyfeed.Item, error) {
	raw, _, err := kernel.Stored(r, kernel.Values, itemsKey)
	if err != nil {
		return nil, err
	}
	s.cache.mu.Lock()
	defer s.cache.mu.Unlock()
	return slices.Clone(decodeOnce(&s.cache.items, raw, func() (items []notifyfeed.Item) {
		_ = json.Unmarshal([]byte(raw), &items) // as in loadJSON
		return items
	})), nil
}

// delivered are the alerts that were raised before.
func (s service) delivered(r kernel.Reader) (notify.DeliveredLog, error) {
	raw, _, err := kernel.Value(r, kernel.Values, deliveredKey)
	if err != nil {
		return nil, err
	}
	s.cache.mu.Lock()
	defer s.cache.mu.Unlock()
	return maps.Clone(decodeOnce(&s.cache.delivered, raw, func() notify.DeliveredLog {
		var ids []string
		_ = json.Unmarshal([]byte(raw), &ids) // as in loadJSON
		log := notify.NewDeliveredLog()
		for _, id := range ids {
			log.Mark(id)
		}
		return log
	})), nil
}

// cleanCheck is a Check that found nothing to do. The next finds nothing either while the records, the day
// and whether a backup is due are the same.
type cleanCheck struct {
	version    kernel.Version
	day        string
	nextBackup time.Time
	backupDue  bool
	config     notify.RuleConfig
}

// dayAndZone tells days apart, and the same day on clocks of different zones.
const dayAndZone = time.DateOnly + " -07:00:00"

// checked returns the settings of the last Check when it still holds.
func (c *cache) checked(version kernel.Version, now time.Time) (notify.RuleConfig, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	last := c.clean
	if last == nil || last.version != version || last.day != now.Format(dayAndZone) || last.backupDue != !now.Before(last.nextBackup) {
		return notify.RuleConfig{}, false
	}
	return last.config, true
}

// ran remembers a Check that looked at everything, and whether it found nothing to do.
func (c *cache) ran(version kernel.Version, now time.Time, in notifyfeed.Input, clean bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.findRuns++
	c.clean = nil
	if clean {
		next, _, _ := in.BackupReminder()
		c.clean = &cleanCheck{version: version, day: now.Format(dayAndZone), nextBackup: next, backupDue: !now.Before(next), config: in.Config}
	}
}
