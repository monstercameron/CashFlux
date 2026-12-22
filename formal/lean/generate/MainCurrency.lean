/-
SPDX-License-Identifier: MIT

Writes the exchange rates that internal/currency compares its own with.
-/
import CashFlux.MainCurrency
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.MainCurrency

/-- A rate as a person types it: a number of up to 40 bits with up to twelve decimals. -/
def typed (seed : Nat) : Worth := ⟨draw (next seed) 40 + 1, 10 ^ (next (next seed) / 2 ^ 20 % 13)⟩

/-- rate, rate of the new main currency, the rate then, that of the old main currency -/
def changes : List String :=
  (randoms 619 600).map fun seed =>
    let r := typed seed
    let w := typed (seed + 1)
    let line := fun (x : Worth) => s!"{x.num}/{x.den}"
    s!"{line (lowest r)}\t{line (lowest w)}\t{line (lowest (rebase r w))}\t{line (lowest (rebase one w))}"

def main (args : List String) : IO Unit := write args "main-currency.tsv" changes
