// SPDX-License-Identifier: MIT

package device

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

// The commands in the receipts of Enter, Follow and Erase. What they bring is on the device already,
// or gone from it.
const (
	CommandEnter  = "device.enter"
	CommandFollow = "device.follow"
	CommandErase  = "device.erase"
)

// ErrUnsaved means that this window holds changes that are not on the device.
var ErrUnsaved = errors.New("device: there are changes that are not saved")

// Enter shows a household that lies on the device in place of the open one, and counts it as saved. A
// dataset of nil is an empty household. What was not saved is gone.
func (d *Device) Enter(ctx context.Context, dataset []byte) error {
	d.mu.Lock()
	err := d.show(ctx, dataset)
	d.mu.Unlock()
	if err != nil {
		return err
	}
	d.tell(ctx, kernel.Receipt{Command: CommandEnter, At: d.app.ClockNow(), Whole: true})
	return nil
}

func (d *Device) show(ctx context.Context, dataset []byte) error {
	load := func() error { return d.app.Store().Load(store.EmptyDataset()) }
	if dataset != nil {
		parsed, err := appstate.ParseDataset(dataset)
		if err != nil {
			return fmt.Errorf("read the household: %w", err)
		}
		load = func() error { return d.app.ImportParsedDataset(parsed) }
	}
	if err := load(); err != nil {
		return fmt.Errorf("open the household: %w", err)
	}
	through, err := d.app.Store().ChangeCursor()
	if err != nil {
		return fmt.Errorf("open the household: %w", err)
	}
	d.took(ctx, through)
	return nil
}

// Follow takes over what another window has saved, record by record, so that pages, forms and undo keep
// what has not changed. With changes that are not saved it does nothing and returns ErrUnsaved.
//
// Two windows that are open at midnight both book what is due. So when all that is not saved is work
// that the app does by itself, that is given up, and Follow returns true: the work has to be done again
// on what the other window saved.
func (d *Device) Follow(ctx context.Context, dataset []byte) (bool, error) {
	d.mu.Lock()
	changes, again, err := d.follow(ctx, dataset)
	d.mu.Unlock()
	if err != nil || len(changes) == 0 {
		return again, err
	}
	receipt := kernel.Receipt{Command: CommandFollow, At: d.app.ClockNow(), Whole: true}
	for _, c := range changes {
		receipt.Changes = append(receipt.Changes, kernel.Change{Table: c.Table, ID: c.ID, Before: c.Before, After: c.After})
	}
	d.tell(ctx, receipt)
	return again, nil
}

func (d *Device) follow(ctx context.Context, dataset []byte) ([]store.RecordChange, bool, error) {
	ds := store.EmptyDataset()
	if dataset != nil {
		var err error
		if ds, err = store.Import(dataset); err != nil {
			return nil, false, fmt.Errorf("read the household: %w", err)
		}
		ds.Settings.OpenAIKey = d.app.Settings().OpenAIKey // it is never saved with the household
	}
	next, err := store.NewMemory()
	if err != nil {
		return nil, false, fmt.Errorf("read the household: %w", err)
	}
	defer func() { _ = next.Close() }()
	if err := next.Load(ds); err != nil {
		return nil, false, fmt.Errorf("read the household: %w", err)
	}
	here := d.app.Store()
	changes, err := difference(ctx, here, next)
	if err != nil {
		return nil, false, err
	}
	through, err := here.ChangeCursor()
	if err != nil {
		return nil, false, fmt.Errorf("follow the other window: %w", err)
	}
	again := through != d.savedThrough
	if again && !d.onlyOwnWork(through) {
		return nil, false, ErrUnsaved
	}
	// The store looks again in the same transaction.
	through, err = here.TurnAt(ctx, through, changes)
	switch {
	case errors.Is(err, store.ErrStaleCommit):
		return nil, false, ErrUnsaved
	case err != nil:
		return nil, false, fmt.Errorf("follow the other window: %w", err)
	}
	d.took(ctx, through)
	return changes, again, nil
}

// onlyOwnWork reports whether everything since the last save, up to through, was done by the app itself
// and is found again when it looks what is due. The history says so for each command. What a rule or a
// workflow did answers something that happened once, so it is not given up, and nor is anything that the
// history does not know.
func (d *Device) onlyOwnWork(through uint64) bool {
	now, groups, err := d.app.Store().ChangeGroups(d.savedThrough)
	if err != nil || now != through || len(groups) == 0 {
		return false
	}
	return !slices.ContainsFunc(groups, func(g store.ChangeGroup) bool { return !g.Committed || !ownWork(g.Changes) })
}

