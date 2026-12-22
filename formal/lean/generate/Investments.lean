/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/holdings compares what shares are worth and what sales
bring with.
-/
import CashFlux.Investments
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Investments

/-- shares, price, places of the currency, value -/
def values : List String :=
  let edge : List (Nat × Nat × Nat) :=
    [(14500000, 100000000, 2), (41260000000, 4120000000, 2), (50000000, 1000000, 2), (1, 1, 2),
     (100000000000000, 1234, 2), (300000000, 150000000, 0), (100000000, 123450000, 3)]
  let random := (randoms 41 600).map fun s => (draw s 50, draw (next s) 45, [0, 2, 3].getD (s % 3) 2)
  (edge ++ random).filterMap fun (shares, price, decimals) =>
    let v := value shares price decimals
    if fits v then some s!"{shares}\t{price}\t{decimals}\t{v}" else none

def show_ (lots : List Lot) : String :=
  ",".intercalate (lots.map fun l => s!"{l.term}:{l.shares}:{l.cost}")

/-- the purchases, shares sold, received; what was used, what is left, what was received for each
part; the gain of an unknown, a long and a short term -/
def sales : List String :=
  (randoms 43 800).map fun seed =>
    let of (from_ count term : Nat) : List Lot :=
      (randoms from_ count).map fun s => ⟨term, draw s 40 + 1, draw (next s) 40⟩
    let lots := of (seed + 1) (seed / 3 % 2) 0 ++ of (seed + 2) (seed / 7 % 4) 1 ++ of (seed + 3) (seed / 31 % 3 + 1) 2
    let n := if seed % 5 = 0 then shares lots else next seed % shares lots + 1
    let received := if seed % 11 = 0 then 0 else draw (next (seed + 4)) 45
    let parts := sold n lots
    let ps := proceeds received parts
    let g := gains ps parts
    s!"{show_ lots}\t{n}\t{received}\t{show_ parts}\t{show_ (kept n lots)}\t{",".intercalate (ps.map toString)}\t{gainOf 0 g}\t{gainOf 1 g}\t{gainOf 2 g}"

/-- payments, divisors, factor; the payments in the index now, and as a part of the divisors -/
def sameMoney : List String :=
  (randoms 47 500).filterMap fun seed =>
    let count := seed / 3 % 6 + 1
    let paid : List Int := (randoms (seed + 1) count).map fun s =>
      let n : Int := draw s 40; if s % 5 = 0 then -n else n
    let values := (randoms (seed + 2) count).map fun s => draw s 45 + 1
    let now := draw (next (seed + 3)) 45 + 1
    let parts := paid.zip values
    let worth := scaled parts now
    let share := scaled parts 10000
    let list (l : List String) := ",".intercalate l
    if fits worth && fits share then
      some s!"{list (paid.map toString)}\t{list (values.map toString)}\t{now}\t{worth}\t{share}"
    else none

/-- values, targets; percentages, moves -/
def mix : List String :=
  (randoms 53 400).filterMap fun seed =>
    let count := seed / 3 % 6 + 1
    let values := (randoms (seed + 1) count).map fun s => if s % 7 = 0 then 0 else draw s 50
    let targets := Allocation.allocate 100 ((randoms (seed + 2) count).map fun s => s / 512 % 10 + 1)
    let list (l : List String) := ",".intercalate l
    if 0 < values.sum then
      some s!"{list (values.map toString)}\t{list (targets.map toString)}\t{list ((percents values).map toString)}\t{list ((moves values targets).map toString)}"
    else none

def main (args : List String) : IO Unit := do
  write args "share-values.tsv" values
  write args "share-sales.tsv" sales
  write args "same-money.tsv" sameMoney
  write args "share-mix.tsv" mix
