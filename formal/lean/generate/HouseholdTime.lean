/-
SPDX-License-Identifier: MIT

Writes formal/lean/vectors/household-time.tsv for CashFlux.HouseholdTime. There are three people, 0 to 2.
`owed` rows: costs and payments, the oldest first, as `day/currency/kind/payer/part0,part1,part2` joined by `;`
  (day 0 has no date, day 1 is the first of January 2026; kind 0 is a cost, 1 a payment to whoever has a part)
  | costs since all were even | the day of the first of them | how each person stands (0 even, 1 owes, 2 is owed,
  3 both or in several currencies) and how much.
`course` rows: transactions as `day/income/person=amount,...` joined by `;` (day 0 is the first of the month, 17 is
  today; person 3 is nobody; spending is below zero when money came back) | for each person and nobody, 1 when
  something counts for them, and what came in and went out on each day | what was kept on each day.
Go test: internal/kernel/household/time_model_test.go.
-/
import CashFlux.HouseholdTime
import CashFlux.Testing

open CashFlux.Testing CashFlux.HouseholdTime

/-! Who owes whom -/

private structure Written where
  day : Nat
  currency : Nat
  payment : Bool
  payer : Nat
  parts : List Nat

private def Written.deal (w : Written) : Deal :=
  let total := w.parts.sum
  ⟨w.day, !w.payment, w.parts.mapIdx fun (i p : Nat) => ((if i = w.payer then (total : Int) else 0) - (p : Int) : Int)⟩

private def owedRow (list : List Written) : String :=
  let text := ";".intercalate (list.map fun w =>
    s!"{w.day}/{w.currency}/{if w.payment then 1 else 0}/{w.payer}/{",".intercalate (w.parts.map toString)}")
  let ends := [0, 1, 2].map fun c => scan (none_ 3) ((list.filter (·.currency == c)).map Written.deal)
  let owed := owedFor ends
  let stands := (List.range 3).map fun p =>
    let s := standing (ends.map fun e => e.nets.getD p 0)
    let way := match s.1 with | .even => 0 | .owes => 1 | .owed => 2 | .mixed => 3
    s!"{way}:{s.2}"
  "\t".intercalate (["owed", text, toString owed.1, toString owed.2] ++ stands)

private def bill (day currency payer a b c : Nat) : Written := ⟨day, currency, false, payer, [a, b, c]⟩
private def pays (day currency payer a b c : Nat) : Written := ⟨day, currency, true, payer, [a, b, c]⟩

private def owedFixed : List String := [
  owedRow [bill 3 0 0 100 100 100],
  owedRow [bill 3 0 0 500 0 0],                                                      -- a cost for oneself
  owedRow [bill 3 0 0 500 0 0, bill 4 0 0 0 7 0],                                    -- it does not count later
  owedRow [bill 3 0 0 100 100 0, pays 5 0 1 100 0 0],                                -- even again
  owedRow [bill 3 0 0 100 100 0, pays 5 0 1 100 0 0, bill 9 0 1 40 40 0],            -- only the new cost
  owedRow [bill 3 0 0 100 100 0, pays 5 0 1 99 0 0, bill 9 0 1 40 40 0],             -- a cent short
  owedRow [bill 3 0 0 100 100 0, bill 6 0 1 100 100 0],                              -- two costs even each other out
  owedRow [bill 3 0 0 100 100 0, bill 6 0 1 100 100 0, bill 6 0 1 0 0 30],
  owedRow [pays 3 0 0 0 50 0], owedRow [pays 3 0 0 0 50 0, bill 8 0 2 10 10 10],     -- a payment before any cost
  owedRow [bill 0 0 0 0 100 0, bill 6 0 0 0 100 0], owedRow [bill 0 0 0 0 100 0, pays 5 0 1 100 0 0, bill 6 0 0 0 100 0],
  owedRow [bill 8 0 0 0 100 0, bill 9 1 0 0 100 0], owedRow [bill 8 1 0 0 100 0, bill 9 0 0 0 100 0],
  owedRow [bill 8 0 0 0 100 0, bill 9 1 1 100 0 0], owedRow [bill 0 1 0 0 100 0, bill 9 0 0 0 100 0],
  owedRow [bill 2 1 0 0 100 0, pays 4 1 1 100 0 0, bill 9 0 0 0 100 0],
  owedRow [bill 2 2 0 0 100 0, bill 5 0 0 0 100 0],                                  -- one without a rate
  owedRow [bill 7 0 0 0 100 0, pays 7 0 1 100 0 0, bill 7 0 0 0 30 0],               -- all on one day
  owedRow [bill 7 0 0 0 9000000000000 0, bill 8 0 2 9000000000000 1 0]]

private def pick (s k : Nat) : Nat := next (s + 7919 * k) / 2 ^ 16