func ownWork(changes []store.RecordChange) bool {
	if len(changes) > 0 && !slices.ContainsFunc(changes, func(c store.RecordChange) bool { return !tookContentsOut(c) }) {
		return true // MoveFiles does it again
	}
	history := func(c store.RecordChange) bool { return c.Table == kernel.History.Table() }
	at := slices.IndexFunc(changes, func(c store.RecordChange) bool { return history(c) && c.Before == nil && c.After != nil })
	if at < 0 {
		// Only shortening the history makes no entry in it.
		return !slices.ContainsFunc(changes, func(c store.RecordChange) bool { return !history(c) })
	}
	var entry auditlog.Entry
	return json.Unmarshal(changes[at].After, &entry) == nil && entry.Cause == "" && kernel.AccessOf(entry, kernel.Actor{}) == kernel.Automatic
}

// took notes that everything up to through is on the device, because it came from there.
func (d *Device) took(ctx context.Context, through uint64) {
	d.reads = nil // it was compared with what was open
	clear(d.sizes)
	d.release(ctx, through)
}

// turn notes that another household is open, and on the device as it is.
func (d *Device) turn() error {
	d.turned = true
	through, err := d.app.Store().ChangeCursor()
	if err != nil {
		return fmt.Errorf("open the household: %w", err)
	}
	d.took(context.Background(), through)
	return nil
}

// release takes everything up to through for saved. The store need not keep these changes any longer.
func (d *Device) release(ctx context.Context, through uint64) {
	d.savedThrough = through
	if err := d.app.Store().PruneChanges(through); err != nil {
		// It is saved. The journal stays longer than it has to, until the next time.
		d.app.Log().WarnContext(ctx, "release the saved changes", "err", err)
	}
}

func (d *Device) tell(ctx context.Context, receipt kernel.Receipt) {
	for _, observer := range d.options.Observers {
		observer.Committed(ctx, receipt)
	}
}

// difference returns the changes that turn the records of here into those of next.
func difference(ctx context.Context, here, next *store.SQLiteStore) ([]store.RecordChange, error) {
	var out []store.RecordChange
	for _, table := range store.RecordTables() {
		before, _, err := here.ListRecords(ctx, table)
		if err != nil {
			return nil, fmt.Errorf("compare the household: %w", err)
		}
		after, _, err := next.ListRecords(ctx, table)
		if err != nil {
			return nil, fmt.Errorf("compare the household: %w", err)
		}
		old := make(map[string]store.RawRecord, len(before))
		for _, record := range before {
			old[record.ID] = record
		}
		for _, record := range after {
			was, ok := old[record.ID]
			delete(old, record.ID)
			if !ok || !bytes.Equal(was.Data, record.Data) {
				out = append(out, store.RecordChange{Table: table, ID: record.ID, Before: was.Data, After: record.Data})
			}
		}
		for _, record := range before {
			if _, gone := old[record.ID]; gone {
				out = append(out, store.RecordChange{Table: table, ID: record.ID, Before: record.Data})
			}
		}
	}
	return out, nil
}

// filesWait is how long a copy of the window waits for the device to hand out the files in it.
const filesWait = 10 * time.Second

// Window returns the open household as this window holds it, saved or not, as an ordinary export that
// every version opens. The device's own keys are not in it. The device is only asked for the files in
// the household, and Left names those that it did not hand out.
func (d *Device) Window(ctx context.Context) (settings.File, error) {
	ds, err := ask(d, d.open)
	if err != nil {
		return settings.File{}, err
	}
	ds = portable(ds)
	bare, err := store.Export(ds)
	if err != nil {
		return settings.File{}, fmt.Errorf("export the household: %w", err)
	}
	out := settings.File{ID: newID(), Name: "cashflux-window-" + d.today() + ".json", Type: jsonType, Data: bare}
	for _, file := range ds.Artifacts {
		if outside(file) {
			out.Left = append(out.Left, file.Name)
		}
	}
	if len(out.Left) == 0 {
		return out, nil
	}
	type filled struct {
		raw  []byte
		left []string
	}
	full := make(chan filled, 1)
	ctx, cancel := context.WithTimeout(ctx, filesWait)
	defer cancel()
	go func() {
		ds.Artifacts = slices.Clone(ds.Artifacts)
		left := d.fill(ctx, ds.Artifacts)
		if raw, err := store.Export(ds); err == nil {
			full <- filled{raw, left}
		}
	}()
	select {
	case with := <-full:
		out.Data, out.Left = with.raw, with.left
	case <-ctx.Done():
	}
	return out, nil
}
