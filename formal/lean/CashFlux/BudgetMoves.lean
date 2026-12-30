/-
SPDX-License-Identifier: MIT

Calculations of Budgets (slice 7):
1. Covering one budget from another (`CoverOffer`, `share`, `addUp`, `Cover`, `PlanCover`,
   `StandingCoverShares`, `FromNext`): what leaves sources arrives at destinations to the cent
   within each currency, never exceeds source free room, never exceeds need, undo restores
   exact prior limits, and multi-currency missing rates are named.
2. Moving, spreading, and raising (`AdjustAll` / `AdjustPreview`, `SpreadSavings` / `spread`,
   `Raise`, `Release`, `planner.within`, `FlexPlan.With` / `FlexPlan.Over`): parts add up to
   the whole, limits and refusals hold, and undo restores exact prior state.
3. The year plan / annual grid (`BuildAnnualGrid`, `buildAnnualRow`, `PlanOf`,
   `addAnnualActuals`, `FutureMonth`, `SummarizeAnnual`): a month is the same in every month and the
   same as in the plan of one month, the year has its exact amount, and what the rounded months leave
   out or add is at most 6 minor units for each budget; tracking-only
   rows have zero plan and never flag over; pre-start months are zero; mid-month starts (including
   day 31) prorate cleanly; and shared-category actuals are counted once.
4. Zero-based ("Plan everything") remainder completion (`planExactRest`) and AI monthly cap
   accounting (`kernelread/aibudget`: `Begin`, `End`, `settle`, `Allows`).
5. Usual spending (`averageSpent`), true-up suggestions (`SuggestTrueUps`), pace marker
   (`ProjectPaceMarker`), overage explanation (`whyover.Explain` + `TopDrivers`), cover
   formulas (`coverformula.AmountMinor` / `Weight`), and Assistant-vs-Budgets-page parity
   (including `PaidByTransfer`).
-/
import CashFlux.Budgets
import CashFlux.BudgetsTotals
import CashFlux.BudgetsClosing
import CashFlux.BudgetsWhole
import CashFlux.CurrencyConvert
import CashFlux.Allocation

namespace CashFlux.BudgetMoves

open CashFlux CashFlux.Budgets CashFlux.BudgetsTotals CashFlux.CurrencyConvert CashFlux.Allocation

/-! ### 1. Covering one budget from another (`CoverOffer`, `Cover`, `PlanCover`, `StandingCoverShares`) -/

/-- Exact half-away-from-zero conversion for non-negative minor units with positive ratio `p / q`. -/
def convNat (p q a : Nat) : Nat := roundNat (a * p) q

theorem convNat_zero (p q : Nat) (hq : 0 < q) : convNat p q 0 = 0 := by
  unfold convNat roundNat
  exact Nat.div_eq_of_lt (by omega)

/-- Input source entering `share` (`internal/kernel/budgets/offer.go:180`).
`free` is `CoverSourceFunds.Free`, `left` is `Remaining`, what the budget has left as the page says it, `weight` is its positive weight (`coverWeight`),
and `eligible` is `s.Chosen` before the `few` trim. -/
structure OfferSource where
  free : Nat
  left : Nat
  weight : Nat
  eligible : Bool
  deriving DecidableEq, Repr

/-- Select sources for `share`: when `few = true`, stop choosing once cumulative free covers
`missing`; when `few = false`, keep every eligible source with positive free room. -/
def selectSources (few : Bool) : Nat → List OfferSource → List OfferSource
  | _, [] => []
  | missing, s :: rest =>
    if s.eligible && decide (0 < s.free) && (!few || decide (0 < missing)) then
      s :: selectSources few (missing - min missing s.free) rest
    else
      selectSources few missing rest

/-- Output of `share` for a single currency (`internal/kernel/budgets/offer.go:180`). -/
structure CurrencyOffer where
  chosenCaps : List Nat
  gives : List Nat
  moves : List (List Nat)
  afters : List Nat
  total : Nat
  short : Nat
  deriving DecidableEq, Repr

/-- Exact model of `share` for one currency: selects sources, runs `Budgets.rounds` (`CoverSplit`),
and delivers `gives` to `needs` via `Budgets.deliver`. -/
def coverOfferCurrency (needs : List Nat) (sources : List OfferSource) (few : Bool) : CurrencyOffer :=
  let needTotal := needs.sum
  let chosen := selectSources few needTotal sources
  let initSources : List Budgets.Source := chosen.map fun s => ⟨max s.weight 1, s.free, 0⟩
  let splitSources := Budgets.rounds (initSources.length + 1) needTotal initSources
  let gives := splitSources.map Budgets.Source.given
  let caps := chosen.map OfferSource.free
  let afters := List.zipWith (· - ·) (chosen.map OfferSource.left) gives
  let moves := Budgets.deliver needs gives
  let total := gives.sum
  let short := needTotal - total
  ⟨caps, gives, moves, afters, total, short⟩

private theorem openCount_le_length (l : List Budgets.Source) : Budgets.openCount l ≤ l.length := by
  unfold Budgets.openCount
  exact List.countP_le_length

private theorem spread_length (r w : Nat) (l : List Budgets.Source) :
    ∀ left, (Budgets.spread r w left l).length = l.length := by
  induction l with
  | nil => intro _; rfl
  | cons s rest ih =>
    intro left
    unfold Budgets.spread
    split <;> simp [ih]

private theorem rounds_length (n : Nat) : ∀ (r : Nat) (l : List Budgets.Source),
    (Budgets.rounds n r l).length = l.length := by
  induction n with
  | zero => intro _ _ ; rfl
  | succ k ih =>
    intro r l
    unfold Budgets.rounds
    split
    · rfl
    · rw [ih, spread_length]

private theorem spread_map_cap (r w : Nat) (l : List Budgets.Source) :
    ∀ left, (Budgets.spread r w left l).map Budgets.Source.cap = l.map Budgets.Source.cap := by
  induction l with
  | nil => intro _; rfl
  | cons s rest ih =>
    intro left
    unfold Budgets.spread
    split
    · simp only [List.map_cons, Budgets.Source.give, ih]
    · simp only [List.map_cons, ih]

private theorem rounds_map_cap (n : Nat) : ∀ (r : Nat) (l : List Budgets.Source),
    (Budgets.rounds n r l).map Budgets.Source.cap = l.map Budgets.Source.cap := by
  induction n with
  | zero => intro _ _; rfl
  | succ k ih =>
    intro r l
    unfold Budgets.rounds
    split
    · rfl
    · rw [ih, spread_map_cap]

/-- **What sources give equals what destinations receive, to the cent**, and
`total + short = needs.sum`, with `short = 0` iff chosen sources have enough free room. -/
theorem coverOfferCurrency_conserves (needs : List Nat) (sources : List OfferSource) (few : Bool) :
    let out := coverOfferCurrency needs sources few
    out.total = min needs.sum out.chosenCaps.sum ∧
    (out.moves.map List.sum).sum = out.total ∧
    out.total + out.short = needs.sum ∧
    (out.short = 0 ↔ needs.sum ≤ out.chosenCaps.sum) := by
  unfold coverOfferCurrency
  dsimp only
  let chosen := selectSources few needs.sum sources
  let initSources : List Budgets.Source := chosen.map fun s => ⟨max s.weight 1, s.free, 0⟩
  have hwithin : Budgets.Within initSources := by
    intro s hs
    rw [List.mem_map] at hs
    obtain ⟨o, _, rfl⟩ := hs
    exact Nat.zero_le _
  have hopen : Budgets.openCount initSources < initSources.length + 1 :=
    Nat.lt_succ_of_le (openCount_le_length initSources)
  have hinitGiven : Budgets.given initSources = 0 := by
    unfold Budgets.given
    have hmap : initSources.map Budgets.Source.given = chosen.map (fun _ => 0) := by
      simp [initSources, List.map_map, Function.comp_def]
    rw [hmap]
    clear hmap hwithin hopen initSources
    induction chosen with
    | nil => rfl
    | cons _ rest ih => simp [ih]
  have hinitCaps : Budgets.caps initSources = (chosen.map OfferSource.free).sum := by
    unfold Budgets.caps
    simp [initSources, List.map_map, Function.comp_def]
  have htot : ((Budgets.rounds ((initSources).length + 1) needs.sum initSources).map Budgets.Source.given).sum =
      min needs.sum (chosen.map OfferSource.free).sum := by
    have hr := Budgets.rounds_given (initSources.length + 1) needs.sum initSources hwithin hopen
    rw [hinitGiven, Nat.zero_add, hinitCaps] at hr
    exact hr
  dsimp only [initSources, chosen] at htot
  have hdel := Budgets.deliver_total needs
    ((Budgets.rounds (initSources.length + 1) needs.sum initSources).map Budgets.Source.given)
  dsimp only [initSources, chosen] at hdel
  refine ⟨htot, ?_, ?_, ?_⟩
  · rw [hdel, htot]; omega
  · rw [htot]; omega
  · rw [htot]; omega

private theorem selectSources_mem (few : Bool) (s : OfferSource) (l : List OfferSource) :
    ∀ missing, s ∈ selectSources few missing l → s ∈ l := by
  induction l with
  | nil => intro _ h; simp [selectSources] at h
  | cons o rest ih =>
    intro missing h
    unfold selectSources at h
    split at h
    · rcases List.mem_cons.mp h with h | h
      · exact h ▸ List.mem_cons_self
      · exact List.mem_cons_of_mem _ (ih _ h)
    · exact List.mem_cons_of_mem _ (ih _ h)

/-- **No source ever gives more than its free room**, and what it has afterwards is what it had left less what it
gives: `gives[i] + afters[i] = left[i]`. What it holds back for bills, or to keep a limit, is still there. -/
theorem coverOfferCurrency_within_free (needs : List Nat) (sources : List OfferSource) (few : Bool)
    (hleft : ∀ s ∈ sources, s.free ≤ s.left) :
    let out := coverOfferCurrency needs sources few
    out.gives.length = out.chosenCaps.length ∧
    (∀ (i g c : Nat), out.gives[i]? = some g → out.chosenCaps[i]? = some c → g ≤ c) ∧
    List.zipWith (· + ·) out.gives out.afters = (selectSources few needs.sum sources).map OfferSource.left := by
  unfold coverOfferCurrency
  dsimp only
  let chosen := selectSources few needs.sum sources
  let initSources : List Budgets.Source := chosen.map fun s => ⟨max s.weight 1, s.free, 0⟩
  let splitSources := Budgets.rounds (initSources.length + 1) needs.sum initSources
  have hwithin0 : Budgets.Within initSources := by
    intro s hs
    rw [List.mem_map] at hs
    obtain ⟨o, _, rfl⟩ := hs
    exact Nat.zero_le _
  have hwithin : Budgets.Within splitSources :=
    Budgets.rounds_within (initSources.length + 1) needs.sum initSources hwithin0
  have hcapsEq : splitSources.map Budgets.Source.cap = chosen.map OfferSource.free := by
    rw [rounds_map_cap]
    simp [initSources, List.map_map, Function.comp_def]
  have hlen : (splitSources.map Budgets.Source.given).length = (chosen.map OfferSource.free).length := by
    rw [List.length_map, rounds_length, List.length_map, List.length_map]
  have hle : ∀ (i g c : Nat),
      (splitSources.map Budgets.Source.given)[i]? = some g →
      (chosen.map OfferSource.free)[i]? = some c → g ≤ c := by
    intro i g c hg hc
    rw [← hcapsEq] at hc
    rw [List.getElem?_map] at hg hc
    cases hs : splitSources[i]? with
    | none => simp [hs] at hg
    | some s =>
      simp only [hs, Option.map_some, Option.some.injEq] at hg hc
      subst hg hc
      exact hwithin s (List.mem_of_getElem? hs)
  have hzip : ∀ (gs cs : List Nat), gs.length = cs.length →
      (∀ (i g c : Nat), gs[i]? = some g → cs[i]? = some c → g ≤ c) →
      List.zipWith (· + ·) gs (List.zipWith (· - ·) cs gs) = cs := by
    intro gs
    induction gs with
    | nil => intro cs hl _; cases cs <;> simp at hl ⊢
    | cons g gtail ih =>
      intro cs hl hbound
      cases cs with
      | nil => simp at hl
      | cons c ctail =>
        have hgc : g ≤ c := hbound 0 g c rfl rfl
        have htail := ih ctail (by simp at hl; exact hl)
          (fun i x y hx hy => hbound (i + 1) x y (by simpa using hx) (by simpa using hy))
        simp only [List.zipWith_cons_cons, htail]
        congr 1; omega
  have hlen' : (splitSources.map Budgets.Source.given).length = (chosen.map OfferSource.left).length := by
    rw [hlen, List.length_map, List.length_map]
  have hle' : ∀ (i g c : Nat),
      (splitSources.map Budgets.Source.given)[i]? = some g →
      (chosen.map OfferSource.left)[i]? = some c → g ≤ c := by
    intro i g c hg hc
    rw [List.getElem?_map] at hc
    cases hs : chosen[i]? with
    | none => simp [hs] at hc
    | some s =>
      simp only [hs, Option.map_some, Option.some.injEq] at hc
      subst hc
      have hfree : g ≤ s.free := hle i g s.free hg (by simp [List.getElem?_map, hs])
      exact Nat.le_trans hfree (hleft s (selectSources_mem few s sources _ (List.mem_of_getElem? hs)))
  exact ⟨hlen, hle, hzip _ _ hlen' hle'⟩

