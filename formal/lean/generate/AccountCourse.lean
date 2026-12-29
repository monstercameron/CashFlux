/-
SPDX-License-Identifier: MIT

Writes what internal/kernelread/dues compares the expected balances of one account with.
-/
import CashFlux.AccountCourse
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.AccountCourse

def bit (b : Bool) : String := if b then "1" else "0"

/-- stored above zero, balance of today as it is stored, dues as day:amount:of this account:entered:with a rate, then the
balance at the end of each day from today, and the first of the lowest days with its balance -/
def lines : List String :=
  (randoms 89 260).map fun seed => Id.run do
    let owed := seed / 2 ^ 21 % 2 == 0
    let mut s := next seed
    let stored : Int := if s % 3 = 0 then -(draw s 34 : Nat) else (draw s 34 : Nat)
    let n := seed / 2 ^ 25 % 14 + 1
    let mut dues : List Due := []
    for _ in [0 : seed / 2 ^ 31 % 9] do
      s := next s
      let entered := s / 2 ^ 21 % 2 == 0
      let size : Int := (draw (next s) 32 + 1 : Nat)
      let away : Nat := s / 2 ^ 24 % (n + 2)
      let day : Int := if entered then (away + 1 : Nat) else (away : Int) - 3
      dues := dues ++ [⟨day, if s / 2 ^ 31 % 4 = 0 then size else -size, s / 2 ^ 34 % 4 != 0, entered, entered || s / 2 ^ 37 % 5 != 0⟩]
    let days := course owed stored dues n
    let (low, least) := (Coming.lowestDay days).getD (0, 0)
    let shown := dues.map fun d => s!"{d.day}:{d.amount}:{bit d.mine}:{bit d.entered}:{bit d.rated}"
    return s!"{bit owed}\t{stored}\t{" ".intercalate shown}\t{",".intercalate (days.map toString)}\t{low}\t{least}"

def main (args : List String) : IO Unit := write args "account-course.tsv" lines
