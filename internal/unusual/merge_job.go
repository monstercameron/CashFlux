// SPDX-License-Identifier: MIT

package unusual

// mergeJob does a stable bottom-up merge sort one comparison/copy at a time.
type mergeJob[T any] struct {
	values, scratch                  []T
	less                             func(T, T) bool
	width, left, i, k, end, mid, out int
	merging                          bool
}

func newMergeJob[T any](values []T, less func(T, T) bool) *mergeJob[T] {
	return &mergeJob[T]{values: values, scratch: make([]T, len(values)), less: less, width: 1}
}

func (m *mergeJob[T]) step() bool {
	if m.width >= len(m.values) {
		return true
	}
	if !m.merging {
		if m.left >= len(m.values) {
			m.values, m.scratch = m.scratch, m.values
			m.width *= 2
			m.left = 0
			return m.width >= len(m.values)
		}
		m.i, m.mid, m.end, m.out = m.left, min(m.left+m.width, len(m.values)), min(m.left+2*m.width, len(m.values)), m.left
		m.k = m.mid
		m.merging = true
	}
	if m.out == m.end {
		m.left = m.end
		m.merging = false
		return false
	}
	if m.i < m.mid && (m.k == m.end || !m.less(m.values[m.k], m.values[m.i])) {
		m.scratch[m.out] = m.values[m.i]
		m.i++
	} else {
		m.scratch[m.out] = m.values[m.k]
		m.k++
	}
	m.out++
	return false
}
