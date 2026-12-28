/-
SPDX-License-Identifier: MIT

Writes formal/lean/vectors/recurring-pages.tsv for CashFlux.RecurringPages:
  kind 0: items of a household, their shares, and the totals of the Recurring page
  kind 1: a bill made from a payment, and the due date that the payment is given to

An item is `kind:amount:cadence:rated:state` (kind 0 income, 1 the loan's payment, 2 subscription,
3 commitment; state 0 in use, 1 paused, 2 cancelled). Go test: internal/kernel/recurring/pages_model_test.go
(TestRecurringPagesMatchTheProvedModel).
-/
import CashFlux.RecurringPages
import CashFlux.Testing

open CashFlux.Testing CashFlux.RecurringPages
open CashFlux.Coming (CalDate Schedule Cadence)

private def cadences : List (Cadence × String × Nat) :=
  [(.daily, "daily", 365), (.weekly, "weekly", 52), (.biweekly, "biweekly", 26), (.fourWeeks, "every-4-weeks", 13),
   (.semimonthly, "semimonthly", 24), (.monthly, "monthly", 12), (.quarterly, "quarterly", 4),
   (.twiceAYear, "twice-a-year", 2), (.yearly, "yearly", 1)]

private def cadence (i : Nat) : Cadence × String × Nat := cadences.getD (i % 9) (.monthly, "monthly", 12)

private structure Spec where
  kind : Kind
  amount : Nat
  every : Nat
  rated : Bool
  state : Nat

private def Spec.item (s : Spec) : Item := ⟨s.kind, s.amount * (cadence s.every).2.2, s.rated, s.state == 0⟩

private def kindNumber : Kind → Nat
  | .income => 0 | .debt => 1 | .subscription => 2 | .commitment => 3

private def bit (b : Bool) : String := if b then "1" else "0"

private def household (specs : List Spec) : String :=
  let items := specs.map Spec.item
  let total (p : Item → Bool) : String :=
    let y := yearOf p items
    s!"{(items.filter fun i => i.inUse && p i).length}:{y}:{month y}:{bit (missing p items)}"
  "\t".intercalate [
    "0",
    ",".intercalate (specs.map fun s => s!"{kindNumber s.kind}:{s.amount}:{(cadence s.every).2.1}:{bit s.rated}:{s.state}"),
    ",".intercalate (items.map fun i => toString (percent items i)),
    total (isKind .income), total goesOut, total (isKind .debt), total (isKind .subscription), total (isKind .commitment)]

private def date (d : CalDate) : String :=
  let two (n : Nat) : String := if n < 10 then s!"0{n}" else toString n
  s!"{d.year}-{two d.month}-{two d.day}"

private def payment (every : Nat) (next paid : CalDate) : String :=
  let c := cadence every
  s!"1\t{c.2.1}\t{date next}\t{date paid}\t{date (nearestDue ⟨c.1, next, 0, CashFlux.Coming.daysAround next.day⟩ paid)}"

private def pick (s k : Nat) : Nat := next (s + 7919 * k) / 2 ^ 16

private def households : List String :=
  let fixed := [
    household [⟨.commitment, 1000, 8, true, 0⟩, ⟨.commitment, 1000, 8, true, 0⟩, ⟨.subscription, 1000, 8, true, 0⟩],
    household [⟨.commitment, 1000, 5, true, 0⟩, ⟨.subscription, 1599, 5, false, 0⟩, ⟨.income, 300000, 2, true, 0⟩],
    household [⟨.commitment, 1000, 5, true, 1⟩, ⟨.commitment, 7, 0, true, 0⟩, ⟨.subscription, 999, 1, false, 2⟩],
    household [⟨.debt, 48000, 5, true, 0⟩, ⟨.commitment, 1, 8, true, 0⟩],
    household [⟨.commitment, 100000000000000, 0, true, 0⟩, ⟨.commitment, 100000000000000, 1, true, 0⟩],
    household [⟨.commitment, 1, 8, true, 0⟩, ⟨.commitment, 199, 8, true, 0⟩]]
  let random := (randoms 1661 60).map fun s =>
    let n := pick s 1 % 7 + 1
    household ((List.range n).map fun i =>
      let k := 10 + 10 * i
      -- the household has one loan, so that at most the first item pays it
      let kind : Kind := match pick s k % 4 with
        | 0 => if i = 0 then .debt else .commitment | 1 => .income | 2 => .subscription | _ => .commitment
      let kind := if i = 0 && pick s 2 % 3 == 0 then Kind.debt else kind
      let amount := pick s (k + 1) % (if pick s (k + 2) % 6 == 0 then 20000000000 else 90000) + 1
      ⟨kind, amount, if kind == .debt then 5 else pick s (k + 3), kind == .debt || pick s (k + 4) % 7 != 0,
        if kind != .debt && pick s (k + 5) % 5 == 0 then pick s (k + 6) % 2 + 1 else 0⟩)
  fixed ++ random

private def payments : List String :=
  let fixed := [
    payment 1 ⟨2026, 3, 20⟩ ⟨2026, 3, 16⟩, payment 1 ⟨2026, 3, 20⟩ ⟨2026, 3, 17⟩, payment 1 ⟨2026, 3, 20⟩ ⟨2026, 3, 19⟩,
    payment 0 ⟨2026, 3, 19⟩ ⟨2026, 3, 18⟩,
    payment 5 ⟨2026, 3, 31⟩ ⟨2026, 1, 31⟩, payment 5 ⟨2026, 3, 31⟩ ⟨2026, 3, 1⟩, payment 5 ⟨2026, 3, 30⟩ ⟨2024, 2, 26⟩,
    payment 5 ⟨2026, 3, 18⟩ ⟨2026, 2, 13⟩, payment 5 ⟨2026, 3, 18⟩ ⟨2026, 2, 14⟩, payment 5 ⟨2026, 3, 18⟩ ⟨2026, 2, 22⟩,
    payment 5 ⟨2026, 3, 18⟩ ⟨2026, 2, 23⟩, payment 4 ⟨2026, 4, 1⟩ ⟨2026, 3, 11⟩, payment 4 ⟨2026, 4, 1⟩ ⟨2026, 3, 18⟩,
    payment 8 ⟨2028, 2, 29⟩ ⟨2026, 3, 2⟩, payment 6 ⟨2026, 5, 31⟩ ⟨2025, 11, 29⟩]
  let random := (randoms 1662 70).map fun s =>
    let next : CalDate := CashFlux.Coming.addDaysNat ⟨2026, 3, 18⟩ (pick s 1 % 40)
    let paid := CashFlux.Coming.subDaysNat ⟨2026, 3, 18⟩ (pick s 2 % (if pick s 3 % 2 == 0 then 8 else 400))
    payment (pick s 4) next paid
  fixed ++ random

def main (args : List String) : IO Unit := write args "recurring-pages.tsv" (households ++ payments)
