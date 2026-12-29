/-
SPDX-License-Identifier: MIT

Writes test numbers for `BillParts.after`: three bills of a month, the largest first, how many payments (at most
five), the payments, zeros up to five, and what is missing for each bill then. And for `BillParts.settle`: what a card asks
for each month, how many months are open, three payments, and what each of them pays of the bills. And for
`BillParts.settleAsks`: what a card asks for itself, an extra bill, whether that comes first, three payments, and what each of them
pays of the bill. And for `BillParts.withInterest` after `BillParts.interestForBills`: the interest of a month, what the debt asks for
itself, three bills beside that, and what each of them counts. And for `BillParts.loanCounts`: the same with what was paid on a loan beyond
its bills, which counts in the first one, and with all bills paid.
Go: internal/budgeting/debt_payments_test.go, internal/budgeting/debt_interest_test.go and internal/repay/given_test.go.
-/
import CashFlux.BillParts
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.BillParts

def row (a b c : Nat) (pays : List Nat) : String :=
  let left := after pays [(a, a), (b, b), (c, c)]
  "\t".intercalate ([a, b, c, pays.length].map toString ++ (pays ++ List.replicate (5 - pays.length) 0).map toString
    ++ left.map fun l => toString l.2)

def cases : List String :=
  [ row 70000 10000 5000 [], row 70000 10000 5000 [20000, 50000], row 70000 10000 5000 [10000, 20000],
    row 35000 35000 5000 [35000, 35000], row 70000 10000 5000 [70000, 10000, 5000, 30000], row 70000 10000 5000 [70000, 4000, 4000],
    row 70000 10000 5000 [70700], row 70000 10000 5000 [70701], row 70000 10000 5000 [69300], row 70000 10000 5000 [69299],
    row 70000 10000 5000 [70000, 70000], row 99 50 1 [98, 51, 2], row 70000 10000 5000 [90000, 90000] ]

def drawn : List String :=
  (randoms 924 400).map fun s =>
    let c := 1 + draw (next s) 14
    let b := c + draw (next (s + 1)) 15
    let a := b + draw (next (s + 2)) 16
    let n := s % 6
    let pays := (List.range n).map fun i =>
      let r := next (s + 11 * i + 3)
      match r / 16 % 5 with
      | 0 => a | 1 => b | 2 => c + r / 128 % 3 | 3 => a / 2 | _ => 1 + draw r 16
    row a b c pays

def cardRow (bill months : Nat) (pays : List Nat) : String :=
  let paid := pays.foldl (init := (List.replicate months bill, [])) fun (bills, out) pay =>
    ((settle pay bills).1, out ++ [forBills pay bills])
  "\t".intercalate (([bill, months] ++ pays ++ paid.2).map toString)

def cardCases : List String :=
  [ cardRow 40000 2 [80000, 1, 1], cardRow 40000 2 [30000, 50000, 100], cardRow 40000 1 [100000, 40000, 5], cardRow 40000 3 [40000, 40000, 40000] ]

def cardDrawn : List String :=
  (randoms 2611 200).map fun s =>
    let bill := 100 + draw (next s) 16
    let pay := fun i => match next (s + 7 * i) / 16 % 4 with
      | 0 => bill | 1 => 2 * bill | _ => 1 + draw (next (s + 13 * i)) 17
    cardRow bill (1 + s / 8 % 4) [pay 1, pay 2, pay 3]

def extraRow (itself extra : Nat) (first : Bool) (pays : List Nat) : String :=
  let asks := if first then [(true, extra), (false, itself)] else [(false, itself), (true, extra)]
  let paid := pays.foldl (init := (asks, [])) fun (asks, out) pay =>
    let after := settleAsks pay asks
    (after.1, out ++ [after.2.1])
  "\t".intercalate (([itself, extra, if first then 1 else 0] ++ pays ++ paid.2).map toString)

