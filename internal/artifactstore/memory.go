// SPDX-License-Identifier: MIT

package artifactstore

import (
	"bytes"
	"context"
	"maps"
	"sync"
	"time"
)

// NewMemoryFiles returns files that are gone when the app closes, for an app that saves nothing. They are
// not encrypted, because they never reach a disk.
func NewMemoryFiles(now func() time.Time) *Files {
	return NewFiles(&memory{objects: map[string]Object{}}, unsealed{}, now, func(context.Context, []string) (map[string]bool, error) {
		return nil, nil // there is one household, and nothing is saved of it
	})
}

type unsealed struct{}

func (unsealed) SealArtifact(_ string, plaintext []byte) ([]byte, error) { return plaintext, nil }
func (unsealed) OpenArtifact(_ string, sealed []byte) ([]byte, error)    { return sealed, nil }

// memory is a Disk with room for everything.
type memory struct {
	mu      sync.Mutex
	objects map[string]Object
}

func (m *memory) Read(id string) (*Object, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	object, ok := m.objects[id]
	if !ok {
		return nil, nil
	}
	object.Data, object.Sealed = bytes.Clone(object.Data), bytes.Clone(object.Sealed)
	return &object, nil
}

func (m *memory) Swap(id string, old, next *Object) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now, ok := m.objects[id]
	if ok != (old != nil) || ok && (now.Size != old.Size || now.Written != old.Written) {
		return false, nil
	}
	if next == nil {
		delete(m.objects, id)
		return true, nil
	}
	kept := *next
	kept.Data, kept.Sealed = bytes.Clone(kept.Data), bytes.Clone(kept.Sealed)
	m.objects[id] = kept
	return true, nil
}

func (m *memory) List() (map[string]Object, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := maps.Clone(m.objects)
	for id, object := range out {
		object.Data, object.Sealed = nil, nil
		out[id] = object
	}
	return out, nil
}

func (m *memory) Room() (used, allowed int64, err error) { return 0, 0, nil }

func (m *memory) Persist() (bool, error) { return true, nil }

// Alone runs work at once: nobody else has these files.
func (m *memory) Alone(work func() error) error { return work() }
