// SPDX-License-Identifier: MIT

package kernel

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// Reader is one consistent view of the dataset. A *View and a *Tx are the only Readers; a Tx also
// sees what it has staged itself. Records read from it may be shared with other readers: copy a
// record's slices and maps before changing them.
type Reader interface {
	table(name string) (*tableData, error)
	record(table, id string) (json.RawMessage, error)
	stagedIn(table string) []*staged
}

// tableData is one table's records. Its raw form is dropped once the records are decoded.
type tableData struct {
	ids []string

	mu       sync.Mutex
	raw      []Record
	decoded  any                 // []T, in the order of ids
	decoding chan struct{}       // closes when the reader that decodes now is done
	index    map[string]struct{} // built on first lookup when ids is non-empty
	verify   bool                // keep check up to date
	check    func() error        // reports a decoded record that was changed in place
	patch    func(index map[string]struct{}, changes []Change) (*tableData, bool)
}

func (d *tableData) patchable() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.patch != nil
}

func (d *tableData) applyChanges(changes []Change) (*tableData, bool) {
	if len(changes) == 0 {
		return d, true
	}
	d.mu.Lock()
	patch := d.patch
	oldIndex := d.index
	d.mu.Unlock()
	if patch == nil {
		return nil, false
	}
	return patch(oldIndex, changes)
}

func newTableData(records []Record, verify bool) *tableData {
	ids := make([]string, len(records))
	for i, record := range records {
		ids[i] = record.ID
	}
	return &tableData{ids: ids, raw: records, verify: verify}
}