def extraCases : List String :=
  [ extraRow 40000 10000 false [40000, 10000, 1], extraRow 40000 10000 false [25000, 20000, 90000], extraRow 40000 10000 true [40000, 10000, 1],
    extraRow 40000 39599 false [40000, 100, 39499], extraRow 40000 100 true [50, 100, 40000] ]

def extraDrawn : List String :=
  (randoms 2612 200).map fun s =>
    let itself := 1000 + draw (next s) 16
    let extra := 1 + next (s + 1) / 16 % (itself * 98 / 100)
    let pay := fun i => match next (s + 7 * i) / 16 % 4 with
      | 0 => itself | 1 => extra | 2 => itself + extra | _ => 1 + draw (next (s + 13 * i)) 16
    extraRow itself extra (s / 8 % 2 == 0) [pay 1, pay 2, pay 3]

def interestRow (interest asks : Nat) (bills : List Nat) : String :=
  let counts := withInterest (interestForBills interest asks) (bills.map Int.ofNat)
  "\t".intercalate ([interest, asks].map toString ++ bills.map toString ++ counts.map toString)

def interestCases : List String :=
  [ interestRow 12000 40000 [10000, 0, 0], interestRow 40000 40000 [10000, 0, 0], interestRow 40001 40000 [10000, 0, 0],
    interestRow 60000 40000 [10000, 5000, 0], interestRow 45000 40000 [10000, 5000, 1000], interestRow 12000 0 [10000, 5000, 0] ]

/-- Bills that come on top are together at most 98 % of what the debt asks for itself: any more would be that payment. -/
def interestDrawn : List String :=
  (randoms 2613 300).map fun s =>
    let asks := if s / 8 % 5 = 0 then 0 else 1000 + draw (next s) 16
    let bill := fun i => if next (s + 5 * i) / 16 % 4 = 0 then 0 else 1 + (if asks = 0 then draw (next (s + 7 * i)) 14 else next (s + 7 * i) / 16 % (asks * 98 / 300))
    interestRow (draw (next (s + 40)) 17) asks [bill 1, bill 2, bill 3]

/-- What is paid beyond the bills of a loan counts in its largest bill, the first one. -/
def loanRow (interest asks beyond : Nat) (bills : List Nat) : String :=
  let counts := match loanCounts interest asks beyond (bills.map Int.ofNat) with
    | over :: first :: rest => (over + first) :: rest
    | other => other
  "\t".intercalate ([interest, asks, beyond].map toString ++ bills.map toString ++ counts.map toString)

def loanCases : List String :=
  [ loanRow 12000 40000 40000 [10000, 0, 0], loanRow 12000 40000 60000 [10000, 0, 0], loanRow 45000 40000 40000 [10000, 0, 0],
    loanRow 60000 40000 40000 [10000, 5000, 0], loanRow 39999 40000 40000 [10000, 5000, 1000], loanRow 0 40000 40000 [10000, 5000, 0] ]

/-- Every due date is paid, so that at least what the loan asks for itself was paid beside the bills. -/
def loanDrawn : List String :=
  (randoms 2614 300).map fun s =>
    let asks := 1000 + draw (next s) 16
    let bill := fun i => if next (s + 5 * i) / 16 % 4 = 0 then 0 else 1 + next (s + 7 * i) / 16 % (asks * 98 / 300)
    let bills := match [bill 1, bill 2, bill 3].mergeSort (fun a b => decide (b ≤ a)) with
      | 0 :: _ => [1, 0, 0] | sorted => sorted
    loanRow (draw (next (s + 40)) 17) asks (asks + (if s / 8 % 2 = 0 then 0 else draw (next (s + 41)) 16)) bills

def main (args : List String) : IO Unit := do
  write args "bill-parts.tsv" (cases ++ drawn)
  write args "card-bills.tsv" (cardCases ++ cardDrawn)
  write args "card-extra.tsv" (extraCases ++ extraDrawn)
  write args "bill-interest.tsv" (interestCases ++ interestDrawn)
  write args "bill-loan-interest.tsv" (loanCases ++ loanDrawn)
