// SPDX-License-Identifier: MIT

package engineenv

// Atoms returns the figures that are read from the records, without those that are defined by a
// formula. A figure that cannot be worked out is not in the map.
func Atoms(d Data) map[string]float64 {
	if d.Ledger == nil {
		d.Ledger = d.budgetLedger()
	}
	return computeAtoms(d)
}
