/-
SPDX-License-Identifier: MIT

Writes test vectors for credit-card statement period partitioning and multi-card envelope
funding (internal/cardpayment, StatementPeriod and Compute).
-/
import CashFlux.CardPayment
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.CardPayment

/-- Part 1 (kind=0): statement period vectors covering month-end clamping (days 28..31 across
leap and non-leap years, Jan/Feb/Mar/Apr/Dec boundaries) + random dates.
Format: 0, dueDay, y, m, d, sy, sm, sd, ey, em, ed, 0, 0, 0, 0, 0, 0 -/
def periodVectors : List String :=
  let edges : List (Nat × CalDate) :=
    [0, 1, 15, 28, 29, 30, 31].flatMap fun due =>
      [ ⟨2026, 1, 1⟩, ⟨2026, 1, 31⟩, ⟨2026, 2, 1⟩, ⟨2026, 2, 28⟩,
        ⟨2026, 3, 1⟩, ⟨2026, 3, 2⟩, ⟨2026, 3, 28⟩, ⟨2026, 3, 29⟩, ⟨2026, 3, 31⟩,
        ⟨2026, 4, 30⟩, ⟨2026, 5, 1⟩, ⟨2026, 12, 31⟩,
        ⟨2024, 2, 28⟩, ⟨2024, 2, 29⟩, ⟨2024, 3, 1⟩, ⟨2024, 3, 30⟩ ].map fun dt => (due, dt)
  let randoms' := (randoms 601 500).map fun s =>
    let due := s % 32
    let y := 2020 + (s / 32) % 12
    let m := 1 + (s / 512) % 12
    let d := 1 + (s / 8192) % (daysInMonth y m)
    (due, ⟨y, m, d⟩)
  (edges ++ randoms').map fun (due, dt) =>
    let (s, e) := statementPeriod due dt
    s!"0\t{due}\t{dt.year}\t{dt.month}\t{dt.day}\t{s.year}\t{s.month}\t{s.day}\t{e.year}\t{e.month}\t{e.day}\t0\t0\t0\t0\t0\t0"

/-- Part 2 (kind=1): 2-card shared-envelope funding vectors.
Two budget pools: pool1 covers cat 1, pool2 covers cats 1 & 2 (overlap).
Card 1 has 2 purchases (cat c1a, amt a1a; cat c1b, amt a1b); Card 2 has 1 purchase (cat c2, amt a2).
Format: 1, p1Avail, p2Avail, c1a, a1a, c1b, a1b, c2, a2,
  c1Stmt, c1Fund, c1Unf, c2Stmt, c2Fund, c2Unf, remPool1, remPool2 -/
def fundingVectors : List String :=
  (randoms 602 1000).map fun s =>
    let p1 := draw (next s) 22
    let p2 := draw (next (s + 1)) 22
    let c1a := (s / 3) % 4      -- 0=uncat, 1=both, 2=pool2, 3=unbudgeted
    let a1a := draw (next (s + 2)) 20 + 1
    let c1b := (s / 13) % 4
    let a1b := draw (next (s + 3)) 20 + 1
    let c2 := (s / 29) % 4
    let a2 := draw (next (s + 4)) 20 + 1
    let pools : List Pool := [⟨[1], p1⟩, ⟨[1, 2], p2⟩]
    let cards : List (List Purchase) := [[⟨c1a, a1a⟩, ⟨c1b, a1b⟩], [⟨c2, a2⟩]]
    let (results, after) := fundCards pools cards
    let r1 := results.getD 0 ⟨0, 0⟩
    let r2 := results.getD 1 ⟨0, 0⟩
    let rem1 := (after.getD 0 ⟨[], 0⟩).avail
    let rem2 := (after.getD 1 ⟨[], 0⟩).avail
    s!"1\t{p1}\t{p2}\t{c1a}\t{a1a}\t{c1b}\t{a1b}\t{c2}\t{a2}\t{r1.statement}\t{r1.funded}\t{r1.unfunded}\t{r2.statement}\t{r2.funded}\t{r2.unfunded}\t{rem1}\t{rem2}"

def main (args : List String) : IO Unit := do
  write args "card-payment.tsv" (periodVectors ++ fundingVectors)
