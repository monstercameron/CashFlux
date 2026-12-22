/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/esttax compares its estimate with.
-/
import CashFlux.Tax
import CashFlux.Testing

open CashFlux CashFlux.Testing

/-- net, days, passed, rate as num / 1000, last year's tax or -1, percent, date, sent;
    tax, safe, target, due -/
def estimates : List String :=
  (randoms 41 1500).map fun seed =>
    let net := next seed % 20000000
    let days := if seed % 4 = 0 then 366 else 365
    let passed := if seed % 5 = 0 then days else 1 + next (seed + 1) / 7 % (days - 1)
    let num := 1 + next (seed + 2) / 7 % 600
    let last := next (seed + 3) / 7 % 5000000
    let percent := if seed % 3 = 0 then 110 else 100
    let k := 1 + next (seed + 4) / 256 % 4
    let sent := next (seed + 5) / 7 % 3000000
    let known := seed % 7 != 0
    let tax := Tax.year net days passed num 1000
    let safe := Tax.safe last percent
    let goal := Tax.target tax (if known then some safe else none)
    let shown : Int := if known then last else -1
    s!"{net}\t{days}\t{passed}\t{num}\t{shown}\t{percent}\t{k}\t{sent}\t{tax}\t{safe}\t{goal}\t{Tax.due goal k sent}"

def main (args : List String) : IO Unit := write args "tax.tsv" estimates
