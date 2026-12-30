// SPDX-License-Identifier: MIT

package kernel

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// tableScanner is optionally implemented by a Storage that can stream raw rows of a table
// directly to a decoder without allocating an intermediate slice of copied JSON blobs.
type tableScanner interface {
	Scan(ctx context.Context, at Version, table string, visit func(id string, data []byte) error) error
}

// pageScanner is the paged form of tableScanner used when chunked reads yield between pages.
type pageScanner interface {
	ScanPage(ctx context.Context, at Version, table, afterID string, limit int, visit func(id string, data []byte) error) (lastID string, more bool, err error)
}

// tableCounter is optionally implemented by a Storage that can return a table's row count
// at a pinned version so decoded slices can be pre-allocated without growth copies.
type tableCounter interface {
	Count(ctx context.Context, at Version, table string) (int, error)
}

func viewOf(r Reader) *View {
	switch v := r.(type) {
	case *View:
		return v
	case *Tx:
		return v.view
	default:
		return nil
	}
}

// loadDecoded loads and decodes a collection in a single streaming pass when storage supports
// scanning and the table is not yet cached. Returns handled=false when the caller should fall
// back to the table-buffer path.
func loadDecoded[T any](v *View, c Collection[T]) (*tableData, []T, bool, error) {
	usePages := chunkReadsEnabled && !v.noChunk && c.table == Transactions.table
	ps, hasPage := v.k.storage.(pageScanner)
	ts, hasScan := v.k.storage.(tableScanner)
	if (usePages && !hasPage) || (!usePages && !hasScan) {
		return nil, nil, false, nil
	}
	v.noteRead(c.table)
	for {
		v.mu.Lock()
		if _, ok := v.loaded[c.table]; ok {
			v.mu.Unlock()
			return nil, nil, false, nil
		}
		v.mu.Unlock()
		if data, ok := v.k.cache.get(c.table, v.base); ok {
			return finishCached[T](v, c, data)
		}
		if data, ok, err := v.k.cache.refresh(v.ctx, v.k.storage, c.table, v.base); err != nil {
			return nil, nil, true, v.tell(err)
		} else if ok {
			return finishCached[T](v, c, data)
		}
		if v.noChunk {
			return streamDecode(v, c, usePages, ts, ps)
		}
		mine := flight{c.table, v.base}
		others := v.k.cache.takeOff(mine)
		if others == nil {
			defer v.k.cache.land(mine)
			return streamDecode(v, c, usePages, ts, ps)
		}
		if err := wait(v.ctx, others); err != nil {
			return nil, nil, true, v.tell(err)
		}
	}
}

func finishCached[T any](v *View, c Collection[T], data *tableData) (*tableData, []T, bool, error) {
	v.mu.Lock()
	v.loaded[c.table] = data
	v.mu.Unlock()
	data.mu.Lock()
	values, ok := data.decoded.([]T)
	data.mu.Unlock()
	if ok {
		return data, values, true, nil
	}
	return nil, nil, false, nil
}

func rowHint(v *View, table string) (int, error) {
	counter, ok := v.k.storage.(tableCounter)
	if !ok {
		return 0, nil
	}
	return counter.Count(v.ctx, v.base, table)
}

func streamDecode[T any](v *View, c Collection[T], usePages bool, ts tableScanner, ps pageScanner) (*tableData, []T, bool, error) {
	hint, err := rowHint(v, c.table)
	if err != nil {
		return nil, nil, true, v.tell(err)
	}
	var ids []string
	var values []T
	if c.table == Transactions.table {
		var txns []domain.Transaction
		ids, txns, err = streamTransactions(v, hint, usePages, ts, ps)
		if err == nil {
			values = any(txns).([]T)
		}
	} else {
		ids = make([]string, 0, hint)
		values = make([]T, 0, hint)
		var zero T
		visit := func(id string, raw []byte) error {
			values = append(values, zero)
			if err := json.Unmarshal(raw, &values[len(values)-1]); err != nil {
				return fmt.Errorf("kernel: read %s %q: %w", c.table, id, err)
			}
			ids = append(ids, id)
			return nil
		}
		err = ts.Scan(v.ctx, v.base, c.table, visit)
	}
	if err != nil {
		return nil, nil, true, v.tell(err)
	}
	if existing, ok := v.k.cache.get(c.table, v.base); ok {
		return finishCached[T](v, c, existing)
	}
	data := &tableData{ids: ids, verify: v.k.verify}
	data, values, err = keepDecoded(c, data, values)
	if err != nil {
		return nil, nil, true, err
	}
	v.k.cache.put(c.table, v.base, data)
	v.mu.Lock()
	v.loaded[c.table] = data
	v.mu.Unlock()
	return data, values, true, nil
}

// streamTransactions decodes Transactions directly into a pre-sized slice without boxing
// each struct through an interface.
func streamTransactions(v *View, hint int, usePages bool, ts tableScanner, ps pageScanner) ([]string, []domain.Transaction, error) {
	ids := make([]string, 0, hint)
	values := make([]domain.Transaction, 0, hint)
	var dec domain.TransactionDecoder
	visit := func(id string, raw []byte) error {
		values = append(values, domain.Transaction{})
		if err := dec.DecodeWithID(id, raw, &values[len(values)-1]); err != nil {
			return fmt.Errorf("kernel: read %s %q: %w", Transactions.table, id, err)
		}
		ids = append(ids, id)
		return nil
	}
	var err error
	if usePages {
		err = scanChunked(v, Transactions.table, ps, visit)
	} else {
		err = ts.Scan(v.ctx, v.base, Transactions.table, visit)
	}
	return ids, values, err
}

func scanChunked(v *View, table string, ps pageScanner, visit func(id string, data []byte) error) error {
	if err := v.yield(v.ctx); err != nil {
		return err
	}
	afterID := ""
	for {
		lastID, more, err := ps.ScanPage(v.ctx, v.base, table, afterID, listChunkSize, visit)
		if err != nil {
			return err
		}
		if !more || lastID == "" {
			return nil
		}
		afterID = lastID
		if err := v.yield(v.ctx); err != nil {
			return err
		}
	}
}
