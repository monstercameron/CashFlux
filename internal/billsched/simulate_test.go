package billsched

import "time"

// simulate measures one schedule from its loose parts, as the tests write them down.
func simulate(start int64, items []Item, assign map[string]time.Time, paydays []time.Time, incomePerPayday int64, from time.Time, horizonDays int) Metrics {
	return newHorizon(start, items, paydays, incomePerPayday, from, horizonDays).measure(assign)
}
