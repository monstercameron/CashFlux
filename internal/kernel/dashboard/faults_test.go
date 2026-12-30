// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
)

var errDisk = errors.New("the disk is gone")

// disk is a storage of which one read fails, and all after it.
type disk struct {
	kernel.Storage
	left   int
	failed bool
}

func (d *disk) read() error {
	if d.left--; d.left < 0 {
		d.failed = true
		return errDisk
	}
	return nil
}

func (d *disk) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	if err := d.read(); err != nil {
		return nil, err
	}
	return d.Storage.List(ctx, at, table)
}

func (d *disk) Get(ctx context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	if err := d.read(); err != nil {
		return nil, err
	}
	return d.Storage.Get(ctx, at, table, id)
}

// Whichever read fails, the person hears of it, and no figure is worked out from a part of the records.
func TestReadsThatFail(t *testing.T) {
	f, _ := sample(t)
	for name, do := range map[string]func(dashboard.API) error{
		// Home stays when a tile fails, and says which.
		"page": func(api dashboard.API) error {
			page, err := api.Page(t.Context(), dashboard.View{})
			return errors.Join(append(slices.Collect(maps.Values(page.Tiles.Failed)), err, page.OwnFailed)...)
		},
		"arrangement": func(api dashboard.API) error { _, err := api.Arrangement(t.Context()); return err },
		"changes": func(api dashboard.API) error {
			_, err := api.WhatChanged(t.Context(), dashboard.ChangesView{})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			for works := 0; ; works++ {
				d := &disk{Storage: f.Store, left: works}
				k, err := kernel.New(kernel.Config{Storage: d, Clock: f.Clock, Identity: f.Identity})
				if err != nil {
					t.Fatal(err)
				}
				err = do(dashboard.New(k))
				if !d.failed {
					if err != nil || works == 0 {
						t.Errorf("%v after %d reads", err, works)
					}
					return
				}
				if !errors.Is(err, errDisk) {
					t.Fatalf("%v when read %d fails", err, works+1)
				}
			}
		})
	}
}
