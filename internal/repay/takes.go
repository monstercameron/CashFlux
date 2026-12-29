// SPDX-License-Identifier: MIT

package repay

import "time"

// TakesFrom returns the first day on which a payment can be for a due date of a bill of a debt. What is paid before is for
// an older one, or something extra, so nobody may be told that it pays this one. It is what allocate does with a payment:
// the days of a month begin when those of the month before are over, or earlier when that one is paid and what the next
// one asks for is known. For a bill that pays no debt it is zero: every payment can be for it.
func (h Household) TakesFrom(billID string, named time.Time) (time.Time, error) {
	at, ok, err := h.at(billID, named)
	if err != nil || !ok {
		return time.Time{}, err
	}
	p := at.payments
	begins, err := p.begins(at.due)
	if err != nil {
		return time.Time{}, err
	}
	previousDue := previous(dayOf(p.account), at.due)
	before, err := p.month(previousDue)
	if err != nil {
		return time.Time{}, err
	}
	got, err := p.given(previousDue)
	if err != nil {
		return time.Time{}, err
	}
	if len(got.parts) == 0 {
		got.parts = make([]share, len(before.asks))
	}
	if a := (assigning{p: p}); !a.full(before, &got, p.today) {
		return begins, nil
	}
	early, err := p.begins(previousDue)
	if err != nil {
		return time.Time{}, err
	}
	for day := early; day.Before(begins); day = day.AddDate(0, 0, 1) {
		if p.closed(at.due, day) {
			return day, nil
		}
	}
	return begins, nil
}
