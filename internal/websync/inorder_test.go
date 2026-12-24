// SPDX-License-Identifier: MIT

package websync

import (
	"slices"
	"testing"
	"time"
)

func TestInOrderNeverKeepsTheCallerWaitingAndKeepsTheOrder(t *testing.T) {
	var row InOrder
	disk, given, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var heard []int
	go func() {
		row.Do(func() { <-disk; heard = append(heard, 0) })
		for i := 1; i < 50; i++ {
			row.Do(func() { heard = append(heard, i) })
		}
		row.Do(func() { close(done) })
		close(given)
	}()
	select {
	case <-given:
	case <-time.After(5 * time.Second):
		t.Fatal("the caller waited for the first piece of work")
	}
	close(disk)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the row stopped")
	}
	if len(heard) != 50 || !slices.IsSorted(heard) {
		t.Fatalf("heard %v", heard)
	}

	again := make(chan struct{})
	row.Do(func() { close(again) })
	select {
	case <-again:
	case <-time.After(5 * time.Second):
		t.Fatal("work given after the row was empty was never done")
	}
}