/-- A random history. Every third entry pays back what the first person who owes something owes. -/
private def history (s : Nat) : List Written := Id.run do
  let mut out : List Written := []
  let mut day := pick s 0 % 3
  for i in [0 : pick s 1 % 9 + 1] do
    let k := 10 * i
    let currency := if pick s (k + 11) % 4 == 0 then pick s (k + 12) % 3 else 0
    let nets := (scan (none_ 3) ((out.filter (·.currency == currency)).map Written.deal)).nets
    let from_ := (nets.findIdx? (· < 0))
    let to := (nets.findIdx? (· > 0))
    day := day + pick s (k + 13) % 12
    match from_, to with
    | some f, some t =>
      if pick s (k + 14) % 3 != 0 then
        let amount := min (nets.getD f 0).natAbs (nets.getD t 0).natAbs
        out := out ++ [⟨day, currency, true, f, (List.range 3).map fun p => if p = t then amount else 0⟩]
        continue
    | _, _ => pure ()
    let size := pick s (k + 15) % 30000 + 1
    let parts := (List.range 3).map fun p => if pick s (k + 16 + p) % 3 == 0 then 0 else size + p % 2
    out := out ++ [⟨day, currency, false, pick s (k + 19) % 3, if parts.sum = 0 then [size, size, 0] else parts⟩]
  return out

/-! Day by day -/

private structure Written2 where
  day : Int
  income : Bool
  lines : List (Nat × Int)

private def courseRow (list : List Written2) : String :=
  let text := ";".intercalate (list.map fun w =>
    s!"{w.day}/{if w.income then 1 else 0}/{",".intercalate (w.lines.map fun l => s!"{l.1}={l.2}")}")
  let entries : List Entry := list.flatMap fun w => w.lines.map fun l => ⟨w.day, l.1, w.income, l.2⟩
  let days := (List.range 18).map fun (d : Nat) => (d : Int)
  let sides := (List.range 4).map fun p =>
    let there := entries.any fun e => e.person == p && decide (0 ≤ e.day) && decide (e.day ≤ 17)
    let cells := days.map fun d => shown (upTo d p true entries) (upTo d p false entries)
    s!"{if there then 1 else 0}:{",".intercalate (cells.map fun c => toString c.1)}:{",".intercalate (cells.map fun c => toString c.2)}"
  "\t".intercalate (["course", text] ++ sides ++ [",".intercalate (days.map fun d => toString (kept d entries))])

private def spent (day : Int) (person : Nat) (amount : Int) : Written2 := ⟨day, false, [(person, amount)]⟩
private def got (day : Int) (person : Nat) (amount : Int) : Written2 := ⟨day, true, [(person, amount)]⟩

private def courseFixed : List String := [
  courseRow [spent 0 0 100, spent 17 0 50, spent 18 0 9999, spent (-1) 0 8888],       -- both ends of the days
  courseRow [got 0 0 100, got 17 1 50, got 18 2 9999, got (-1) 3 8888],
  courseRow [spent 2 1 (-200)], courseRow [spent 2 1 (-200), spent 5 1 199], courseRow [spent 2 1 (-200), spent 5 1 200],
  courseRow [spent 2 1 (-200), got 3 1 500, spent 9 1 1300],                          -- more came back than was spent
  courseRow [⟨4, true, [(0, 1500), (1, -500)]⟩], courseRow [⟨4, true, [(0, 1500), (1, -500)]⟩, got 6 1 499, got 8 1 1],
  courseRow [⟨4, true, [(0, 1500), (1, -500)]⟩, spent 6 1 (-700)],                    -- both sides turn over
  courseRow [⟨4, false, [(0, 1500), (2, -500), (3, 20)]⟩, spent 6 3 1], courseRow [spent 3 3 7, got 3 3 9],
  courseRow [spent 18 0 1], courseRow [spent (-1) 0 1]]

private def anyCourse (s : Nat) : List Written2 :=
  (List.range (pick s 0 % 9 + 1)).filterMap fun (i : Nat) =>
    let k := 20 * i
    let day : Int := (pick s (k + 1) % 22 : Nat) - 2
    let lines : List (Nat × Int) := (List.range (pick s (k + 2) % 3 + 1)).map fun (j : Nat) =>
      let amount : Int := (pick s (k + 5 + j) % 90000 + 1 : Nat)
      (pick s (k + 8 + j) % 4, if pick s (k + 11 + j) % 4 == 0 then -amount else amount)
    let income := pick s (k + 3) % 3 == 0
    let total := (lines.map Prod.snd).sum
    if total = 0 ∨ (income ∧ total < 0) then none else some ⟨day, income, lines⟩

def main (args : List String) : IO Unit :=
  write args "household-time.tsv"
    (owedFixed ++ (randoms 771 70).map (fun s => owedRow (history s)) ++ courseFixed
      ++ ((randoms 772 50).map anyCourse).filterMap fun c => if c.isEmpty then none else some (courseRow c))