/-- **No destination ever receives more than it is missing.** -/
theorem coverOfferCurrency_within_need (needs : List Nat) (sources : List OfferSource) (few : Bool) :
    let out := coverOfferCurrency needs sources few
    ∀ p ∈ out.moves.zip needs, p.1.sum ≤ p.2 := by
  unfold coverOfferCurrency
  dsimp only
  exact Budgets.deliver_within needs _

/-- Result of summing per-currency offer totals via `sumOwn` (`internal/kernel/budgets/offer.go:287`). -/
structure MultiOfferTotal where
  sameCurrency : Bool
  amount : Nat
  missing : Bool
  deriving DecidableEq, Repr

/-- One currency bucket entering `addUp` / `sumOwn`: currency id, amount in that currency,
conversion ratio `p / q` to base currency, and whether its rate is missing. -/
structure CurrencyBucket where
  curId : Nat
  amount : Nat
  p : Nat
  q : Nat
  noRate : Bool
  deriving DecidableEq, Repr

/-- Exact model of `picture.sumOwn` (`internal/kernel/budgets/offer.go:287`):
adds in the shared currency when all buckets share one (no FX conversion needed);
otherwise converts each rated bucket to base and records `missing = true` if any lacks a rate. -/
def sumOwnModel (buckets : List CurrencyBucket) : MultiOfferTotal :=
  match buckets with
  | [] => ⟨false, 0, false⟩
  | first :: rest =>
    if rest.all (fun b => b.curId == first.curId) then
      ⟨true, first.amount + (rest.map CurrencyBucket.amount).sum, false⟩
    else
      let rated := buckets.filter (fun b => !b.noRate)
      let sumBase := (rated.map fun b => convNat b.p b.q b.amount).sum
      let anyMiss := buckets.any CurrencyBucket.noRate
      ⟨false, sumBase, anyMiss⟩

/-- **When needs span multiple currencies and one lacks an exchange rate, `sumOwn` never hides
the missing rate.** -/
theorem sumOwnModel_missing_never_hidden (first other : CurrencyBucket) (rest : List CurrencyBucket)
    (hdiff : other ∈ rest ∧ other.curId ≠ first.curId)
    (hmiss : ∃ b ∈ first :: rest, b.noRate = true) :
    (sumOwnModel (first :: rest)).missing = true := by
  unfold sumOwnModel
  have hnotAll : rest.all (fun b => b.curId == first.curId) = false := by
    cases ha : rest.all (fun b => b.curId == first.curId)
    · rfl
    · rw [List.all_eq_true] at ha
      have h1 := ha other hdiff.1
      simp only [beq_iff_eq] at h1
      exact absurd h1 hdiff.2
  simp only [hnotAll, Bool.false_eq_true, ↓reduceIte, List.any_eq_true]
  exact hmiss

/-- Saving a cover move debits sources by `gives`, credits destinations by `receives`,
and undoing reverses both legs. -/
def applyCoverLimits (srcLimits dstLimits : List Int) (gives receives : List Nat) :
    List Int × List Int :=
  (List.zipWith (fun (l : Int) (g : Nat) => l - (g : Int)) srcLimits gives,
   List.zipWith (fun (l : Int) (r : Nat) => l + (r : Int)) dstLimits receives)

def undoCoverLimits (srcAfter dstAfter : List Int) (gives receives : List Nat) :
    List Int × List Int :=
  (List.zipWith (fun (l : Int) (g : Nat) => l + (g : Int)) srcAfter gives,
   List.zipWith (fun (l : Int) (r : Nat) => l - (r : Int)) dstAfter receives)

private theorem zipWith_sub_sum (ls : List Int) (gs : List Nat) (h : ls.length = gs.length) :
    (List.zipWith (fun (l : Int) (g : Nat) => l - (g : Int)) ls gs).sum = ls.sum - (gs.sum : Int) := by
  induction ls generalizing gs with
  | nil => cases gs <;> simp at h ⊢
  | cons l lt ih =>
    cases gs with
    | nil => simp at h
    | cons g gt =>
      simp only [List.length_cons] at h
      simp only [List.zipWith_cons_cons, List.sum_cons, ih gt (by omega)]
      omega

private theorem zipWith_add_sum (ls : List Int) (rs : List Nat) (h : ls.length = rs.length) :
    (List.zipWith (fun (l : Int) (r : Nat) => l + (r : Int)) ls rs).sum = ls.sum + (rs.sum : Int) := by
  induction ls generalizing rs with
  | nil => cases rs <;> simp at h ⊢
  | cons l lt ih =>
    cases rs with
    | nil => simp at h
    | cons r rt =>
      simp only [List.length_cons] at h
      simp only [List.zipWith_cons_cons, List.sum_cons, ih rt (by omega)]
      omega

private theorem zipWith_sub_add_cancel (ls : List Int) (gs : List Nat) (h : ls.length = gs.length) :
    List.zipWith (fun (l : Int) (g : Nat) => l + (g : Int))
      (List.zipWith (fun (l : Int) (g : Nat) => l - (g : Int)) ls gs) gs = ls := by
  induction ls generalizing gs with
  | nil => cases gs <;> simp at h ⊢
  | cons l lt ih =>
    cases gs with
    | nil => simp at h
    | cons g gt =>
      simp only [List.length_cons] at h
      simp only [List.zipWith_cons_cons, ih gt (by omega)]
      congr 1; omega

private theorem zipWith_add_sub_cancel (ls : List Int) (rs : List Nat) (h : ls.length = rs.length) :
    List.zipWith (fun (l : Int) (r : Nat) => l - (r : Int))
      (List.zipWith (fun (l : Int) (r : Nat) => l + (r : Int)) ls rs) rs = ls := by
  induction ls generalizing rs with
  | nil => cases rs <;> simp at h ⊢
  | cons l lt ih =>
    cases rs with
    | nil => simp at h
    | cons r rt =>
      simp only [List.length_cons] at h
      simp only [List.zipWith_cons_cons, ih rt (by omega)]
      congr 1; omega

/-- **Saving a cover conserves total limits to the cent, and undoing restores every source and
destination limit exactly.** -/
theorem applyCover_conserves_and_undo_exact
    (srcLimits dstLimits : List Int) (gives receives : List Nat)
    (hs : srcLimits.length = gives.length)
    (hd : dstLimits.length = receives.length)
    (hbal : gives.sum = receives.sum) :
    let (srcAfter, dstAfter) := applyCoverLimits srcLimits dstLimits gives receives
    srcAfter.sum + dstAfter.sum = srcLimits.sum + dstLimits.sum ∧
    undoCoverLimits srcAfter dstAfter gives receives = (srcLimits, dstLimits) := by
  unfold applyCoverLimits undoCoverLimits
  dsimp only
  rw [zipWith_sub_sum srcLimits gives hs, zipWith_add_sum dstLimits receives hd]
  rw [zipWith_sub_add_cancel srcLimits gives hs, zipWith_add_sub_cancel dstLimits receives hd]
  exact ⟨by omega, rfl⟩

/-- Exact model of `StandingCoverShares` (`internal/budgeting/standingcover.go:21`):
returns `some shares` summing to `amount` when sources cover `amount`, or `none` when short. -/
def standingCoverModel (amount : Nat) (capsWeights : List (Nat × Nat)) : Option (List Nat) :=
  if amount = 0 then some (capsWeights.map fun _ => 0)
  else
    let init : List Budgets.Source := capsWeights.map fun cw => ⟨max cw.2 1, cw.1, 0⟩
    let split := Budgets.rounds (init.length + 1) amount init
    let gives := split.map Budgets.Source.given
    if gives.sum < amount then none else some gives

/-- **A standing cover either delivers the exact requested amount with every source within its
free room, or refuses when sources fall short.** -/
theorem standingCoverModel_spec (amount : Nat) (capsWeights : List (Nat × Nat)) :
    (∀ gives, standingCoverModel amount capsWeights = some gives →
      gives.sum = amount ∧
      gives.length = capsWeights.length ∧
      (∀ (i g : Nat) (cw : Nat × Nat), gives[i]? = some g → capsWeights[i]? = some cw → g ≤ cw.1)) ∧
    (standingCoverModel amount capsWeights = none ↔ (capsWeights.map Prod.fst).sum < amount) := by
  unfold standingCoverModel
  by_cases hz : amount = 0
  · subst hz
    simp only [↓reduceIte]
    constructor
    · intro gives hg
      cases hg
      refine ⟨?_, by simp, ?_⟩
      · induction capsWeights with
        | nil => rfl
        | cons _ rest ih => simp [ih]
      · intro i g cw hg' _
        rw [List.getElem?_map] at hg'
        cases h : capsWeights[i]? with
        | none => simp [h] at hg'
        | some _ => simp [h] at hg'; subst hg'; exact Nat.zero_le _
    · constructor <;> intro h <;> first | contradiction | omega
  · rw [ite_eq_right hz]
    dsimp only
    let init : List Budgets.Source := capsWeights.map fun cw => ⟨max cw.2 1, cw.1, 0⟩
    have hwithin0 : Budgets.Within init := by
      intro s hs
      rw [List.mem_map] at hs
      obtain ⟨_, _, rfl⟩ := hs
      exact Nat.zero_le _
    have hwithin : Budgets.Within (Budgets.rounds (init.length + 1) amount init) :=
      Budgets.rounds_within _ _ _ hwithin0
    have hopen : Budgets.openCount init < init.length + 1 :=
      Nat.lt_succ_of_le (openCount_le_length init)
    have hinitGiven : Budgets.given init = 0 := by
      unfold Budgets.given
      have hmap : init.map Budgets.Source.given = capsWeights.map (fun _ => 0) := by
        simp [init, List.map_map, Function.comp_def]
      rw [hmap]
      clear hmap hwithin0 hwithin hopen init
      induction capsWeights with
      | nil => rfl
      | cons _ rest ih => simp [ih]
    have hinitCaps : Budgets.caps init = (capsWeights.map Prod.fst).sum := by
      unfold Budgets.caps
      simp [init, List.map_map, Function.comp_def]
    have htot : ((Budgets.rounds ((capsWeights.map fun cw => (⟨max cw.2 1, cw.1, 0⟩ : Budgets.Source)).length + 1)
        amount (capsWeights.map fun cw => (⟨max cw.2 1, cw.1, 0⟩ : Budgets.Source))).map Budgets.Source.given).sum =
        min amount (capsWeights.map Prod.fst).sum := by
      have hr := Budgets.rounds_given (init.length + 1) amount init hwithin0 hopen
      rw [hinitGiven, Nat.zero_add, hinitCaps] at hr
      exact hr
    have hcapsEq : (Budgets.rounds ((capsWeights.map fun cw => (⟨max cw.2 1, cw.1, 0⟩ : Budgets.Source)).length + 1)
        amount (capsWeights.map fun cw => (⟨max cw.2 1, cw.1, 0⟩ : Budgets.Source))).map Budgets.Source.cap =
        capsWeights.map Prod.fst := by
      change (Budgets.rounds (init.length + 1) amount init).map Budgets.Source.cap = capsWeights.map Prod.fst
      rw [rounds_map_cap]
      simp [init, List.map_map, Function.comp_def]
    constructor
    · intro gives hg
      split at hg
      · contradiction
      · cases hg
        rename_i hge
        refine ⟨by rw [htot] at hge ⊢; omega, by rw [List.length_map, rounds_length, List.length_map], ?_⟩
        intro i g cw hg' hcw
        have hcap : ((Budgets.rounds ((capsWeights.map fun cw => (⟨max cw.2 1, cw.1, 0⟩ : Budgets.Source)).length + 1)
            amount (capsWeights.map fun cw => (⟨max cw.2 1, cw.1, 0⟩ : Budgets.Source))).map Budgets.Source.cap)[i]? = some cw.1 := by
          rw [hcapsEq, List.getElem?_map, hcw]; rfl
        rw [List.getElem?_map] at hg' hcap
        cases hs : (Budgets.rounds ((capsWeights.map fun cw => (⟨max cw.2 1, cw.1, 0⟩ : Budgets.Source)).length + 1)
            amount (capsWeights.map fun cw => (⟨max cw.2 1, cw.1, 0⟩ : Budgets.Source)))[i]? with
        | none => rw [hs] at hg'; simp at hg'
        | some s =>
          rw [hs] at hg' hcap
          simp only [Option.map_some, Option.some.injEq] at hg' hcap
          subst hg'
          rw [← hcap]
          exact hwithin s (List.mem_of_getElem? hs)
    · split
      · rename_i hlt
        rw [htot] at hlt
        exact ⟨fun _ => by omega, fun _ => rfl⟩
      · rename_i hge
        rw [htot] at hge
        exact ⟨fun h => by contradiction, fun hlt => by omega⟩

