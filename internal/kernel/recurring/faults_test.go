// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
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
	f, _ := lived(t)
	for name, do := range map[string]func(API) error{
		"page":    func(api API) error { _, err := api.Page(t.Context(), View{}); return err },
		"review":  func(api API) error { _, err := api.Review(t.Context()); return err },
		"item":    func(api API) error { _, err := api.Item(t.Context(), "gym"); return err },
		"choices": func(api API) error { _, err := api.Choices(t.Context()); return err },
		"later":   func(api API) error { _, err := api.Later(t.Context()); return err },
		"file":    func(api API) error { _, err := api.Export(t.Context(), View{}); return err },
		"form":    func(api API) error { _, err := api.Form(t.Context(), "gym"); return err },
	} {
		t.Run(name, func(t *testing.T) {
			for works := 0; ; works++ {
				d := &disk{Storage: f.Store, left: works}
				k, err := kernel.New(kernel.Config{Storage: d, Clock: f.Clock, Identity: f.Identity})
				if err != nil {
					t.Fatal(err)
				}
				err = do(New(k))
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
