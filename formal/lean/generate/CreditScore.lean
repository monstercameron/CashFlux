/-
SPDX-License-Identifier: MIT

Writes formal/lean/vectors/credit-score.tsv for CashFlux.CreditScore. Today is the twentieth of June 2026.
Columns: cards as `above:balance:limit:due day:first entry:payments` joined by `|`, with days as `y-m-d` and
payments as `day/amount;...` | percent used (-1 without a limit), its score, what to pay for 30% and for 10%,
payments in time (-1 when nothing can be judged), age (-1 without a card), the estimate.
Go test: internal/engineenv/credit_model_test.go (TestTheCreditScoreMatchesTheProvedModel).
-/
import CashFlux.CreditScore
import CashFlux.Testing

open CashFlux.Testing CashFlux.CreditScore
open CashFlux.LoanPages (serialDay)

private structure Date where
  y : Nat
  m : Nat
  d : Nat

private def Date.text (x : Date) : String := s!"{x.y}-{x.m}-{x.d}"
private def Date.serial (x : Date) : Nat := serialDay x.y x.m x.d

private def today : Date := ⟨2026, 6, 20⟩
private def thisMonth : Nat := 2026 * 12 + 5

private structure Raw where
  above : Bool
  owes : Int
  limit : Nat
  due : Nat
  first : Date
  pays : List (Date × Nat)

private def Raw.card (r : Raw) : Card :=
  ⟨r.above, if r.above then r.owes else -r.owes, r.limit, r.due, r.first.serial, r.pays.map fun p => (p.1.serial, p.2)⟩

/-- Whole months since the first entry. -/
private def months (x : Date) : Nat :=
  let all := (today.y * 12 + today.m) - (x.y * 12 + x.m)
  if today.d < x.d then all - 1 else all

private def row (raw : List Raw) : String :=
  let cards := raw.map Raw.card
  let util := used cards
  let score := CashFlux.HealthScoreModel.creditUtilScore util
  let time := onTime (judgedOf thisMonth today.serial cards)
  let age : Int := if raw.isEmpty then -1 else
    (min 100 ((raw.map fun r => months r.first).sum / raw.length * 100 / 84) : Nat)
  let text := if raw.isEmpty then "-" else "|".intercalate (raw.map fun r =>
    let pays := if r.pays.isEmpty then "-" else ";".intercalate (r.pays.map fun p => s!"{p.1.text}/{p.2}")
    s!"{if r.above then 1 else 0}:{r.card.balance}:{r.limit}:{r.due}:{r.first.text}:{pays}")
  let total (percent : Nat) := ((limited cards).map (payTo percent)).sum
  "\t".intercalate ([text] ++ ([util, (score : Int), (total 30 : Int), (total 10 : Int), time, age,
    (weigh score time age : Int)] : List Int).map toString)

private def old : Date := ⟨2019, 1, 5⟩

private def fixed : List String := [
  row [],
  row [⟨true, 50000, 100000, 0, old, []⟩], row [⟨false, 50000, 100000, 0, old, []⟩],
  row [⟨true, -50000, 100000, 0, old, []⟩], row [⟨false, -50000, 100000, 0, old, []⟩],      -- paid too much
  row [⟨true, -50000, 100000, 0, old, []⟩, ⟨true, 30000, 100000, 0, old, []⟩],
  row [⟨true, 30000, 100000, 0, old, []⟩], row [⟨true, 30001, 100000, 0, old, []⟩], row [⟨true, 500, 0, 0, old, []⟩],
  row [⟨true, 5000, 100000, 15, old, [(⟨2026, 3, 14⟩, 10), (⟨2026, 4, 15⟩, 10), (⟨2026, 5, 20⟩, 10)]⟩], -- all in time
  row [⟨true, 5000, 100000, 15, old, [(⟨2026, 3, 14⟩, 10), (⟨2026, 4, 15⟩, 10), (⟨2026, 5, 21⟩, 10)]⟩], -- one a day too late
  row [⟨true, 5000, 100000, 31, old, [(⟨2026, 3, 31⟩, 10), (⟨2026, 5, 1⟩, 10), (⟨2026, 5, 30⟩, 10)]⟩],
  row [⟨true, 5000, 100000, 15, ⟨2026, 4, 18⟩, []⟩],                         -- a new card
  row [⟨true, 0, 100000, 15, old, []⟩],                                      -- nothing was owed
  row [⟨true, 0, 100000, 15, old, [(⟨2026, 5, 10⟩, 700)]⟩],                   -- until May, that is
  row [⟨true, 0, 100000, 15, old, [(⟨2026, 6, 24⟩, 700)]⟩],                   -- a payment entered for a later day
  row [⟨true, 5000, 100000, 15, ⟨2019, 6, 20⟩, []⟩], row [⟨true, 5000, 100000, 15, ⟨2019, 6, 21⟩, []⟩]]

private def pick (s k : Nat) : Nat := next (s + 7919 * k) / 2 ^ 16

private def anyCard (s k : Nat) : Raw :=
  let limit := if pick s k % 6 == 0 then 0 else (pick s (k + 1) % 50 + 1) * 10000 + pick s (k + 1) % 97
  let owes : Int := (pick s (k + 2) % 520000 : Nat)
  let owes := if pick s (k + 3) % 5 == 0 then -(owes / 9) else if pick s (k + 3) % 5 == 1 then 0 else owes
  let first : Date := if pick s (k + 4) % 4 == 0 then ⟨2026, pick s (k + 5) % 3 + 2, pick s (k + 6) % 28 + 1⟩
    else ⟨2017 + pick s (k + 5) % 8, pick s (k + 7) % 12 + 1, pick s (k + 6) % 28 + 1⟩
  let pays := ([3, 4, 5, 6] : List Nat).filterMap fun m =>
    if pick s (k + 10 + m) % 3 == 0 then none
    else some ((⟨2026, m, pick s (k + 20 + m) % 28 + 1⟩ : Date), pick s (k + 30 + m) % 9000 + 1)
  let pays := pays.filter fun p => first.serial < p.1.serial
  ⟨pick s (k + 8) % 2 == 0, owes, limit, if pick s (k + 9) % 6 == 0 then 0 else pick s (k + 40) % 31 + 1, first, pays⟩

private def anyRow (s : Nat) : String := row ((List.range (pick s 1 % 3 + 1)).map fun (i : Nat) => anyCard s (100 * (i + 1)))

def main (args : List String) : IO Unit := write args "credit-score.tsv" (fixed ++ (randoms 1711 100).map anyRow)