/-! ### 2. Moving, spreading, and raising (`AdjustAll`, `SpreadSavings`, `Raise`, `Release`, `within`, `FlexPlan`) -/

/-- Maximum single user-entered minor-unit amount (`money.MaxMinor = 10^14`). -/
def maxMinor : Int := 100000000000000

/-- Minimum and maximum accepted percentage in hundredths (`-90%` .. `+500%`). -/
def adjustMinH : Int := -9000
def adjustMaxH : Int := 50000

/-- One budget entering `AdjustAllPreviewBPS` (`internal/budgeting/adjustall.go:325`). -/
structure AdjustBudget where
  period : Nat
  currency : Nat
  base : Int
  overlay : Int
  overlayKnown : Bool
  trackingOnly : Bool
  deriving DecidableEq, Repr

/-- Evaluated change line for one budget in `AdjustAll`. -/
structure AdjustLineOut where
  period : Nat
  currency : Nat
  before : Int
  after : Int
  deriving DecidableEq, Repr

/-- Filter and compute every line of `AdjustAllPreviewBPS` (`forGood = true` is `AdjustEveryPeriod`). -/
def adjustLines (h : Int) (forGood : Bool) : List AdjustBudget → List AdjustLineOut
  | [] => []
  | b :: rest =>
    if b.trackingOnly || !b.overlayKnown then
      adjustLines h forGood rest
    else
      let before := if forGood then b.base else b.base + b.overlay
      if before ≤ 0 then
        adjustLines h forGood rest
      else
        let after := Budgets.adjusted before h
        if forGood && decide (after + b.overlay < 1) then
          adjustLines h forGood rest
        else
          ⟨b.period, b.currency, before, after⟩ :: adjustLines h forGood rest

/-- Full `AdjustAll` / `AdjustPreview` decision: returns `none` when refused (bad percent,
no surviving lines, or any `after > maxMinor`), otherwise `(lines, optionalCombinedTotals)`. -/
def adjustAllModel (h : Int) (forGood : Bool) (budgets : List AdjustBudget) :
    Option (List AdjustLineOut × Option (Int × Int)) :=
  if h = 0 ∨ h < adjustMinH ∨ adjustMaxH < h then none
  else
    let lines := adjustLines h forGood budgets
    if lines.isEmpty || lines.any (fun l => decide (maxMinor < l.after)) then none
    else
      let prev := BudgetsClosing.previewTotals
        (lines.map fun l => ⟨l.period, l.currency, l.before, l.after⟩)
      some (lines, prev)

/-- **Percentage `0`, `< -90%`, or `> +500%` is always refused by `AdjustAll`.** -/
theorem adjustAllModel_refuses_bad_pct (h : Int) (forGood : Bool) (budgets : List AdjustBudget)
    (hbad : h = 0 ∨ h < adjustMinH ∨ adjustMaxH < h) :
    adjustAllModel h forGood budgets = none := by
  unfold adjustAllModel
  rw [ite_eq_left hbad]

/-- **Every surviving `AdjustAll` line stays positive, within `maxMinor`, and (when permanent)
keeps `after + overlay ≥ 1`; whenever combined totals are shown, `totAfter - totBefore` equals
the exact sum of per-budget deltas.** -/
theorem adjustAllModel_invariants (h : Int) (forGood : Bool) (budgets : List AdjustBudget)
    (lines : List AdjustLineOut) (tot : Option (Int × Int))
    (hok : adjustAllModel h forGood budgets = some (lines, tot)) :
    (∀ l ∈ lines, 1 ≤ l.after ∧ l.after ≤ maxMinor) ∧
    (∀ tb ta, tot = some (tb, ta) →
      ta - tb = (lines.map fun l => l.after - l.before).sum) := by
  have hpos : ∀ bs : List AdjustBudget, ∀ l ∈ adjustLines h forGood bs, 1 ≤ l.after := by
    intro bs
    induction bs with
    | nil => intro _ hm; simp [adjustLines] at hm
    | cons b rest ih =>
      intro l hm
      unfold adjustLines at hm
      by_cases hskip1 : (b.trackingOnly || !b.overlayKnown) = true
      · rw [ite_eq_left hskip1] at hm; exact ih l hm
      · rw [ite_eq_right hskip1] at hm
        by_cases hskip2 : (if forGood then b.base else b.base + b.overlay) ≤ 0
        · rw [ite_eq_left hskip2] at hm; exact ih l hm
        · rw [ite_eq_right hskip2] at hm
          by_cases hskip3 : (forGood && decide (Budgets.adjusted (if forGood then b.base else b.base + b.overlay) h + b.overlay < 1)) = true
          · rw [ite_eq_left hskip3] at hm; exact ih l hm
          · rw [ite_eq_right hskip3] at hm
            rcases List.mem_cons.mp hm with rfl | htail
            · have := Budgets.adjusted_positive (if forGood then b.base else b.base + b.overlay) h
              simp only; omega
            · exact ih l htail
  unfold adjustAllModel at hok
  split at hok
  · contradiction
  · dsimp only at hok
    split at hok
    · contradiction
    · rename_i hnotbad
      cases hok
      have hnoMax : (adjustLines h forGood budgets).any (fun l => decide (maxMinor < l.after)) = false := by
        cases ha : (adjustLines h forGood budgets).any (fun l => decide (maxMinor < l.after))
        · rfl
        · simp [ha] at hnotbad
      constructor
      · intro l hl
        refine ⟨hpos budgets l hl, ?_⟩
        by_cases hle : l.after ≤ maxMinor
        · exact hle
        · have hlt : maxMinor < l.after := by omega
          have hany : (adjustLines h forGood budgets).any (fun x => decide (maxMinor < x.after)) = true :=
            List.any_eq_true.mpr ⟨l, hl, decide_eq_true hlt⟩
          rw [hnoMax] at hany; cases hany
      · intro tb ta htot
        have hc := BudgetsClosing.previewTotals_conserves_deltas
          ((adjustLines h forGood budgets).map fun l => ⟨l.period, l.currency, l.before, l.after⟩)
          tb ta htot
        simpa [List.map_map, Function.comp_def] using hc

/-- Exact model of `calendar.spread` (`internal/kernel/budgets/savings.go:215`):
splits `amount` evenly across active accounts using `money.Allocate`, converts each share to
the account's currency using exact floor (`convFloorNat`) so the added value never exceeds
what was asked, leaves out accounts whose share would be 0 (notifying the user and redistributing
among remaining accounts), and refuses when no account receives a positive share. -/
def convFloorNat (p q a : Nat) : Nat := (a * p) / q

/-- **Floor-converting a base share `a` at `fromBase = q / p` never produces an amount worth
more than `a`**, either in exact rational value (`out * p ≤ a * q`) or when rounded back to
base (`convNat p q out ≤ a`). -/
theorem convFloorNat_never_exceeds (p q a : Nat) (_hp : 0 < p) (hq : 0 < q) :
    convFloorNat q p a * p ≤ a * q ∧ convNat p q (convFloorNat q p a) ≤ a := by
  have hexact : convFloorNat q p a * p ≤ a * q := by
    unfold convFloorNat
    rw [Nat.mul_comm]
    exact Nat.mul_div_le (a * q) p
  refine ⟨hexact, ?_⟩
  unfold convNat
  rw [Nat.mul_comm a q] at hexact
  exact Budgets.roundNat_le (convFloorNat q p a * p) q a hq hexact

def spreadShares (amount n : Nat) : List Nat :=
  if n = 0 then [] else Allocation.allocate amount (List.replicate n 1)

/-- Convert each `(index, baseShare, toBaseP, toBaseQ)` using `convFloorNat q p baseShare`.
Returns `(kept, droppedCount)`. -/
def spreadFXPass (amount : Nat) (accts : List (Nat × Nat × Nat)) :
    List (Nat × Nat × Nat × Nat) × Nat :=
  let shares := spreadShares amount accts.length
  let paired := accts.zip shares
  let rec go : List ((Nat × Nat × Nat) × Nat) → List (Nat × Nat × Nat × Nat) × Nat
    | [] => ([], 0)
    | ((idx, p, q), s) :: rest =>
      let (kept, dropped) := go rest
      let own := convFloorNat q p s
      if own = 0 then (kept, dropped + 1)
      else ((idx, p, q, own) :: kept, dropped)
  go paired

/-- Iterate `spreadFXPass` until every kept account receives a positive share (or none remain). -/
def spreadFXLoop (amount : Nat) : Nat → List (Nat × Nat × Nat) → Nat → Option (List (Nat × Nat × Nat × Nat) × Nat)
  | 0, _, _ => none
  | fuel + 1, accts, droppedSoFar =>
    if accts.isEmpty then none
    else
      let (kept, droppedNow) := spreadFXPass amount accts
      if droppedNow = 0 then some (kept, droppedSoFar)
      else spreadFXLoop amount fuel (kept.map fun x => (x.1, x.2.1, x.2.2.1)) (droppedSoFar + droppedNow)

/-- Full multi-currency `SpreadSavings` model: given `amount` in base currency and per-account
`toBase` ratios `(p_i, q_i)`, returns `none` when refused (`ProblemTooSmall`) or
`some (addedPerAccount, droppedCount)`. -/
def spreadFXModel (amount : Nat) (ratios : List (Nat × Nat)) : Option (List Nat × Nat) :=
  let indexed := (List.range ratios.length).zip ratios |>.map fun (i, (p, q)) => (i, p, q)
  match spreadFXLoop amount (ratios.length + 1) indexed 0 with
  | none => none
  | some (kept, dropped) =>
    let adds := (List.range ratios.length).map fun i =>
      match kept.find? (fun x => x.1 == i) with
      | some (_, _, _, own) => own
      | none => 0
    some (adds, dropped)

