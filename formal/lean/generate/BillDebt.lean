/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/bills compares its answer to "which bill pays which debt" with.
-/
import CashFlux.BillDebt
import CashFlux.Testing

open CashFlux.Testing CashFlux.BillDebt

/-- How often a bill comes in a year: every week, every two weeks, every month, every quarter and every year. -/
def cadences : List Nat := [52, 26, 12, 4, 1]

/-- Two debts (minimum, and 1 when it is in use) and three bills (amount, times a year, link or 0, 1 when it
pays none, and whether its name fits the first and the second debt); then the debt that each bill pays, or 0, and
1 for each debt that has no line of its own. The debts are 1 and 2. -/
def rows : List String :=
  (randoms 97 1500).map fun seed =>
    let at' (k : Nat) : Nat := next (seed + 31 * k) / 2 ^ 20
    let debts : List Debt := (List.range 2).map fun i =>
      { id := i + 1, least := if at' 9 % 3 = 0 then 62000 else (at' (1 + i) % 900 + 1) * 100, usable := at' (3 + i) % 9 != 0 }
    let bills := (List.range 3).map fun i =>
      let s := 10 * (i + 1)
      let target := debts[at' s % 2]?.getD ⟨0, 0, false⟩
      -- The minimum itself, a little more or less, or something else.
      let amount := match at' (s + 1) % 4 with
        | 0 => target.least
        | 1 => target.least + at' (s + 2) % 20000
        | 2 => target.least - min (target.least - 1) (at' (s + 2) % 20000)
        | _ => at' (s + 2) % 40000 + 1
      let times := cadences[at' (s + 3) % 7]?.getD 12
      let link := if at' (s + 4) % 5 < 3 then some (at' (s + 5) % 2 + 1) else none
      let one := at' (s + 6) % 2
      let two := at' (s + 7) % 2
      let suits (d : Debt) (named : Nat) : List Nat := if d.usable && named = 1 && d.least = amount then [d.id] else []
      let fits := (debts.zip [one, two]).flatMap fun (d, named) => suits d named
      (({ amount := amount, times := times, link := link, paysNone := link.isNone && at' (s + 8) % 6 = 0, fits := fits } : Bill), one, two)
    let list := bills.map (·.1)
    let debtText := debts.map fun d => s!"{d.least}\t{if d.usable then 1 else 0}"
    let billText := bills.map fun (b, one, two) =>
      s!"{b.amount}\t{b.times}\t{b.link.getD 0}\t{if b.paysNone then 1 else 0}\t{one}\t{two}"
    let paid := list.map fun b => toString ((paidBy debts b).getD 0)
    let gone := debts.map fun d => if covered debts list d then "1" else "0"
    "\t".intercalate (debtText ++ billText ++ paid ++ gone)

def main (args : List String) : IO Unit := do
  write args "bill-debt.tsv" rows
