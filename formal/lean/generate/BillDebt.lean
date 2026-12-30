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
pays none, whether its name fits the first and the second debt, and 1 when it is in euros while the debts are in
dollars); the dollars for 100 euros, or 0 without a rate, now and on the day on which the bills were saved, and what the
minimum of each debt was then; then the debt that each bill pays, or 0, 1 for each debt
that has no line of its own, and what its bills come to in a month, or 0 when one has no rate. The debts are 1 and 2. -/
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
      let foreign := at' (s + 9) % 3 = 0
      let suits (d : Debt) (named : Nat) : List Nat := if !foreign && d.usable && named = 1 && d.least = amount then [d.id] else []
      let fits := (debts.zip [one, two]).flatMap fun (d, named) => suits d named
      (({ amount := amount, foreign := foreign, times := times, link := link, paysNone := link.isNone && at' (s + 8) % 6 = 0, fits := fits } : Bill), one, two)
    let list := bills.map (·.1)
    let debtText := debts.map fun d => s!"{d.least}\t{if d.usable then 1 else 0}"
    let billText := bills.map fun (b, one, two) =>
      s!"{b.amount}\t{b.times}\t{b.link.getD 0}\t{if b.paysNone then 1 else 0}\t{one}\t{two}\t{if b.foreign then 1 else 0}"
    let hundred := if at' 7 % 5 = 0 then 0 else 50 + at' 8 % 150
    let rate : Option Rate := if hundred = 0 then none else some ⟨hundred, 100⟩
    let hundredThen := if at' 10 % 3 = 0 then 0 else 50 + at' 11 % 150
    let saved : Option Rate := if hundredThen = 0 then none else some ⟨hundredThen, 100⟩
    -- The payment of then: the same, or another one that goes up to more than double.
    let leastThen (d : Debt) : Nat := if at' (11 + d.id) % 3 = 0 then d.least else (at' (13 + d.id) % 900 + 1) * 100
    let paid := list.map fun b => toString ((paidBy debts b).getD 0)
    let gone := debts.map fun d => if stands rate saved debts list d (leastThen d) then "1" else "0"
    let each := debts.map fun d =>
      toString (if stands rate saved debts list d (leastThen d) && !unknown rate debts list d.id then eachMonth rate debts list d.id else 0)
    "\t".intercalate (debtText ++ billText ++ [toString hundred, toString hundredThen] ++ debts.map (fun d => toString (leastThen d)) ++ paid ++ gone ++ each)

def main (args : List String) : IO Unit := do
  write args "bill-debt.tsv" rows