private theorem spreadFXPass_base_sum_le (amount : Nat) (accts : List (Nat × Nat × Nat))
    (hpos : ∀ a ∈ accts, 0 < a.2.1 ∧ 0 < a.2.2) :
    let kept := (spreadFXPass amount accts).1
    (kept.map fun x => convNat x.2.1 x.2.2.1 x.2.2.2).sum ≤ amount ∧
    ∀ x ∈ kept, 0 < x.2.2.2 := by
  unfold spreadFXPass
  dsimp only
  have hsumLe : (spreadShares amount accts.length).sum ≤ amount := by
    unfold spreadShares
    split
    · simp
    · rename_i hne
      have hlenPos : 0 < (List.replicate accts.length 1).sum := by
        have : (List.replicate accts.length 1).sum = accts.length := by
          clear hpos hne
          induction accts.length with
          | zero => rfl
          | succ k ih => simp [List.replicate_succ, ih]; omega
        omega
      rw [Allocation.allocate_total amount (List.replicate accts.length 1) hlenPos]
      exact Nat.le_refl _
  have hgo : ∀ (pairs : List ((Nat × Nat × Nat) × Nat)),
      (∀ pr ∈ pairs, 0 < pr.1.2.1 ∧ 0 < pr.1.2.2) →
      let kept := (spreadFXPass.go pairs).1
      (kept.map fun x => convNat x.2.1 x.2.2.1 x.2.2.2).sum ≤ (pairs.map Prod.snd).sum ∧
      ∀ x ∈ kept, 0 < x.2.2.2 := by
    intro pairs
    induction pairs with
    | nil => intro _; simp [spreadFXPass.go]
    | cons pr rest ih =>
      rcases pr with ⟨⟨idx, p, q⟩, s⟩
      intro hp
      obtain ⟨hprP, hprQ⟩ := hp ((idx, p, q), s) List.mem_cons_self
      obtain ⟨ihSum, ihPos⟩ := ih (fun x hx => hp x (List.mem_cons_of_mem _ hx))
      simp only [spreadFXPass.go]
      by_cases hz : convFloorNat q p s = 0
      · simp only [hz, ↓reduceIte, List.map_cons, List.sum_cons]
        exact ⟨Nat.le_trans ihSum (Nat.le_add_left _ _), ihPos⟩
      · simp only [hz, ↓reduceIte, List.map_cons, List.sum_cons]
        have hle := (convFloorNat_never_exceeds p q s hprP hprQ).2
        refine ⟨by omega, ?_⟩
        intro x hx
        rcases List.mem_cons.mp hx with rfl | htail
        · simp only; omega
        · exact ihPos x htail
  have hpairPos : ∀ pr ∈ accts.zip (spreadShares amount accts.length), 0 < pr.1.2.1 ∧ 0 < pr.1.2.2 := by
    intro pr hpr
    exact hpos pr.1 (List.of_mem_zip hpr).1
  have hzipSndLe : ((accts.zip (spreadShares amount accts.length)).map Prod.snd).sum ≤
      (spreadShares amount accts.length).sum := by
    have hsub : ∀ (xs : List (Nat × Nat × Nat)) (ys : List Nat),
        ((xs.zip ys).map Prod.snd).sum ≤ ys.sum := by
      intro xs
      induction xs with
      | nil => intro ys; simp
      | cons _ xt ixs =>
        intro ys
        cases ys with
        | nil => simp
        | cons y yt =>
          simp only [List.zip_cons_cons, List.map_cons, List.sum_cons]
          have := ixs yt
          omega
    exact hsub accts _
  obtain ⟨hs1, hs2⟩ := hgo _ hpairPos
  exact ⟨Nat.le_trans hs1 (Nat.le_trans hzipSndLe hsumLe), hs2⟩

/-- **Multi-currency `SpreadSavings` never adds more base-currency value than was asked**,
and every account that is written receives a strictly positive share in its own currency. -/
theorem spreadFXLoop_never_exceeds (amount : Nat) :
    ∀ (fuel : Nat) (accts : List (Nat × Nat × Nat)) (d0 : Nat)
      (kept : List (Nat × Nat × Nat × Nat)) (d : Nat),
      (∀ a ∈ accts, 0 < a.2.1 ∧ 0 < a.2.2) →
      spreadFXLoop amount fuel accts d0 = some (kept, d) →
      (kept.map fun x => convNat x.2.1 x.2.2.1 x.2.2.2).sum ≤ amount ∧
      ∀ x ∈ kept, 0 < x.2.2.2 := by
  intro fuel
  induction fuel with
  | zero => intro _ _ _ _ _ h; simp [spreadFXLoop] at h
  | succ k ih =>
    intro accts d0 kept d hpos hloop
    unfold spreadFXLoop at hloop
    split at hloop
    · contradiction
    · dsimp only at hloop
      split at hloop
      · cases hloop
        exact spreadFXPass_base_sum_le amount accts hpos
      · have hkeptPos : ∀ a ∈ (spreadFXPass amount accts).1.map (fun x => (x.1, x.2.1, x.2.2.1)),
            0 < a.2.1 ∧ 0 < a.2.2 := by
          intro a ha
          rw [List.mem_map] at ha
          obtain ⟨x, hx, rfl⟩ := ha
          have hmem : ∀ (pairs : List ((Nat × Nat × Nat) × Nat)) (y : Nat × Nat × Nat × Nat),
              y ∈ (spreadFXPass.go pairs).1 → ∃ s, ((y.1, y.2.1, y.2.2.1), s) ∈ pairs := by
            intro pairs
            induction pairs with
            | nil => intro y hy; simp [spreadFXPass.go] at hy
            | cons pr rest ihp =>
              rcases pr with ⟨⟨idx, p, q⟩, s⟩
              intro y hy
              simp only [spreadFXPass.go] at hy
              split at hy
              · obtain ⟨s', hs'⟩ := ihp y hy
                exact ⟨s', List.mem_cons_of_mem _ hs'⟩
              · rcases List.mem_cons.mp hy with rfl | htail
                · exact ⟨s, List.mem_cons_self⟩
                · obtain ⟨s', hs'⟩ := ihp y htail
                  exact ⟨s', List.mem_cons_of_mem _ hs'⟩
          obtain ⟨s, hs⟩ := hmem _ x hx
          exact hpos (x.1, x.2.1, x.2.2.1) (List.of_mem_zip hs).1
        exact ih _ _ kept d hkeptPos hloop

def spreadApplyBase (amount : Nat) (priors : List Nat) : List Nat :=
  List.zipWith (· + ·) priors (spreadShares amount priors.length)

def spreadUndoBase (amount : Nat) (afters : List Nat) : List Nat :=
  List.zipWith (· - ·) afters (spreadShares amount afters.length)

private theorem replicate_one_sum (n : Nat) : (List.replicate n 1).sum = n := by
  induction n with
  | zero => rfl
  | succ k ih => simp [List.replicate_succ, ih]; omega

private theorem award_len_bm (l : List Allocation.Part) : (Allocation.award l).length = l.length := by
  induction l with
  | nil => rfl
  | cons _ rest ih => unfold Allocation.award; split <;> simp [ih]

private theorem awards_len_bm (k : Nat) (l : List Allocation.Part) :
    (Allocation.awards k l).length = l.length := by
  induction k generalizing l with
  | zero => rfl
  | succ m ih => simp [Allocation.awards, ih, award_len_bm]

theorem spreadShares_length (amount n : Nat) : (spreadShares amount n).length = n := by
  unfold spreadShares
  by_cases hn : n = 0
  · subst hn; simp
  · rw [ite_eq_right hn]
    unfold Allocation.allocate
    rw [List.length_map, awards_len_bm]
    simp [Allocation.floors]

/-- **Spreading savings in base currency conserves every cent, stays within 1 cent of `amount / n`
per account, and undoing restores every account's prior monthly savings exactly.** -/
theorem spreadSavings_base_conserves (amount : Nat) (priors : List Nat) (hne : 0 < priors.length) :
    let shares := spreadShares amount priors.length
    let afters := spreadApplyBase amount priors
    shares.sum = amount ∧
    (∀ (i s : Nat), shares[i]? = some s → s = amount / priors.length ∨ s = amount / priors.length + 1) ∧
    afters.sum = priors.sum + amount ∧
    spreadUndoBase amount afters = priors := by
  have hne0 : priors.length ≠ 0 := by omega
  have hsumW : (List.replicate priors.length 1).sum = priors.length := replicate_one_sum priors.length
  have hsharesSum : (spreadShares amount priors.length).sum = amount := by
    unfold spreadShares
    rw [ite_eq_right hne0]
    exact Allocation.allocate_total amount (List.replicate priors.length 1) (by omega)
  have hlen : (spreadShares amount priors.length).length = priors.length :=
    spreadShares_length amount priors.length
  have hfair : ∀ (i s : Nat), (spreadShares amount priors.length)[i]? = some s →
      s = amount / priors.length ∨ s = amount / priors.length + 1 := by
    intro i s hs
    unfold spreadShares at hs
    rw [ite_eq_right hne0] at hs
    have hi : i < priors.length := by
      have := (List.getElem?_eq_some_iff.mp hs).1
      rw [show (Allocation.allocate amount (List.replicate priors.length 1)).length = priors.length by
        unfold Allocation.allocate; rw [List.length_map, awards_len_bm]; simp [Allocation.floors]] at this
      exact this
    have hrep : (List.replicate priors.length 1)[i]? = some 1 := by
      rw [List.getElem?_eq_getElem (by simp [hi])]; simp
    obtain ⟨p, hp, hcase, _⟩ := Allocation.allocate_fair amount (List.replicate priors.length 1) i 1 hrep
    rw [hs] at hp; cases hp
    rw [hsumW, Nat.mul_one] at hcase
    exact hcase
  have hzipSum : ∀ (a b : List Nat), a.length = b.length →
      (List.zipWith (· + ·) a b).sum = a.sum + b.sum := by
    intro a
    induction a with
    | nil => intro b hl; cases b <;> simp at hl ⊢
    | cons x xs ih =>
      intro b hl
      cases b with
      | nil => simp at hl
      | cons y ys =>
        simp only [List.length_cons] at hl
        simp only [List.zipWith_cons_cons, List.sum_cons, ih ys (by omega)]
        omega
  have hzipCancel : ∀ (a b : List Nat), a.length = b.length →
      List.zipWith (· - ·) (List.zipWith (· + ·) a b) b = a := by
    intro a
    induction a with
    | nil => intro b hl; cases b <;> simp at hl ⊢
    | cons x xs ih =>
      intro b hl
      cases b with
      | nil => simp at hl
      | cons y ys =>
        simp only [List.length_cons] at hl
        simp only [List.zipWith_cons_cons, ih ys (by omega)]
        congr 1; omega
  have haLen : (spreadApplyBase amount priors).length = priors.length := by
    unfold spreadApplyBase
    rw [List.length_zipWith, hlen, Nat.min_self]
  refine ⟨hsharesSum, hfair, ?_, ?_⟩
  · unfold spreadApplyBase
    rw [hzipSum priors _ hlen.symm, hsharesSum]
  · unfold spreadUndoBase
    rw [haLen]
    exact hzipCancel priors _ hlen.symm