// has reports whether id belongs to the table at the version this tableData was loaded from.
func (d *tableData) has(id string) bool {
	if len(d.ids) == 0 {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.index == nil {
		d.index = make(map[string]struct{}, len(d.ids))
		for _, existing := range d.ids {
			d.index[existing] = struct{}{}
		}
	}
	_, ok := d.index[id]
	return ok
}

// List returns every record of a collection ordered by id.
func List[T any](r Reader, c Collection[T]) ([]T, error) {
	data, values, err := decodedTable(r, c)
	if err != nil {
		return nil, err
	}
	changes := r.stagedIn(c.table)
	if len(changes) == 0 {
		return slices.Clone(values), nil
	}
	out := make([]T, 0, len(values)+len(changes))
	err = eachWithStaged(c, data.ids, values, changes, func(value *T) error {
		out = append(out, *value)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// eachWithStaged visits the records as they are with what a command has staged. Both are in the order of
// their ids, so they are walked side by side: a command that stages one payment does not copy or sort all
// others for it.
func eachWithStaged[T any](c Collection[T], ids []string, values []T, changes []*staged, fn func(*T) error) error {
	byID(changes)
	latest := make([]*T, len(changes)) // nil when the record is gone
	for i, s := range changes {
		if s.after == nil {
			continue
		}
		value, err := decodeWith(c, s.id, s.after)
		if err != nil {
			return err
		}
		latest[i] = &value
	}
	at := 0
	staged := func() error {
		value := latest[at]
		at++
		if value == nil {
			return nil
		}
		return fn(value)
	}
	for i, id := range ids {
		for at < len(changes) && changes[at].id < id {
			if err := staged(); err != nil {
				return err
			}
		}
		var err error
		if at < len(changes) && changes[at].id == id {
			err = staged()
		} else {
			err = fn(&values[i])
		}
		if err != nil {
			return err
		}
	}
	for at < len(changes) {
		if err := staged(); err != nil {
			return err
		}
	}
	return nil
}

// byID sorts changes by their ids. It is no part of eachWithStaged, which the compiler writes out once for
// every kind of record: sorting is much code, and this way it is there once.
func byID(changes []*staged) {
	slices.SortFunc(changes, func(a, b *staged) int { return strings.Compare(a.id, b.id) })
}

// Each visits every record of a collection in id order without cloning the cached
// slice. In a command it sees what was staged before it began. Callers must not mutate
// reference fields inside the visited values.
func Each[T any](r Reader, c Collection[T], fn func(T) error) error {
	return EachRef(r, c, func(value *T) error { return fn(*value) })
}

// EachRef is Each without a copy of every record, for a walk over a long table that looks at most of them
// only briefly. A record may be shared with other readers: do not change it, nor keep it beyond the query.
func EachRef[T any](r Reader, c Collection[T], fn func(*T) error) error {
	data, values, err := decodedTable(r, c)
	if err != nil {
		return err
	}
	if changes := r.stagedIn(c.table); len(changes) > 0 {
		return eachWithStaged(c, data.ids, values, changes, fn)
	}
	for i := range values {
		if err := fn(&values[i]); err != nil {
			return err
		}
	}
	return nil
}

// HasAny reports whether a collection holds at least one record and still reports
// any unreadable record in the collection. The records are kept decoded for the readers that come
// after it, and the slice is not cloned.
func HasAny[T any](r Reader, c Collection[T]) (bool, error) {
	data, values, err := decodedTable(r, c)
	if err != nil {
		return false, err
	}
	changes := r.stagedIn(c.table)
	if len(changes) == 0 {
		return len(values) > 0, nil
	}
	present := make(map[string]bool, len(data.ids))
	for _, id := range data.ids {
		present[id] = true
	}
	for _, s := range changes {
		if s.after == nil {
			delete(present, s.id)
			continue
		}
		if _, err := decodeWith(c, s.id, s.after); err != nil {
			return false, err
		}
		present[s.id] = true
	}
	return len(present) > 0, nil
}

// Get returns one record and whether it exists.
func Get[T any](r Reader, c Collection[T], id string) (T, bool, error) {
	var zero T
	raw, err := r.record(c.table, id)
	if err != nil || raw == nil {
		return zero, false, err
	}
	value, err := decodeWith(c, id, raw)
	if err != nil {
		return zero, false, err
	}
	return value, true, nil
}

// Require returns one record, or ErrNotFound.
func Require[T any](r Reader, c Collection[T], id string) (T, error) {
	value, ok, err := Get(r, c, id)
	if err == nil && !ok {
		err = recordError(ErrNotFound, c.table, id)
	}
	return value, err
}

// ByID returns a collection as a map from id to record.
func ByID[T any](r Reader, c Collection[T]) (map[string]T, error) {
	values, err := List(r, c)
	if err != nil {
		return nil, err
	}
	out := make(map[string]T, len(values))
	for _, value := range values {
		out[c.id(value)] = value
	}
	return out, nil
}

// Value returns a named text value and whether it is set. What it names is there: a record that is gone is
// left out, or whoever took its place is in it, see named.go. A command that changes a part of a value and
// writes the rest back as it was starts from Stored.
func Value(r Reader, space Keyspace, name string) (string, bool, error) {
	raw, ok, err := Stored(r, space, name)
	if err != nil || !ok {
		return raw, ok, err
	}
	return present(r, space, name, raw)
}

// Stored returns the text of a named value as it is stored. It can name records that are gone.
func Stored(r Reader, space Keyspace, name string) (string, bool, error) {
	raw, err := r.record(space.table, name)
	if err != nil || raw == nil {
		return "", false, err
	}
	value, err := decode[string](space.table, name, raw)
	return value, err == nil, err
}

// Names returns the names of the text values that are set, in order.
func Names(r Reader, space Keyspace) ([]string, error) {
	data, err := r.table(space.table)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(data.ids))
	for _, name := range data.ids {
		set[name] = true
	}
	for _, s := range r.stagedIn(space.table) {
		if s.after == nil {
			delete(set, s.id)
		} else {
			set[s.id] = true
		}
	}
	return slices.Sorted(maps.Keys(set)), nil
}

// Stamp identifies one record's exact contents. A form keeps the stamp of the record it was
// opened with and passes it back when saving, so it cannot overwrite a change it never saw.
type Stamp string

// StampOf returns the stamp of a stored record, or an empty stamp when it does not exist.
func StampOf[T any](r Reader, c Collection[T], id string) (Stamp, error) {
	raw, err := r.record(c.table, id)
	if err != nil || raw == nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return Stamp(hex.EncodeToString(sum[:16])), nil
}

// StampsOf returns the stamps of several stored records in one batched read when the Reader
// supports it. Missing records map to the empty stamp.
func StampsOf[T any](r Reader, c Collection[T], ids []string) (map[string]Stamp, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if v, ok := r.(*View); ok {
		if err := v.prefetchRecords(c.table, ids); err != nil {
			return nil, err
		}
	}
	out := make(map[string]Stamp, len(ids))
	for _, id := range ids {
		if _, done := out[id]; done {
			continue
		}
		stamp, err := StampOf(r, c, id)
		if err != nil {
			return nil, err
		}
		out[id] = stamp
	}
	return out, nil
}

// RequireStamp returns a record, or ErrConflict when it no longer carries the stamp.
func RequireStamp[T any](r Reader, c Collection[T], id string, stamp Stamp) (T, error) {
	value, err := Require(r, c, id)
	if err != nil {
		return value, err
	}
	current, err := StampOf(r, c, id)
	if err == nil && current != stamp {
		err = recordError(ErrConflict, c.table, id)
	}
	return value, err
}

// decodedTable returns the records of a table, decoded once for all readers of the same version. A long
// table is decoded in pieces, and readers who come meanwhile wait for it. A command never waits.
func decodedTable[T any](r Reader, c Collection[T]) (*tableData, []T, error) {
	if v := viewOf(r); v != nil {
		if data, values, handled, err := loadDecoded(v, c); handled {
			return data, values, err
		}
	}
	data, err := r.table(c.table)
	if err != nil {
		return nil, nil, err
	}
	view, _ := r.(*View)
	if view != nil && view.noChunk {
		view = nil
	}
	data.mu.Lock()
	for {
		if values, ok := data.decoded.([]T); ok {
			data.mu.Unlock()
			return data, values, nil
		}
		if data.decoding == nil || view == nil {
			break
		}
		others := data.decoding
		data.mu.Unlock()
		if err := wait(view.ctx, others); err != nil {
			return nil, nil, err
		}
		data.mu.Lock()
	}
	if data.decoding == nil {
		mine := make(chan struct{})
		data.decoding = mine
		defer func() {
			data.mu.Lock()
			data.decoding = nil
			data.mu.Unlock()
			close(mine)
		}()
	}
	raw := data.raw
	data.mu.Unlock()

	values := make([]T, len(raw))
	var dec domain.TransactionDecoder
	isTxn := c.table == Transactions.table
	for i, record := range raw {
		if chunkReadsEnabled && view != nil && isTxn && i > 0 && i%listChunkSize == 0 {
			if err := view.yield(view.ctx); err != nil {
				return nil, nil, err
			}
		}
		var err error
		if isTxn {
			err = dec.DecodeWithID(record.ID, record.Data, any(&values[i]).(*domain.Transaction))
		} else {
			err = unmarshalWith(c, record.Data, &values[i])
		}
		if err != nil {
			return nil, nil, fmt.Errorf("kernel: read %s %q: %w", c.table, record.ID, err)
		}
	}
	return keepDecoded(c, data, values)
}

// keepDecoded keeps the decoded records of a table in place of its raw ones, unless another reader was
// faster, and returns what is kept.
func keepDecoded[T any](c Collection[T], data *tableData, values []T) (*tableData, []T, error) {
	data.mu.Lock()
	defer data.mu.Unlock()
	if existing, ok := data.decoded.([]T); ok {
		return data, existing, nil
	}
	data.decoded, data.raw = values, nil
	if data.verify {
		var err error
		data.check, err = unchangedCheck(c.table, data.ids, values)
		return data, values, err
	}
	ids := data.ids
	data.patch = func(oldIndex map[string]struct{}, changes []Change) (*tableData, bool) {
		return patchTable(c, ids, values, oldIndex, changes)
	}
	return data, values, nil
}

func patchTable[T any](c Collection[T], oldIDs []string, oldValues []T, oldIndex map[string]struct{}, changes []Change) (*tableData, bool) {
	latest := make(map[string]json.RawMessage, len(changes))
	for _, ch := range changes {
		latest[ch.ID] = ch.After
	}
	decoded := make(map[string]T, len(latest))
	allInPlace := true
	for id, raw := range latest {
		if raw == nil {
			allInPlace = false
			continue
		}
		val, err := decodeWith(c, id, raw)
		if err != nil {
			return nil, false
		}
		decoded[id] = val
		if allInPlace {
			if _, ok := slices.BinarySearch(oldIDs, id); !ok {
				allInPlace = false
			}
		}
	}
	var newIDs []string
	var newValues []T
	var newIndex map[string]struct{}
	if allInPlace {
		newIDs = oldIDs
		newIndex = oldIndex
		newValues = slices.Clone(oldValues)
		for id, val := range decoded {
			pos, _ := slices.BinarySearch(newIDs, id)
			newValues[pos] = val
		}
	} else {
		newIDs, newValues = mergeTable(oldIDs, oldValues, latest, decoded)
	}
	out := &tableData{ids: newIDs, decoded: newValues, index: newIndex}
	out.patch = func(idx map[string]struct{}, next []Change) (*tableData, bool) {
		return patchTable(c, newIDs, newValues, idx, next)
	}
	return out, true
}

func mergeTable[T any](oldIDs []string, oldValues []T, latest map[string]json.RawMessage, decoded map[string]T) ([]string, []T) {
	added := make([]string, 0, len(decoded))
	for id, raw := range latest {
		if raw != nil {
			if _, exists := slices.BinarySearch(oldIDs, id); !exists {
				added = append(added, id)
			}
		}
	}
	slices.Sort(added)
	newIDs := make([]string, 0, len(oldIDs)+len(added))
	newValues := make([]T, 0, len(oldIDs)+len(added))
	i, j := 0, 0
	for i < len(oldIDs) || j < len(added) {
		if j < len(added) && (i == len(oldIDs) || added[j] < oldIDs[i]) {
			id := added[j]
			newIDs = append(newIDs, id)
			newValues = append(newValues, decoded[id])
			j++
			continue
		}
		id := oldIDs[i]
		val := oldValues[i]
		i++
		if raw, changed := latest[id]; changed {
			if raw == nil {
				continue
			}
			val = decoded[id]
		}
		newIDs = append(newIDs, id)
		newValues = append(newValues, val)
	}
	return newIDs, newValues
}

// unchangedCheck returns a function that reports a record whose contents differ from now.
func unchangedCheck[T any](table string, ids []string, values []T) (func() error, error) {
	sums := make([][sha256.Size]byte, len(values))
	for i, value := range values {
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("kernel: encode %s %q: %w", table, ids[i], err)
		}
		sums[i] = sha256.Sum256(raw)
	}
	return func() error {
		for i, value := range values {
			raw, err := json.Marshal(value)
			if err != nil || sha256.Sum256(raw) != sums[i] {
				return fmt.Errorf("%w: %s %q was changed in place instead of through Put", ErrInternal, table, ids[i])
			}
		}
		return nil
	}, nil
}

func unmarshalWith[T any](_ Collection[T], raw json.RawMessage, dst *T) error {
	if tx, ok := any(dst).(*domain.Transaction); ok {
		return domain.DecodeTransaction(raw, tx)
	}
	return json.Unmarshal(raw, dst)
}

func decodeWith[T any](c Collection[T], id string, raw json.RawMessage) (T, error) {
	var value T
	if err := unmarshalWith(c, raw, &value); err != nil {
		var zero T
		return zero, fmt.Errorf("kernel: read %s %q: %w", c.table, id, err)
	}
	return value, nil
}

func decode[T any](table, id string, raw json.RawMessage) (T, error) {
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		var zero T
		return zero, fmt.Errorf("kernel: read %s %q: %w", table, id, err)
	}
	return value, nil
}
