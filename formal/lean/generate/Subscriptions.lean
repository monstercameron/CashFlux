/-
SPDX-License-Identifier: MIT

Writes test vectors for internal/subscriptions: MonthlyAmountChecked, AnnualAmountChecked,
MonthlyTotalChecked, AnnualTotalChecked, AnnualSavingsChecked, SharePercentChecked,
SpendingSharePercentChecked, and BuildFinancialSummary.
-/
import CashFlux.Subscriptions
import CashFlux.Testing

open CashFlux.Testing CashFlux.Subscriptions

private def fmtCadence : Cadence → String
  | .weekly => "weekly"
  | .monthly => "monthly"
  | .yearly => "yearly"

private def fmtSub (s : Sub) : String :=
  s!"{s.name}:{fmtCadence s.cadence}:{s.amount}"

private def fmtPairs (ps : List (String × Nat)) : String :=
  ";".intercalate (ps.map fun (k, v) => s!"{k}:{v}")

/-- Kind 0: Single-subscription MonthlyAmountChecked and AnnualAmountChecked (including large
values near int64/52, negative signed inputs, mod-3 remainders 0/1/2 for weekly, and mod-12
remainders for yearly).
Format: 0 \t cadence \t amount \t wantMonthly \t wantAnnual -/
private def singleVectors : List String :=
  let mk (c : Cadence) (amt : Int) : String :=
    s!"0\t{fmtCadence c}\t{amt}\t{monthlyAmount c amt}\t{annualAmount c amt}"
  let edges : List (Cadence × Int) :=
    [ (.weekly, 0), (.weekly, 1), (.weekly, 2), (.weekly, 3), (.weekly, 4), (.weekly, 5),
      (.weekly, 2500), (.weekly, -2500), (.weekly, 1200), (.weekly, 177372538509662675),
      (.monthly, 0), (.monthly, 1599), (.monthly, -1599), (.monthly, 768614336404564650),
      (.yearly, 0), (.yearly, 1), (.yearly, 11), (.yearly, 12), (.yearly, 1200), (.yearly, -12000),
      (.yearly, 2 ^ 62) ]
  let rand : List (Cadence × Int) := (randoms 1401 180).map fun s =>
    let cad := match s % 3 with
      | 0 => Cadence.weekly
      | 1 => Cadence.monthly
      | _ => Cadence.yearly
    let bits := match cad with
      | .weekly => 55
      | .monthly => 57
      | .yearly => 61
    let mag : Int := (draw (next (s + 1)) bits : Nat)
    let amt := if (s / 3) % 4 == 0 then -mag else mag
    (cad, amt)
  (edges ++ rand).map fun (c, a) => mk c a

/-- Kind 1: SharePercentChecked and SpendingSharePercentChecked (including wide-intermediate
values near MaxInt64).
Format: 1 \t part \t total \t trailingExp \t trailingMonths \t wantShare \t wantSpendShare -/
private def shareVectors : List String :=
  let mk (part total trailExp trailMonths : Nat) : String :=
    s!"1\t{part}\t{total}\t{trailExp}\t{trailMonths}\t{sharePercent part total}\t{spendingSharePercent part trailExp trailMonths}"
  let edges : List String :=
    [ mk 0 1 1 1,
      mk 1 1 1 1,
      mk 5200 6200 30000 3,
      mk 1000 6200 30000 3,
      mk (2 ^ 62) (2 ^ 62) (2 ^ 62) 3,
      mk (2 ^ 62) (2 ^ 62) (2 ^ 61) 6,
      mk 999 1000 3000 3,
      mk 1 3 9 3 ]
  let rand : List String := (randoms 1402 180).map fun s =>
    let part := draw (next s) 54
    let total := draw (next (s + 1)) 54 + 1
    let trailExp := draw (next (s + 2)) 54 + 1
    let trailMonths := (s / 7) % 24 + 1
    mk part total trailExp trailMonths
  edges ++ rand

/-- Kind 2: MonthlyTotalChecked, AnnualTotalChecked, AnnualSavingsChecked, and
BuildFinancialSummary.
Format: 2 \t active \t countedMask \t selMask \t trailExp \t trailMonths \t activeM \t countedM \t countedA \t selA \t rowMs \t rowShares \t hasSp \t spPct -/
private def summaryVectors : List String :=
  let mk (active : List Sub) (countedFlags selFlags : List Bool) (trailExp trailMonths : Nat) : String :=
    let counted := (active.zip countedFlags).filterMap fun (s, keep) => if keep then some s else none
    let selNames := (active.zip selFlags).filterMap fun (s, keep) => if keep then some s.name else none
    let sel (name : String) : Bool := selNames.any (· == name)
    let f := buildFinancialSummary active counted sel trailExp trailMonths
    let actStr := ";".intercalate (active.map fmtSub)
    let cMask := ",".intercalate (countedFlags.map fun b => if b then "1" else "0")
    let sMask := ",".intercalate (selFlags.map fun b => if b then "1" else "0")
    s!"2\t{actStr}\t{cMask}\t{sMask}\t{trailExp}\t{trailMonths}\t{f.activeMonthly}\t{f.countedMonthly}\t{f.countedAnnual}\t{f.selectedAnnual}\t{fmtPairs f.rowMonthlies}\t{fmtPairs f.rowShares}\t{if f.hasSpendingShare then 1 else 0}\t{f.spendingShare}"
  let edges : List String :=
    [ mk [] [] [] 0 0,
      mk [⟨"weekly", .weekly, 1200⟩, ⟨"yearly", .yearly, 12000⟩] [true, false] [false, true] 30000 3,
      mk [⟨"a", .monthly, 0⟩, ⟨"b", .weekly, 0⟩] [true, true] [true, false] 10000 3,
      mk [⟨"a", .monthly, 1599⟩, ⟨"b", .weekly, 2500⟩, ⟨"c", .yearly, 11999⟩] [true, true, true] [true, true, true] 0 3,
      mk [⟨"a", .monthly, 1599⟩, ⟨"b", .weekly, 2500⟩, ⟨"c", .yearly, 11999⟩] [false, false, false] [false, false, false] 50000 0 ]
  let rand : List String := (randoms 1403 180).map fun s =>
    let n := s % 6 + 1
    let active : List Sub := (List.range n).map fun i =>
      let si := next (s + i * 29 + 5)
      let cad := match si % 3 with
        | 0 => Cadence.weekly
        | 1 => Cadence.monthly
        | _ => Cadence.yearly
      let mag : Int := (draw (next (si + 1)) 20 : Nat)
      let amt := if (si / 3) % 5 == 0 then -mag else mag
      ⟨s!"s{i}", cad, amt⟩
    let cFlags := (List.range n).map fun i => (next (s + i * 11 + 3)) % 3 != 0
    let sFlags := (List.range n).map fun i => (next (s + i * 17 + 9)) % 2 == 0
    let trailExp := if s % 7 == 0 then 0 else draw (next (s + 41)) 24 + 1
    let trailMonths := if (s / 7) % 7 == 0 then 0 else (s / 13) % 12 + 1
    mk active cFlags sFlags trailExp trailMonths
  edges ++ rand

def main (args : List String) : IO Unit := do
  write args "subscriptions.tsv" (singleVectors ++ shareVectors ++ summaryVectors)