/-- Exact model of `raisedThisPeriod` and `raisedForGood` (`internal/kernel/budgets/amounts.go:186-225`).
Returns `none` when refused (`by ≤ 0`, `by > maxMinor`, or resulting base/boost/topup/effective > `maxMinor`). -/
def raiseModel (base boost topup byAmt : Int) (forGood : Bool) : Option (Int × Int × Int) :=
  if byAmt ≤ 0 ∨ maxMinor < byAmt then none
  else if !forGood then
    let boost' := boost + byAmt
    let topup' := topup + byAmt
    let eff := base + boost'
    if maxMinor < boost' ∨ boost' < -maxMinor ∨
       maxMinor < topup' ∨ topup' < -maxMinor ∨
       maxMinor < eff ∨ eff < -maxMinor then none
    else some (base, boost', topup')
  else
    let base' := base + byAmt
    if maxMinor < base' ∨ base' < -maxMinor then none
    else if 0 < boost ∧ (maxMinor < base' + boost ∨ base' + boost < -maxMinor) then none
    else some (base', boost, topup)

/-- **A valid `Raise` increases the effective limit by exact `byAmt`, keeps all stored values
within `±maxMinor`, and subtracting `byAmt` restores the prior state exactly.** -/
theorem raiseModel_exact (base boost topup byAmt : Int) (forGood : Bool)
    (b' bo' t' : Int) (h : raiseModel base boost topup byAmt forGood = some (b', bo', t')) :
    0 < byAmt ∧
    (b' + bo') - (base + boost) = byAmt ∧
    (if forGood then (b' - byAmt, bo', t') else (b', bo' - byAmt, t' - byAmt)) = (base, boost, topup) := by
  unfold raiseModel at h
  split at h
  · contradiction
  · rename_i hok
    cases forGood
    · simp only [Bool.not_false, ↓reduceIte] at h ⊢
      split at h
      · contradiction
      · cases h
        simp only [Bool.false_eq_true, ↓reduceIte]
        exact ⟨by omega, by omega, by simp only [Prod.mk.injEq]; exact ⟨trivial, by omega, by omega⟩⟩
    · simp only [Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h ⊢
      split at h
      · contradiction
      · split at h
        · contradiction
        · cases h; exact ⟨by omega, by omega, Prod.ext (by omega) (Prod.ext rfl rfl)⟩

/-- Exact model of `service.Release` (`internal/kernel/budgets/amounts.go:242`):
refuses saving, tracking-only, ended periods, or non-positive `left = remaining - paidByTransfer`;
otherwise adjusts period boost by `-left`. -/
def releaseModel (limit spent : Int) (paidByTransfer : Nat) (isSaving trackingOnly ended : Bool) :
    Option Int :=
  let left := limit - spent - (paidByTransfer : Int)
  if isSaving || trackingOnly || ended || decide (left ≤ 0) then none
  else some (limit - left)

/-- **A valid `Release` lowers the budget's truly-left amount to exact `0`** (never negative). -/
theorem releaseModel_leaves_zero (limit spent : Int) (pbt : Nat) (isSav trk ended : Bool)
    (newLimit : Int) (h : releaseModel limit spent pbt isSav trk ended = some newLimit) :
    newLimit - spent - (pbt : Int) = 0 ∧ newLimit < limit := by
  unfold releaseModel at h
  dsimp only at h
  split at h
  · contradiction
  · rename_i hok
    cases h
    have hpos : ¬(limit - spent - (pbt : Int) ≤ 0) := by
      intro hle
      have : (isSav || trk || ended || decide (limit - spent - (pbt : Int) ≤ 0)) = true := by
        simp [decide_eq_true hle]
      exact hok this
    omega

/-- Periods per year (`internal/budgeting/normalization.go:95`).
0=monthly(12), 1=weekly(52), 2=biweekly(26), 3=semimonthly(24), 4=quarterly(4), 5=yearly(1). -/
def periodsPerYear (periodCode : Nat) : Nat :=
  match periodCode with
  | 0 => 12
  | 1 => 52
  | 2 => 26
  | 3 => 24
  | 4 => 4
  | _ => 1

theorem periodsPerYear_pos (code : Nat) : 0 < periodsPerYear code := by
  unfold periodsPerYear; split <;> decide

/-- `budgeting.PlanOf`: what an amount of `base` allows for `parts` of `monthParts` of a month, in the currency of the
ratio `p / q`, rounded once. A whole month has all `monthParts`, and a year twelve times as many. -/
def planOf (base periodCode parts p q : Nat) : Nat :=
  roundNat (base * periodsPerYear periodCode * parts * p) (12 * BudgetsWhole.monthParts * q)

/-- A common factor changes no rounding. -/
private theorem roundNat_scale (n d k : Nat) (hk : 0 < k) : roundNat (n * k) (d * k) = roundNat n d := by
  unfold roundNat
  have h1 : 2 * (n * k) + d * k = (2 * n + d) * k := by rw [Nat.add_mul, Nat.mul_assoc]
  have h2 : 2 * (d * k) = 2 * d * k := by rw [Nat.mul_assoc]
  rw [h1, h2, Nat.mul_div_mul_right _ _ hk]

/-- What a budget of period `periodCode` allows in one month in base currency, with the ratio `p / q`
(own -> base): `budgetview.WindowPlan` of one month, which `(*planner).rowMonthly` asks. -/
def rowMonthlyBase (periodCode p q ownAmt : Nat) : Nat :=
  roundNat (ownAmt * periodsPerYear periodCode * p) (12 * q)

/-- **Year, Budgets and "Plan everything" have the same month**: a whole month of `planOf` is that of the planner,
and it does not say which month it is. -/
theorem planOf_whole_month (base periodCode p q : Nat) :
    planOf base periodCode BudgetsWhole.monthParts p q = rowMonthlyBase periodCode p q base := by
  unfold planOf rowMonthlyBase
  have h1 : base * periodsPerYear periodCode * BudgetsWhole.monthParts * p =
      base * periodsPerYear periodCode * p * BudgetsWhole.monthParts := by ac_rfl
  have h2 : 12 * BudgetsWhole.monthParts * q = 12 * q * BudgetsWhole.monthParts := by ac_rfl
  rw [h1, h2]
  exact roundNat_scale _ _ _ (by decide)

/-- **A year has all of its amount**: nothing is lost to the rounding of its months. -/
theorem planOf_whole_year (base periodCode : Nat) :
    planOf base periodCode (12 * BudgetsWhole.monthParts) 1 1 = base * periodsPerYear periodCode := by
  unfold planOf roundNat
  simp only [Nat.mul_one]
  generalize base * periodsPerYear periodCode = y
  have h : 0 < 12 * BudgetsWhole.monthParts := by decide
  generalize 12 * BudgetsWhole.monthParts = d at h ⊢
  have h1 : 2 * (y * d) + d = d + y * (2 * d) := by
    rw [Nat.mul_left_comm y 2 d]; omega
  rw [h1, Nat.add_mul_div_right _ _ (by omega), Nat.div_eq_of_lt (by omega), Nat.zero_add]

theorem rowMonthlyBase_zero (periodCode p q : Nat) (hq : 0 < q) :
    rowMonthlyBase periodCode p q 0 = 0 := by
  unfold rowMonthlyBase roundNat
  rw [Nat.zero_mul, Nat.zero_mul]
  exact Nat.div_eq_of_lt (by omega)

/-- Step-down loop of `(*planner).within` (`internal/kernel/budgets/proposal.go:326`). -/
def withinLoop (periodCode p q target : Nat) : Nat → Nat
  | 0 => 0
  | n + 1 =>
    if rowMonthlyBase periodCode p q (n + 1) ≤ target then n + 1
    else withinLoop periodCode p q target n

/-- Exact model of `(*planner).within`: converts base `monthly` to own currency (`q / p`),
converts monthly to budget period (`12 / periodsPerYear`), then steps down while `rowMonthlyBase > monthly`. -/
def plannerWithin (periodCode p q monthly : Nat) : Nat :=
  let ownMonthly := convNat q p monthly
  let own := roundNat (ownMonthly * 12) (periodsPerYear periodCode)
  withinLoop periodCode p q monthly own

private theorem withinLoop_le (periodCode p q target : Nat) (hq : 0 < q) :
    ∀ n, rowMonthlyBase periodCode p q (withinLoop periodCode p q target n) ≤ target := by
  intro n
  induction n with
  | zero =>
    simp only [withinLoop, rowMonthlyBase_zero periodCode p q hq]
    exact Nat.zero_le _
  | succ k ih =>
    unfold withinLoop
    split
    · assumption
    · exact ih

/-- **`(*planner).within` never returns a budget amount whose monthly base equivalent exceeds
the allocated `monthly` budget share**, for every cadence and every exchange rate (including JPY,
KWD, and rates below 0.001). -/
theorem plannerWithin_never_exceeds (periodCode p q monthly : Nat) (hq : 0 < q) :
    rowMonthlyBase periodCode p q (plannerWithin periodCode p q monthly) ≤ monthly :=
  withinLoop_le periodCode p q monthly hq _

/-- Exact model of `FlexPlan.Over` (`internal/budgeting/flex_plan.go:113`) over a list of
calendar-month segments `(monthlyInBase, activeDays, monthDays)`. -/
def flexOver (segs : List (Int × Nat × Nat)) : Int :=
  segs.foldl (fun acc s => acc + round (s.1 * (s.2.1 : Int)) s.2.2) 0

private theorem flexOver_cons (s : Int × Nat × Nat) (rest : List (Int × Nat × Nat)) :
    flexOver (s :: rest) = round (s.1 * (s.2.1 : Int)) s.2.2 + flexOver rest := by
  unfold flexOver
  simp only [List.foldl_cons, Int.zero_add]
  have hshift : ∀ (l : List (Int × Nat × Nat)) (init : Int),
      l.foldl (fun acc x => acc + round (x.1 * (x.2.1 : Int)) x.2.2) init =
      init + l.foldl (fun acc x => acc + round (x.1 * (x.2.1 : Int)) x.2.2) 0 := by
    intro l
    induction l with
    | nil => intro init; simp
    | cons x xs ih =>
      intro init
      simp only [List.foldl_cons]
      rw [ih (init + round (x.1 * (x.2.1 : Int)) x.2.2), ih (0 + round (x.1 * (x.2.1 : Int)) x.2.2)]
      omega
  exact hshift rest _

/-- **Across full calendar months (28, 29, 30, or 31 days), `FlexPlan.Over` equals the exact sum
of the months' flex amounts with zero rounding error.** -/
theorem flexOver_whole_months (segs : List (Int × Nat × Nat))
    (hwhole : ∀ s ∈ segs, s.2.1 = s.2.2 ∧ 0 < s.2.2) :
    flexOver segs = (segs.map Prod.fst).sum := by
  induction segs with
  | nil => rfl
  | cons s rest ih =>
    obtain ⟨heq, hpos⟩ := hwhole s List.mem_cons_self
    have hrest := ih (fun x hx => hwhole x (List.mem_cons_of_mem s hx))
    rw [flexOver_cons, heq, round_exact s.1 s.2.2 hpos, hrest, List.map_cons, List.sum_cons]

/-! ### 3. The Year Plan / Annual Grid (`BuildAnnualGrid`, `annualMonthPlan`, `FutureMonth`) -/

/-- How many `monthParts` of month `m` count, honoring `trackingOnly`, `startMonth` (0..12; 12 means
starts after year), `startDay` (1..monthDays; 1 means full month) and `monthDays` (28..31). -/
def annualCellParts (m startMonth startDay monthDays : Nat) (trackingOnly : Bool) : Nat :=
  if trackingOnly || decide (m < startMonth) then 0
  else if m = startMonth ∧ 1 < startDay ∧ startDay ≤ monthDays then
    (monthDays + 1 - startDay) * (BudgetsWhole.monthParts / monthDays)
  else BudgetsWhole.monthParts

/-- Month `m` plan cell in base currency, with the FX ratio `p / q` (own -> base). -/
def annualCellPlan (base periodCode m startMonth startDay monthDays p q : Nat)
    (trackingOnly : Bool) : Nat :=
  planOf base periodCode (annualCellParts m startMonth startDay monthDays trackingOnly) p q

/-- The plan of the whole year: all of its months together, rounded once. `monthDays` gives the days of a month. -/
def annualYearPlan (base periodCode startMonth startDay : Nat) (monthDays : Nat → Nat) (p q : Nat)
    (trackingOnly : Bool) : Nat :=
  planOf base periodCode
    ((List.range 12).map fun m => annualCellParts m startMonth startDay (monthDays m) trackingOnly).sum p q

private theorem roundNat_mono_bm {a b : Nat} (d : Nat) (h : a ≤ b) :
    roundNat a d ≤ roundNat b d := by
  unfold roundNat
  exact Nat.div_le_div_right (by omega)

theorem planOf_zero (base periodCode p q : Nat) (hq : 0 < q) : planOf base periodCode 0 p q = 0 := by
  unfold planOf roundNat
  have h : 0 < 12 * BudgetsWhole.monthParts * q := Nat.mul_pos (by decide) hq
  rw [Nat.mul_zero, Nat.zero_mul]
  exact Nat.div_eq_of_lt (by omega)

theorem planOf_mono (base periodCode p q : Nat) {a b : Nat} (h : a ≤ b) :
    planOf base periodCode a p q ≤ planOf base periodCode b p q :=
  roundNat_mono_bm _ (Nat.mul_le_mul_right p (Nat.mul_le_mul_left _ h))

/-- **Every month of a budget that has begun is the same**, so a plan that takes up all income does so in each month. -/
theorem annualCellPlan_same (base periodCode m k startMonth startDay d e p q : Nat)
    (hm : startMonth < m) (hk : startMonth < k) :
    annualCellPlan base periodCode m startMonth startDay d p q false =
      annualCellPlan base periodCode k startMonth startDay e p q false := by
  have h1 : ¬(m < startMonth) := by omega
  have h2 : ¬(k < startMonth) := by omega
  have h3 : m ≠ startMonth := by omega
  have h4 : k ≠ startMonth := by omega
  simp [annualCellPlan, annualCellParts, h1, h2, h3, h4]

/-- **What twelve rounded months leave out of a year, or add to it, is at most 6 minor units**, in every currency. The
page names it, so that months and rest come to the total. -/
theorem year_rest_small (base periodCode p q : Nat) (hq : 0 < q) :
    let month := planOf base periodCode BudgetsWhole.monthParts p q
    let year := planOf base periodCode (12 * BudgetsWhole.monthParts) p q
    year ≤ 12 * month + 6 ∧ 12 * month ≤ year + 6 := by
  intro month year
  have hD : 0 < 12 * BudgetsWhole.monthParts * q := Nat.mul_pos (by decide) hq
  obtain ⟨a1, a2⟩ := roundNat_bounds
    (base * periodsPerYear periodCode * BudgetsWhole.monthParts * p) (12 * BudgetsWhole.monthParts * q) hD
  obtain ⟨b1, b2⟩ := roundNat_bounds
    (base * periodsPerYear periodCode * (12 * BudgetsWhole.monthParts) * p) (12 * BudgetsWhole.monthParts * q) hD
  have hn : base * periodsPerYear periodCode * (12 * BudgetsWhole.monthParts) * p =
      12 * (base * periodsPerYear periodCode * BudgetsWhole.monthParts * p) := by ac_rfl
  change 2 * _ * month ≤ _ at a1
  change _ < 2 * _ * month + _ at a2
  change 2 * _ * year ≤ _ at b1
  change _ < 2 * _ * year + _ at b2
  rw [hn] at b1 b2
  generalize base * periodsPerYear periodCode * BudgetsWhole.monthParts * p = n at a1 a2 b1 b2
  generalize 12 * BudgetsWhole.monthParts * q = D at hD a1 a2 b1 b2
  constructor
  · -- 2D·year ≤ 24n + D < 24D·month + 13D
    have h : 2 * D * year < 2 * D * (12 * month + 7) := by
      have e : 2 * D * (12 * month + 7) = 12 * (2 * D * month) + 14 * D := by
        rw [Nat.mul_add, Nat.mul_left_comm]; omega
      omega
    have := Nat.lt_of_mul_lt_mul_left h
    omega
  · have h : 2 * D * (12 * month) < 2 * D * (year + 7) := by
      have e : 2 * D * (12 * month) = 12 * (2 * D * month) := by rw [Nat.mul_left_comm]
      have f : 2 * D * (year + 7) = 2 * D * year + 14 * D := by rw [Nat.mul_add]; omega
      omega
    have := Nat.lt_of_mul_lt_mul_left h
    omega

/-- **Tracking-only rows always have plan 0, and pre-start months always have plan 0.** -/
theorem annualCellPlan_zero_when_tracking_or_prestart
    (base periodCode m startMonth startDay monthDays p q : Nat) (trackingOnly : Bool) (hq : 0 < q)
    (h : trackingOnly = true ∨ m < startMonth) :
    annualCellPlan base periodCode m startMonth startDay monthDays p q trackingOnly = 0 := by
  have h0 : annualCellParts m startMonth startDay monthDays trackingOnly = 0 := by
    unfold annualCellParts
    rcases h with ht | hlt
    · simp [ht]
    · simp [decide_eq_true hlt]
  unfold annualCellPlan
  rw [h0, planOf_zero base periodCode p q hq]

/-- **Mid-month start proration (including day 31) is always bounded by the full month plan**,
and reduces identically to the full month when `startDay = 1`. -/
theorem annualCellPlan_midMonth_bounds
    (base periodCode m startMonth startDay monthDays p q : Nat) :
    annualCellPlan base periodCode m startMonth startDay monthDays p q false ≤
      rowMonthlyBase periodCode p q base ∧
    (startDay = 1 → startMonth ≤ m →
      annualCellPlan base periodCode m startMonth startDay monthDays p q false =
        rowMonthlyBase periodCode p q base) := by
  rw [← planOf_whole_month]
  constructor
  · apply planOf_mono
    unfold annualCellParts
    split
    · exact Nat.zero_le _
    · split
      · rename_i h
        have hle : (monthDays + 1 - startDay) * (BudgetsWhole.monthParts / monthDays) ≤
            monthDays * (BudgetsWhole.monthParts / monthDays) := Nat.mul_le_mul_right _ (by omega)
        exact Nat.le_trans hle (Nat.mul_div_le _ _)
      · exact Nat.le_refl _
  · intro hs1 hge
    have hnotlt : ¬(m < startMonth) := by omega
    simp [annualCellPlan, annualCellParts, hnotlt, hs1]

/-- One evaluated row of an annual grid (12 months of `(plan, actual)`, and the plan of the year). -/
structure GridRow where
  saving : Bool
  trackingOnly : Bool
  hasError : Bool
  plans : List Nat
  year : Nat
  actuals : List Nat
  deriving DecidableEq, Repr

/-- Grand plan total across valid non-saving rows. -/
def gridGrandPlan (rows : List GridRow) : Nat :=
  ((rows.filter fun r => !r.saving && !r.hasError).map fun r => r.year).sum

/-- What the rounded months of a row leave out of its year; negative when they add to it. -/
def GridRow.rest (r : GridRow) : Int := (r.year : Int) - (r.plans.sum : Int)

/-- Month `m` column plan total across valid non-saving rows. -/
def gridMonthPlan (rows : List GridRow) (m : Nat) : Nat :=
  ((rows.filter fun r => !r.saving && !r.hasError).map fun r => r.plans[m]?.getD 0).sum

private theorem sum_range_getD (xs : List Nat) :
    ((List.range xs.length).map fun m => xs[m]?.getD 0).sum = xs.sum := by
  induction xs with
  | nil => simp
  | cons a rest ih =>
    rw [List.length_cons, List.range_succ_eq_map, List.map_cons, List.sum_cons]
    simp only [List.getElem?_cons_zero, Option.getD_some, List.map_map, Function.comp_def,
      List.getElem?_cons_succ]
    rw [ih, List.sum_cons]

private theorem sum_swap_range (rows : List (List Nat)) (k : Nat)
    (hlen : ∀ r ∈ rows, r.length = k) :
    ((List.range k).map fun m => (rows.map fun r => r[m]?.getD 0).sum).sum =
      (rows.map List.sum).sum := by
  induction rows with
  | nil =>
    simp only [List.map_nil, List.sum_nil]
    clear hlen
    induction k with
    | zero => simp
    | succ n ih => rw [List.range_succ, List.map_append, List.sum_append, ih]; simp
  | cons r rest ih =>
    have hr : r.length = k := hlen r List.mem_cons_self
    have hrest := ih (fun x hx => hlen x (List.mem_cons_of_mem r hx))
    have hadd : ∀ (l : List Nat) (f g : Nat → Nat),
        (l.map fun m => f m + g m).sum = (l.map f).sum + (l.map g).sum := by
      intro l f g
      induction l with
      | nil => simp
      | cons x xs ihl => simp only [List.map_cons, List.sum_cons, ihl]; omega
    simp only [List.map_cons, List.sum_cons]
    rw [hadd, hrest, ← hr, sum_range_getD]

/-- **The 12 monthly column plan totals and the rest of each row always add up to `GrandPlan`**, and
saving/errored rows are completely isolated from it. So one sentence with the sum of the rests explains the total. -/
theorem annualGrid_months_and_rest_make_grand (rows : List GridRow)
    (hlen : ∀ r ∈ rows, r.plans.length = 12) :
    (((List.range 12).map fun m => gridMonthPlan rows m).sum : Int) +
      ((rows.filter fun r => !r.saving && !r.hasError).map GridRow.rest).sum = (gridGrandPlan rows : Int) := by
  unfold gridMonthPlan gridGrandPlan
  let kept := rows.filter fun r => !r.saving && !r.hasError
  have hkept : ∀ xs ∈ kept.map GridRow.plans, xs.length = 12 := by
    intro xs hxs
    rw [List.mem_map] at hxs
    obtain ⟨r, hr, rfl⟩ := hxs
    exact hlen r (List.mem_filter.mp hr).1
  have h1 := sum_swap_range (kept.map GridRow.plans) 12 hkept
  have h2 : ∀ l : List GridRow,
      (((l.map GridRow.plans).map List.sum).sum : Int) + (l.map GridRow.rest).sum = ((l.map fun r => r.year).sum : Nat) := by
    intro l
    induction l with
    | nil => simp
    | cons r rest ih =>
      simp only [List.map_cons, List.sum_cons, Int.natCast_add, GridRow.rest] at ih ⊢
      omega
  have h3 := h2 kept
  rw [← h1] at h3
  simpa [kept, List.map_map, Function.comp_def] using h3

/-- Exact model of `budgetview.FutureMonth` (`internal/budgetview/annual.go:54`). -/
def futureMonthModel (gridYear nowYear nowMonth : Nat) : Nat :=
  if nowYear = gridYear then nowMonth + 1
  else if nowYear < gridYear then 0
  else 12

theorem futureMonthModel_bounds (gridYear nowYear nowMonth : Nat) (hm : nowMonth < 12) :
    futureMonthModel gridYear nowYear nowMonth ≤ 12 := by
  unfold futureMonthModel
  split
  · omega
  · split <;> omega

/-! ### 4. Zero-based remainder completion and AI monthly cap (`kernelread/aibudget`) -/

/-- **Planning exactly the remaining unassigned amount in a zero-based month yields `some 0`.** -/
theorem planExactRest_gives_zero (income carriedIn planned saved : Int)
    (hpos : 0 < income + carriedIn) :
    let u := (income + carriedIn) - planned - saved
    BudgetsTotals.unassigned ⟨income, false⟩ ⟨carriedIn, false⟩ ⟨planned + u, false⟩ ⟨saved, false⟩ false = some 0 ∧
    BudgetsTotals.unassigned ⟨income, false⟩ ⟨carriedIn, false⟩ ⟨planned, false⟩ ⟨saved + u, false⟩ false = some 0 := by
  constructor <;>
  · unfold BudgetsTotals.unassigned
    simp only [BudgetsTotals.Total.complete, Bool.false_and, Bool.not_false, Bool.not_true,
      Bool.or_self, Bool.false_eq_true, ↓reduceIte]
    split
    · omega
    · congr 1; omega

/-- Verdict of `aibudget.Spending.Allows` (`internal/kernelread/aibudget/aibudget.go:205`). -/
inductive AIVerdict where
  | fits
  | reached
  | noPrice
  | tooMuch
  deriving DecidableEq, Repr

/-- State of the household's monthly AI spending cap (`aibudget.Spending`). -/
structure AISpending where
  booked : Nat
  openAmt : Nat
  limit : Option Nat
  deriving DecidableEq, Repr

def aiAllows (s : AISpending) (atMost : Nat) (priced : Bool) : AIVerdict :=
  match s.limit with
  | none => .fits
  | some lim =>
    if lim ≤ s.booked then .reached
    else if !priced then .noPrice
    else if lim < s.booked + s.openAmt + atMost then .tooMuch
    else .fits

/-- `aibudget.Begin`: reserves `atMost` in `openAmt` iff `aiAllows = .fits`. -/
def aiBegin (s : AISpending) (atMost : Nat) (priced : Bool) : Option AISpending :=
  if aiAllows s atMost priced == .fits then some { s with openAmt := s.openAmt + atMost }
  else none

/-- `aibudget.End`: clears `atMost` from `openAmt`, and when `reached = true` books `actualCost`
(0 when unpriced, `atMost` when `tokens = 0`, else `cost`). -/
def aiEnd (s : AISpending) (atMost : Nat) (reached priced : Bool) (tokens cost : Nat) : AISpending :=
  let booked' :=
    if !reached then s.booked
    else if !priced then s.booked
    else if tokens = 0 then s.booked + atMost
    else s.booked + cost
  { s with booked := booked', openAmt := s.openAmt - atMost }

/-- `aibudget.settle`: moves a timed-out request's `atMost` from `openAmt` to `booked`. -/
def aiSettle (s : AISpending) (atMost : Nat) : AISpending :=
  { s with booked := s.booked + atMost, openAmt := s.openAmt - atMost }

/-- **`Begin` never lets `booked + openAmt` exceed `limit`, and `End` with `cost ≤ atMost`
(or unreached) never raises `booked + openAmt`; `settle` conserves `booked + openAmt` exactly.** -/
theorem aiBudget_conserves_limit (s : AISpending) (lim atMost tokens cost : Nat)
    (hlim : s.limit = some lim) :
    (∀ s' priced, aiBegin s atMost priced = some s' →
      s'.booked + s'.openAmt ≤ lim ∧
      aiEnd s' atMost false priced tokens cost = s ∧
      (cost ≤ atMost → (aiEnd s' atMost true priced tokens cost).booked +
          (aiEnd s' atMost true priced tokens cost).openAmt ≤ lim) ∧
      (aiSettle s' atMost).booked + (aiSettle s' atMost).openAmt = s'.booked + s'.openAmt) := by
  cases s with
  | mk booked openAmt limit =>
    simp only at hlim
    subst hlim
    intro s' priced hbeg
    unfold aiBegin aiAllows at hbeg
    dsimp only at hbeg
    split at hbeg
    · simp at hbeg
    · split at hbeg
      · simp at hbeg
      · split at hbeg
        · simp at hbeg
        · rename_i h1 h2 h3
          simp only [beq_self_eq_true, ↓reduceIte, Option.some.injEq] at hbeg
          subst hbeg
          refine ⟨by simp only; omega, ?_, ?_, ?_⟩
          · unfold aiEnd; simp
          · intro hcle
            unfold aiEnd
            cases priced
            · simp only [Bool.not_true, Bool.not_false, Bool.false_eq_true, ↓reduceIte]; omega
            · simp only [Bool.not_true, Bool.false_eq_true, ↓reduceIte]
              split <;> omega
          · unfold aiSettle; simp only; omega

/-! ### 5. Usual spending, True-ups, PaceMarker, WhyOver, CoverFormula, and Assistant parity -/

/-- Exact model of `averageSpent` (`internal/kernel/budgets/why.go:106`). -/
def averageSpentModel (spends : List Int) : Option Int :=
  if spends.isEmpty then none
  else some (round spends.sum spends.length)

private theorem list_sum_le_mul_max (xs : List Int) (m : Int) (h : ∀ x ∈ xs, x ≤ m) :
    xs.sum ≤ (xs.length : Int) * m := by
  induction xs with
  | nil => simp
  | cons a rest ih =>
    have ha := h a List.mem_cons_self
    have hr := ih (fun x hx => h x (List.mem_cons_of_mem a hx))
    simp only [List.sum_cons, List.length_cons, Int.natCast_add, Int.natCast_one, Int.add_mul, Int.one_mul]
    omega

private theorem list_mul_min_le_sum (xs : List Int) (m : Int) (h : ∀ x ∈ xs, m ≤ x) :
    (xs.length : Int) * m ≤ xs.sum := by
  induction xs with
  | nil => simp
  | cons a rest ih =>
    have ha := h a List.mem_cons_self
    have hr := ih (fun x hx => h x (List.mem_cons_of_mem a hx))
    simp only [List.sum_cons, List.length_cons, Int.natCast_add, Int.natCast_one, Int.add_mul, Int.one_mul]
    omega

private theorem round_le_of_le_mul (n : Int) (d : Nat) (m : Int) (hd : 0 < d) (h : n ≤ m * (d : Int)) :
    round n d ≤ m := by
  have hm := round_mono d h
  rw [round_exact m d hd] at hm
  exact hm

private theorem le_round_of_mul_le (n : Int) (d : Nat) (m : Int) (hd : 0 < d) (h : m * (d : Int) ≤ n) :
    m ≤ round n d := by
  have hm := round_mono d h
  rw [round_exact m d hd] at hm
  exact hm

/-- **`averageSpent` always lies between the lowest and highest period spend.** -/
theorem averageSpentModel_bounds (spends : List Int) (lo hi avg : Int)
    (hlo : ∀ x ∈ spends, lo ≤ x) (hhi : ∀ x ∈ spends, x ≤ hi)
    (havg : averageSpentModel spends = some avg) :
    lo ≤ avg ∧ avg ≤ hi := by
  unfold averageSpentModel at havg
  cases hne : spends.isEmpty
  · simp only [hne, Bool.false_eq_true, ↓reduceIte, Option.some.injEq] at havg
    subst havg
    have hpos : 0 < spends.length := by
      cases spends with
      | nil => simp at hne
      | cons _ _ => simp
    have h1 := list_mul_min_le_sum spends lo hlo
    have h2 := list_sum_le_mul_max spends hi hhi
    rw [Int.mul_comm] at h1 h2
    exact ⟨le_round_of_mul_le _ _ lo hpos h1, round_le_of_le_mul _ _ hi hpos h2⟩
  · simp [hne] at havg

/-- Exact model of `SuggestTrueUps` decision for one budget (`internal/budgeting/trueup.go:71`),
parameterized by `unit` = minor units per whole currency unit (`1` for 0-decimal currencies like
JPY/VND, `100` for 2-decimal currencies like USD/EUR, `1000` for 3-decimal currencies like KWD). -/
def trueUpDecision (isMonthly isSaving trackingOnly : Bool) (months unit : Nat) (limit learned : Int) :
    Option Int :=
  if !isMonthly || isSaving || trackingOnly || months == 0 || unit == 0 || decide (learned ≤ 0) || decide (limit ≤ 0) then
    none
  else
    let threshold : Int := ((limit.toNat * 11000) / 10000 : Nat)
    if learned < threshold then none
    else
      let suggested : Int := ((roundNat learned.toNat unit) * unit : Nat)
      if suggested - limit < ((10 * unit : Nat) : Int) then none
      else some suggested

/-- **Every suggested true-up is for a monthly non-saving, non-tracking budget, raises the limit
by at least 10 whole currency units (`10 * unit`), and lands on an exact whole currency unit.** -/
theorem trueUpDecision_spec (isMonthly isSaving trackingOnly : Bool) (months unit : Nat)
    (limit learned suggested : Int)
    (h : trueUpDecision isMonthly isSaving trackingOnly months unit limit learned = some suggested) :
    isMonthly = true ∧ isSaving = false ∧ trackingOnly = false ∧ 0 < unit ∧
    limit + ((10 * unit : Nat) : Int) ≤ suggested ∧ suggested % (unit : Int) = 0 := by
  unfold trueUpDecision at h
  by_cases hskip : (!isMonthly || isSaving || trackingOnly || months == 0 || unit == 0 || decide (learned ≤ 0) || decide (limit ≤ 0)) = true
  · rw [ite_eq_left hskip] at h; contradiction
  · rw [ite_eq_right hskip] at h
    by_cases hlt : learned < ((limit.toNat * 11000) / 10000 : Nat)
    · rw [ite_eq_left hlt] at h; contradiction
    · rw [ite_eq_right hlt] at h
      by_cases hsmall : (((roundNat learned.toNat unit) * unit : Nat) : Int) - limit < ((10 * unit : Nat) : Int)
      · rw [ite_eq_left hsmall] at h; contradiction
      · rw [ite_eq_right hsmall] at h
        cases h
        have hm : isMonthly = true := by cases isMonthly <;> simp_all
        have hs : isSaving = false := by cases isSaving <;> simp_all
        have ht : trackingOnly = false := by cases trackingOnly <;> simp_all
        have hu : 0 < unit := by
          cases unit with
          | zero => simp at hskip
          | succ _ => omega
        refine ⟨hm, hs, ht, hu, by omega, ?_⟩
        rw [Int.natCast_mul]
        exact Int.mul_emod_left _ _

/-- Output of `ProjectPaceMarker` (`internal/budgeting/pace.go:215`). -/
structure PaceMarkerOut where
  ideal : Int
  delta : Int
  hot : Bool
  markerPct : Int
  deriving DecidableEq, Repr

/-- Exact model of `ProjectPaceMarker` (`internal/budgeting/pace.go:215`), with integer elapsed
ticks `elapsed` out of `span` (`0 ≤ elapsed ≤ span`). -/
def paceMarkerModel (limit spent committed : Int) (elapsed span : Nat) (isSaving : Bool) :
    PaceMarkerOut :=
  let discLimit : Int := max 0 (limit - committed)
  let discSpent : Int := max 0 (spent - committed)
  let ideal : Int :=
    if span = 0 ∨ span ≤ elapsed then discLimit
    else if elapsed = 0 then 0
    else round (discLimit * (elapsed : Int)) span
  let delta := discSpent - ideal
  let hot := !isSaving && decide (0 < delta)
  let rawPct : Int := if limit ≤ 0 then 0 else ((ideal.toNat * 100) / limit.toNat : Nat)
  let markerPct := max 0 (min 100 rawPct)
  ⟨ideal, delta, hot, markerPct⟩

/-- **`ProjectPaceMarker` reconciles (`ideal + delta = discSpent`), stays inside `[0, discLimit]`,
keeps `markerPct ∈ [0, 100]`, and never marks a saving budget as hot.** -/
theorem paceMarkerModel_bounds (limit spent committed : Int) (elapsed span : Nat) (isSaving : Bool) :
    let m := paceMarkerModel limit spent committed elapsed span isSaving
    m.ideal + m.delta = max 0 (spent - committed) ∧
    0 ≤ m.ideal ∧ m.ideal ≤ max 0 (limit - committed) ∧
    0 ≤ m.markerPct ∧ m.markerPct ≤ 100 ∧
    (isSaving = true → m.hot = false) := by
  unfold paceMarkerModel
  dsimp only
  have hideal : 0 ≤ (if span = 0 ∨ span ≤ elapsed then max 0 (limit - committed)
      else if elapsed = 0 then 0
      else round (max 0 (limit - committed) * (elapsed : Int)) span) ∧
      (if span = 0 ∨ span ≤ elapsed then max 0 (limit - committed)
      else if elapsed = 0 then 0
      else round (max 0 (limit - committed) * (elapsed : Int)) span) ≤ max 0 (limit - committed) := by
    split
    · omega
    · rename_i hlt
      split
      · omega
      · have hspan : 0 < span := by omega
        have hnn : 0 ≤ max 0 (limit - committed) * (elapsed : Int) :=
          Int.mul_nonneg (by omega) (Int.natCast_nonneg elapsed)
        have h0 := round_mono span hnn
        have hr0 : round 0 span = 0 := by simpa using round_exact 0 span hspan
        have hle : max 0 (limit - committed) * (elapsed : Int) ≤ max 0 (limit - committed) * (span : Int) :=
          Int.mul_le_mul_of_nonneg_left (Int.ofNat_le.mpr (by omega)) (by omega)
        have htop := round_le_of_le_mul _ span (max 0 (limit - committed)) hspan hle
        omega
  refine ⟨by omega, hideal.1, hideal.2, by omega, by omega, ?_⟩
  intro hs; simp [hs]

/-- Reason classification of `whyover.Explain` (`internal/whyover/whyover.go:25`). -/
inductive WhyReason where
  | none
  | oneCharge
  | moreOften
  | pricier
  | earlyPace
  | steady
  | paidByTransfer
  deriving DecidableEq, Repr

/-- Output of `whyover.Explain` (`internal/whyover/whyover.go:100`). -/
structure WhyOverOut where
  reason : WhyReason
  overMinor : Int
  projectedOverMinor : Int
  topDriverShareBP : Int
  countDelta : Int
  avgMinor : Int
  priorAvgMinor : Int
  hasComparison : Bool
  deriving DecidableEq, Repr

/-- Choose the dominant overage reason once `over > 0` (`internal/whyover/whyover.go:167-205`). -/
def whyOverOverReason (topDriver : Int) (share : Int) (count priorCount : Nat)
    (avg priorAvg countDelta : Int) : WhyReason :=
  if 0 < topDriver ∧ 6000 ≤ share then .oneCharge
  else if 0 < priorCount ∧ 0 < count then
    let countJump := decide (2 ≤ countDelta) && decide ((priorCount : Int) * 12500 ≤ (count : Int) * 10000)
    let avgJump := decide (0 < priorAvg) && decide (priorAvg * 12500 ≤ avg * 10000)
    if countJump && !avgJump then .moreOften
    else if avgJump && !countJump then .pricier
    else if countJump && avgJump then
      let countBP : Int := ((count : Int) * 10000).tdiv priorCount
      let avgBP : Int := (avg * 10000).tdiv priorAvg
      if avgBP ≤ countBP then .moreOften else .pricier
    else .steady
  else .steady

/-- Exact arbitrary-precision integer model of `whyover.Explain` (`internal/whyover/whyover.go:128`).
Inputs carry non-negative minor-unit figures (`limit, spent, paidByTransfer, topDriver, priorSpent, projected`). -/
def whyOverModel (limit spent paidByTransfer topDriver : Int) (count : Nat)
    (priorSpent : Int) (priorCount elapsedBP : Nat) (projected : Int) : Option WhyOverOut :=
  if limit ≤ 0 then none
  else
    let pbt := max paidByTransfer 0
    let hasComp := decide (0 < priorCount) || decide (0 < priorSpent)
    let avg : Int := if 0 < count then spent.tdiv count else 0
    let priorAvg : Int := if 0 < priorCount then priorSpent.tdiv priorCount else 0
    let countDelta : Int := (count : Int) - (priorCount : Int)
    let over := (spent - limit) + pbt
    if over ≤ 0 then
      let projOver := projected - limit
      if projOver ≤ 0 ∨ elapsedBP < 2500 then none
      else
        let share : Int := if 0 < spent then (topDriver * 10000).tdiv spent else 0
        some ⟨.earlyPace, 0, projOver, share, countDelta, avg, priorAvg, hasComp⟩
    else if 0 < pbt ∧ (spent ≤ limit ∨ (topDriver ≤ pbt ∧ over * 6000 ≤ pbt * 10000)) then
      let rawShare : Int := (pbt * 10000).tdiv over
      let share := min rawShare 10000
      some ⟨.paidByTransfer, over, 0, share, countDelta, avg, priorAvg, hasComp⟩
    else
      let rawShare : Int := (topDriver * 10000).tdiv over
      let share := min rawShare 10000
      let r := whyOverOverReason topDriver share count priorCount avg priorAvg countDelta
      some ⟨r, over, 0, share, countDelta, avg, priorAvg, hasComp⟩

/-- **`whyover.Explain` conserves overspending (`limit + over = spent + max paidByTransfer 0` when
over, and `limit + projectedOver = projected` on `earlyPace`), fires `paidByTransfer` whenever
transfer-paid bills push a budget over its limit, caps `topDriverShareBP ≤ 10000` when over,
never invents count/price reasons without a prior period, and always fires `oneCharge` when a
single merchant accounts for ≥ 60% of the overage without transfer-paid bills dominating.** -/
theorem whyOverModel_spec (limit spent paidByTransfer topDriver : Int) (count : Nat)
    (priorSpent : Int) (priorCount elapsedBP : Nat) (projected : Int)
    (res : WhyOverOut)
    (h : whyOverModel limit spent paidByTransfer topDriver count priorSpent priorCount elapsedBP projected = some res) :
    0 < limit ∧
    (limit < spent + max paidByTransfer 0 →
      limit + res.overMinor = spent + max paidByTransfer 0 ∧
      res.projectedOverMinor = 0 ∧
      res.topDriverShareBP ≤ 10000 ∧
      (spent ≤ limit → res.reason = .paidByTransfer) ∧
      (paidByTransfer ≤ 0 → 0 < topDriver → 6000 * (spent - limit) ≤ topDriver * 10000 → res.reason = .oneCharge) ∧
      (priorCount = 0 → res.reason ≠ .moreOften ∧ res.reason ≠ .pricier)) ∧
    (spent + max paidByTransfer 0 ≤ limit →
      res.reason = .earlyPace ∧
      limit + res.projectedOverMinor = projected ∧
      res.overMinor = 0 ∧
      2500 ≤ elapsedBP) := by
  unfold whyOverModel at h
  split at h
  · contradiction
  · rename_i hlim
    dsimp only at h
    split at h
    · rename_i hnotover
      split at h
      · contradiction
      · rename_i hpace
        cases h
        refine ⟨by omega, fun hlt => by omega, ?_⟩
        intro _; simp only; exact ⟨trivial, by omega, trivial, by omega⟩
    · rename_i hover
      split at h
      · rename_i hpbt
        cases h
        refine ⟨by omega, ?_, fun hle => by omega⟩
        intro _
        simp only
        refine ⟨by omega, trivial, by omega, fun _ => trivial, fun hnp _ _ => by omega, fun _ => ⟨by decide, by decide⟩⟩
      · rename_i hnotpbt
        cases h
        have hdiv : ∀ (td ov : Int), 0 < td → 0 < ov → 6000 * ov ≤ td * 10000 →
            6000 ≤ (td * 10000).tdiv ov := by
          intro td ov htd hov hle
          rw [Int.tdiv_eq_ediv_of_nonneg (by omega)]
          exact (Int.le_ediv_iff_mul_le hov).mpr hle
        refine ⟨by omega, ?_, fun hle => by omega⟩
        intro _
        simp only
        refine ⟨by omega, trivial, by omega, ?_, ?_, ?_⟩
        · intro hle
          exfalso
          exact hnotpbt ⟨by omega, Or.inl hle⟩
        · intro hnp htd h60
          have hp0 : max paidByTransfer 0 = 0 := by omega
          have hq := hdiv topDriver (spent - limit + max paidByTransfer 0) htd (by omega) (by rw [hp0]; omega)
          unfold whyOverOverReason
          rw [ite_eq_left (show 0 < topDriver ∧ 6000 ≤ min ((topDriver * 10000).tdiv ((spent - limit) + max paidByTransfer 0)) 10000 by omega)]
        · intro hp0
          unfold whyOverOverReason
          split
          · exact ⟨by decide, by decide⟩
          · have hnot : ¬(0 < priorCount ∧ 0 < count) := by omega
            rw [ite_eq_right hnot]
            exact ⟨by decide, by decide⟩

/-- Sum of top-`n` merchants never exceeds total spending across all merchants (`TopDrivers`),
and when `n ≥ merchants.length`, the drivers add up to the exact total spend (which equals
`limit + over` when over budget). -/
theorem topDrivers_reconcile (drivers : List Nat) (n : Nat) :
    (drivers.take n).sum ≤ drivers.sum ∧
    (drivers.length ≤ n → (drivers.take n).sum = drivers.sum) := by
  constructor
  · induction drivers generalizing n with
    | nil => simp
    | cons d rest ih =>
      cases n with
      | zero => simp
      | succ k => simp only [List.take_succ_cons, List.sum_cons]; have := ih k; omega
  · intro hle
    rw [List.take_of_length_le hle]

/-- Exact rational model of `coverformula.AmountMinor` and `Weight` (`internal/coverformula/coverformula.go`):
clamps negative values to 0 and rounds half away from zero to minor units / integer weight. -/
def coverFormulaAmount (num : Int) (den scale : Nat) : Int :=
  max 0 (round (num * (scale : Int)) den)

def coverFormulaWeight (num : Int) (den : Nat) : Int :=
  max 0 (round num den)

theorem coverFormula_nonneg (num : Int) (den scale : Nat) :
    0 ≤ coverFormulaAmount num den scale ∧ 0 ≤ coverFormulaWeight num den := by
  unfold coverFormulaAmount coverFormulaWeight
  exact ⟨by omega, by omega⟩

/-- Assistant budget fact (`internal/kernel/assistant/budgets.go:187`) vs Budgets page standing
(`internal/kernel/budgets/standing.go:75`), for a spending budget. -/
structure BudgetCheck where
  trulyLeft : Int
  isOver : Bool
  overBy : Int
  deriving DecidableEq, Repr

def pageSpendingCheck (limit spent : Int) (paidByTransfer : Nat) : BudgetCheck :=
  let trulyLeft := Budgets.periodLeft (limit - spent) paidByTransfer
  if trulyLeft < 0 then ⟨trulyLeft, true, -trulyLeft⟩
  else ⟨trulyLeft, false, 0⟩

def assistantSpendingCheck (limit spent : Int) (paidByTransfer : Nat) : BudgetCheck :=
  let rawLeft := limit - spent
  let left := if 0 < paidByTransfer then Budgets.periodLeft rawLeft paidByTransfer else rawLeft
  if left < 0 then ⟨left, true, -left⟩
  else ⟨left, false, 0⟩

/-- **The Assistant reports the exact same left/over figures as the Budgets page**, including when
bills were paid by outgoing loan transfers (`PaidByTransfer`). -/
theorem assistant_matches_budgets_page (limit spent : Int) (paidByTransfer : Nat) :
    assistantSpendingCheck limit spent paidByTransfer =
      pageSpendingCheck limit spent paidByTransfer := by
  unfold assistantSpendingCheck pageSpendingCheck Budgets.periodLeft Budgets.afterTransfer
  by_cases hp : 0 < paidByTransfer
  · simp [hp]
  · have hz : paidByTransfer = 0 := by omega
    subst hz
    simp

/-- Exact model of `budgeting.ActivePeriod` (`internal/budgeting/effective.go`):
prorates a budget's standing base limit for the `activeDays` from `EffectiveFrom` through the
end of a `periodDays`-day period, rounded half away from zero. Returns `0` before the budget
starts (`activeDays = 0`) and exact `base` when active for the whole period (`periodDays ≤ activeDays`). -/
def activePeriodBase (base periodDays activeDays : Nat) : Nat :=
  if periodDays = 0 ∨ activeDays = 0 then 0
  else if periodDays ≤ activeDays then base
  else roundNat (base * activeDays) periodDays

/-- Only spending on or after `startDay` counts against a budget (`budgeting.ActiveOn`). -/
def activePeriodSpend (startDay : Nat) (txns : List (Nat × Nat)) : Nat :=
  ((txns.filter fun t => decide (startDay ≤ t.1)).map Prod.snd).sum

/-- Opening shortened period carry-out and next full period effective limit under rollover
(`EvaluateRolloverView` calling `ActivePeriod` and `ActiveOn`). -/
def activePeriodRollover (base periodDays activeDays startDay : Nat) (txns : List (Nat × Nat)) :
    Int × Int :=
  let lim0 : Int := (activePeriodBase base periodDays activeDays : Int)
  let spent0 : Int := (activePeriodSpend startDay txns : Int)
  let carry := lim0 - spent0
  (carry, (base : Int) + carry)

/-- **`ActivePeriod` gives 0 before start, exact `base` from day 1, and never exceeds `base`
for any mid-period or last-day start.** -/
theorem activePeriodBase_bounds (base periodDays activeDays : Nat) :
    (activeDays = 0 → activePeriodBase base periodDays activeDays = 0) ∧
    (0 < periodDays → periodDays ≤ activeDays → activePeriodBase base periodDays activeDays = base) ∧
    activePeriodBase base periodDays activeDays ≤ base := by
  refine ⟨?_, ?_, ?_⟩
  · intro h0; unfold activePeriodBase; simp [h0]
  · intro hp hge
    unfold activePeriodBase
    have hnot : ¬(periodDays = 0 ∨ activeDays = 0) := by omega
    simp [hnot, hge]
  · unfold activePeriodBase
    split
    · exact Nat.zero_le _
    · split
      · exact Nat.le_refl _
      · rename_i h1 h2
        have hp : 0 < periodDays := by omega
        have hle : base * activeDays ≤ periodDays * base := by
          rw [Nat.mul_comm periodDays base]
          exact Nat.mul_le_mul_left base (by omega)
        exact Budgets.roundNat_le (base * activeDays) periodDays base hp hle

/-- **For a monthly budget in base currency, `ActivePeriod` equals `BuildAnnualGrid`'s
`annualCellPlan` to the last minor unit** for day 1, mid-month, and last-day starts alike. -/
theorem activePeriodBase_matches_annualMonthly (base m startDay monthDays : Nat)
    (hmd : monthDays ∣ BudgetsWhole.monthParts) (hd1 : 1 ≤ startDay) (hd2 : startDay ≤ monthDays) :
    activePeriodBase base monthDays (monthDays + 1 - startDay) =
      annualCellPlan base 0 m m startDay monthDays 1 1 false := by
  have hpos : 0 < monthDays := by omega
  have hrow : rowMonthlyBase 0 1 1 base = base := by
    change roundNat (base * 12 * 1) (12 * 1) = base
    unfold roundNat
    omega
  unfold activePeriodBase
  have hnz : ¬(monthDays = 0 ∨ monthDays + 1 - startDay = 0) := by omega
  simp only [hnz, ↓reduceIte]
  by_cases h1 : startDay = 1
  · rw [(annualCellPlan_midMonth_bounds base 0 m m startDay monthDays 1 1).2 h1 (Nat.le_refl m), hrow]
    simp [h1]
  · have hgt : 1 < startDay := by omega
    have hnotge : ¬(monthDays ≤ monthDays + 1 - startDay) := by omega
    simp only [hnotge, ↓reduceIte]
    unfold annualCellPlan annualCellParts
    simp only [Bool.false_or, Nat.lt_irrefl, decide_false, Bool.false_eq_true, ↓reduceIte, hgt, hd2, and_self]
    obtain ⟨k, hk⟩ := hmd
    have hk0 : 0 < k := by
      rcases Nat.eq_zero_or_pos k with h | h
      · subst h; simp [BudgetsWhole.monthParts] at hk
      · exact h
    have hdiv : BudgetsWhole.monthParts / monthDays = k := by
      rw [hk]; exact Nat.mul_div_cancel_left k hpos
    unfold planOf
    change _ = roundNat (base * 12 * _ * 1) _
    rw [hdiv, hk]
    have e1 : base * 12 * ((monthDays + 1 - startDay) * k) * 1 = base * (monthDays + 1 - startDay) * (12 * k) := by
      rw [Nat.mul_one]; ac_rfl
    have e2 : 12 * (monthDays * k) * 1 = monthDays * (12 * k) := by rw [Nat.mul_one]; ac_rfl
    rw [e1, e2, roundNat_scale _ _ _ (by omega)]

/-- **A pre-start transaction (`day < startDay`) never changes period spend or next-period carry.** -/
theorem activePeriodSpend_ignores_prestart (base periodDays activeDays startDay txDay amt : Nat)
    (txns : List (Nat × Nat)) (hpre : txDay < startDay) :
    activePeriodSpend startDay ((txDay, amt) :: txns) = activePeriodSpend startDay txns ∧
    activePeriodRollover base periodDays activeDays startDay ((txDay, amt) :: txns) =
      activePeriodRollover base periodDays activeDays startDay txns := by
  have hsp : activePeriodSpend startDay ((txDay, amt) :: txns) = activePeriodSpend startDay txns := by
    unfold activePeriodSpend
    have hnot : ¬(startDay ≤ txDay) := by omega
    simp [decide_eq_false hnot]
  refine ⟨hsp, ?_⟩
  unfold activePeriodRollover
  rw [hsp]

end CashFlux.BudgetMoves
