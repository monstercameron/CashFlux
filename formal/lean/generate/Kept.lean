/-
SPDX-License-Identifier: MIT

Writes test vectors for internal/kernel/reports parts (CashFlux.Kept), including multi-currency
entries and cross-currency transfers, missing exchange rates, and excluded sides.
-/
import CashFlux.Kept
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Kept

/-- Place index 0..3: 0=accounts, 1=debts, 2=savings, 3=things. -/
def placeOf (n : Nat) : Place :=
  match n % 4 with
  | 0 => .accounts
  | 1 => .debts
  | 2 => .savings
  | _ => .things

def placeCode : Place → Nat
  | .accounts => 0
  | .debts => 1
  | .savings => 2
  | .things => 3

/-- Currency index 0..3:
0 = USD (base, 1/1), 1 = EUR (108/100), 2 = GBP (127/100), 3 = JPY (missing rate). -/
def rateOf (c : Nat) : Option (Nat × Nat) :=
  match c % 4 with
  | 0 => some (1, 1)
  | 1 => some (108, 100)
  | 2 => some (127, 100)
  | _ => none

/-- Format one scenario:
3 entries (place, curr, amount) = 9 cols
2 transfers (fromPlace, fromCurr, fromAmt, fromCounts, toPlace, toCurr, toAmt, toCounts) = 16 cols
outputs (kept, debts, saved, things, left, missing, divides) = 7 cols
Total = 32 tab-separated integers. -/
def formatCase (es : List (Nat × Nat × Int)) (ts : List (Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat)) : String :=
  let entries : List BookEntry := es.map fun (p, c, amt) => ⟨placeOf p, amt, rateOf c⟩
  let transfers : List Transfer := ts.map fun (fp, fc, fa, fcnt, tp, tc, ta, tcnt) =>
    ⟨placeOf fp, placeOf tp, fa, rateOf fc, fcnt ≠ 0, ta, rateOf tc, tcnt ≠ 0⟩
  let k := keptMC entries
  let d := partMC .debts entries transfers
  let s := partMC .savings entries transfers
  let th := partMC .things entries transfers
  let l := partMC .accounts entries transfers
  let miss := if transfers.any transferMissing then 1 else 0
  let div := if divides l d s th then 1 else 0
  let eFields := es.flatMap fun (p, c, amt) => [toString (p % 4), toString (c % 4), toString amt]
  let tFields := ts.flatMap fun (fp, fc, fa, fcnt, tp, tc, ta, tcnt) =>
    [toString (fp % 4), toString (fc % 4), toString fa, toString fcnt,
     toString (tp % 4), toString (tc % 4), toString ta, toString tcnt]
  "\t".intercalate (eFields ++ tFields ++ [toString k, toString d, toString s, toString th, toString l, toString miss, toString div])

/-- Hand-picked edge cases: cross-currency transfers with FX spread, missing rate on one side,
missing rate on both sides, same-place transfer with missing rate, excluded side, card paid in full,
and all-positive split (divides = 1). -/
def edgeCases : List String :=
  [ -- Cross-currency USD->EUR savings with different converted amounts (dest preferred)
    formatCase [(0, 0, 100000), (0, 0, 0), (0, 0, 0)]
               [(0, 0, 10000, 1, 2, 1, 9000, 1), (0, 0, 1, 0, 0, 0, 1, 0)],
    -- Cross-currency USD->JPY savings (dest has no rate -> falls back to USD source)
    formatCase [(0, 0, 100000), (1, 1, -20000), (2, 2, 5000)]
               [(0, 0, 15000, 1, 2, 3, 22000, 1), (0, 0, 1, 0, 0, 0, 1, 0)],
    -- Both sides JPY (missing rate reported, zero impact on sums)
    formatCase [(0, 0, 50000), (0, 3, 9999), (0, 0, 0)]
               [(0, 3, 5000, 1, 2, 3, 5000, 1), (0, 0, 1, 0, 0, 0, 1, 0)],
    -- Same-place JPY transfer (ignored, NOT missing)
    formatCase [(0, 0, 50000), (0, 0, 0), (0, 0, 0)]
               [(2, 3, 5000, 1, 2, 3, 5000, 1), (0, 0, 1, 0, 0, 0, 1, 0)],
    -- Savings EUR -> Debt GBP (non-accounts source preferred over dest)
    formatCase [(0, 0, 200000), (1, 2, -30000), (3, 1, 10000)]
               [(2, 1, 25000, 1, 1, 2, 21000, 1), (0, 0, 40000, 1, 3, 1, 35000, 1)],
    -- Destination excluded from reports -> falls back to source leg
    formatCase [(0, 0, 100000), (0, 0, 0), (0, 0, 0)]
               [(0, 0, 40000, 1, 2, 1, 35000, 0), (0, 0, 1, 0, 0, 0, 1, 0)],
    -- Both sides excluded from reports -> ignored, not missing
    formatCase [(0, 0, 100000), (0, 0, 0), (0, 0, 0)]
               [(0, 3, 40000, 0, 2, 3, 40000, 0), (0, 0, 1, 0, 0, 0, 1, 0)],
    -- Card bought in EUR, paid from USD checking (cross-currency debt payoff)
    formatCase [(0, 0, 300000), (1, 1, -50000), (0, 0, -100000)]
               [(0, 0, 55000, 1, 1, 1, 50000, 1), (0, 0, 50000, 1, 2, 2, 39000, 1)]
  ]

def randomCases : List String :=
  (randoms 809 292).map fun s =>
    let step (k : Nat) : Nat := next (s + 17 * k) / 2 ^ 16
    let mkEntry (i : Nat) : Nat × Nat × Int :=
      let p := step (3 * i + 1) % 4
      let c := step (3 * i + 2) % 4
      let mag : Int := ((step (3 * i + 3) % 200000) + 1 : Nat)
      let amt : Int := if step (3 * i + 4) % 3 = 0 then -mag else mag
      (p, c, amt)
    let mkTransfer (i : Nat) : Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat :=
      let base := 20 + 10 * i
      let fp := step (base + 1) % 4
      let tp := step (base + 2) % 4
      let fc := step (base + 3) % 4
      let tc := step (base + 4) % 4
      let fa := (step (base + 5) % 80000) + 1
      let ta := if fc = tc then fa else (step (base + 6) % 80000) + 1
      let fcnt := if step (base + 7) % 6 = 0 then 0 else 1
      let tcnt := if step (base + 8) % 6 = 0 then 0 else 1
      (fp, fc, fa, fcnt, tp, tc, ta, tcnt)
    formatCase [mkEntry 0, mkEntry 1, mkEntry 2] [mkTransfer 0, mkTransfer 1]

def main (args : List String) : IO Unit :=
  write args "kept.tsv" (edgeCases ++ randomCases)
