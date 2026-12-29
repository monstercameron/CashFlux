/-
SPDX-License-Identifier: MIT

Writes what internal/kernelread/dues compares the bills that planned transfers pay with.
-/
import CashFlux.CardAhead
import CashFlux.Testing

open CashFlux.Testing CashFlux.CardAhead

/-- transfers, bills as why it takes nothing (0 when it takes):month:due, and what each of them asks for afterwards -/
def lines : List String :=
  (randoms 97 300).map fun seed => Id.run do
    let mut s := next seed
    let mut transfers : List Nat := []
    for _ in [0 : seed / 2 ^ 21 % 4 + 1] do
      s := next s
      transfers := transfers ++ [draw s 20 + 1]
    let mut bills : List Bill := []
    let mut shown : List String := []
    let mut month := 0
    for _ in [0 : seed / 2 ^ 31 % 8] do
      s := next s
      let why := s / 2 ^ 24 % 6 - 2
      let due := draw (next s) 20 + 1
      month := month + (if s / 2 ^ 34 % 3 = 0 then 1 else 0)
      bills := bills ++ [⟨why = 0, month, due⟩]
      shown := shown ++ [s!"{why}:{month}:{due}"]
    let after := (payAll transfers bills).map fun b => toString b.due
    return s!"{" ".intercalate (transfers.map toString)}\t{" ".intercalate shown}\t{" ".intercalate after}"

def main (args : List String) : IO Unit := write args "card-ahead.tsv" lines
