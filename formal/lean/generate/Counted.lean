/-
SPDX-License-Identifier: MIT

Writes the parts of payments that internal/counted compares its own with.
-/
import CashFlux.Counted
import CashFlux.Testing

open CashFlux CashFlux.Testing

/-- rate, parts, converted parts -/
def rows : List String :=
  let rates : List (Int × Nat) := [(1, 1), (217, 200), (1085, 1000), (1, 3), (2, 3), (157, 10000), (100, 1), (7, 1000)]
  let small : List (List Int) := [[], [0], [-1000], [-333, -333, -334], [-1200, 200], [-1, -1, -1, -1], [500, -700, 0, -1], [1, 2, 3]]
  let random := (randoms 41 150).map fun seed =>
    (randoms seed (seed % 6 + 1)).map fun s => (if s % 5 = 0 then (draw (next s) 30 : Int) else -(draw (next s) 30 : Int))
  rates.flatMap fun (num, den) => (small ++ random).map fun parts =>
    let text (l : List Int) := ",".intercalate (l.map toString)
    s!"{num}\t{den}\t{text parts}\t{text (Counted.shares num den 0 parts)}"

private def fmtKind : Counted.Kind → String
  | .nothing => "N"
  | .spent => "S"
  | .income => "I"
  | .moved => "M"

/-- amount, isTransfer, exclude, checkpoint, moneyBack, backAdj, wantKind, wantOwn -/
def kindRows : List String :=
  let b (v : Bool) : Nat := if v then 1 else 0
  let edges : List Counted.TxnInput :=
    [ ⟨-10000, false, false, false, false, 0⟩,
      ⟨3500, false, false, false, false, 0⟩,
      ⟨3500, false, false, false, true, 0⟩,
      ⟨3500, false, false, false, true, -3500⟩,
      ⟨5000, false, false, false, true, -3500⟩,
      ⟨-10000, false, false, false, false, 3500⟩,
      ⟨3500, true, false, false, true, 0⟩,
      ⟨3500, false, true, false, true, 0⟩,
      ⟨3500, false, false, true, true, 0⟩,
      ⟨0, false, false, false, true, 0⟩ ]
  let rand : List Counted.TxnInput := (randoms 42 120).map fun s =>
    let mag : Int := (draw (next s) 18 : Nat)
    let amt : Int := if s % 3 == 0 then -mag else mag
    let xf := (s / 3) % 7 == 0
    let ex := (s / 21) % 7 == 0
    let cp := (s / 147) % 11 == 0
    let mb := (s / 5) % 2 == 0
    let adj : Int :=
      if amt > 0 && (s / 13) % 3 == 0 then -((draw (next (s + 1)) 16 : Nat) + 1)
      else if amt < 0 && (s / 13) % 3 == 0 then ((draw (next (s + 1)) 16 : Nat) + 1)
      else 0
    ⟨amt, xf, ex, cp, mb, adj⟩
  (edges ++ rand).map fun t =>
    s!"{t.amount}\t{b t.isTransfer}\t{b t.excludeFromReports}\t{b t.isCheckpoint}\t{b t.moneyBack}\t{t.backAdj}\t{fmtKind (Counted.kindOf t)}\t{Counted.effectiveOwn t}"

def main (args : List String) : IO Unit := do
  write args "counted-shares.tsv" rows
  write args "counted-kind.tsv" kindRows
