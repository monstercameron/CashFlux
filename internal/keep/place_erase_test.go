// SPDX-License-Identifier: MIT

package keep_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/CashFlux/internal/keep"
)

type countingDisk struct {
	*disk
	reads atomic.Int64
}

func (c *countingDisk) Read(ctx context.Context, names, prefixes []string) (keep.Contents, error) {
	c.reads.Add(1)
	return c.disk.Read(ctx, names, prefixes)
}

func TestPlaceGetStopsAfterClose(t *testing.T) {
	d := &countingDisk{disk: newDisk()}
	d.values["cashflux:member-pins"] = "pins"
	p := keep.NewPlace(d, nil)
	if got, err := p.Get("cashflux:member-pins"); err != nil || got != "pins" {
		t.Fatalf("Get before Close = (%q, %v), want (pins, nil)", got, err)
	}
	before := d.reads.Load()
	p.Close()
	if got, err := p.Get("cashflux:member-pins"); !errors.Is(err, keep.ErrErased) || got != "" {
		t.Fatalf("Get after Close = (%q, %v), want (\"\", ErrErased)", got, err)
	}
	if after := d.reads.Load(); after != before {
		t.Errorf("disk was read %d times after Close, want 0", after-before)
	}
}
