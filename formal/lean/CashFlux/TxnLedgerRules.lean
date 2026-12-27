/-
SPDX-License-Identifier: MIT

Transactions ledger rules and pre-formula guards:
1. Calendar day/week sums & MoneyBack partition (`internal/kernel/transactions/calendar.go`, `answer.go`, `rows.go`):
   - `Total = In - Spent + Back` for every day and week;
   - `Spent` and `Back` are non-negative and mutually exclusive (`Spent = 0 ∨ Back = 0`);
   - Future-dated transactions, transfers, and unrated transactions contribute 0 to base sums;
   - Grouping hits by day vs by week preserves the net total.
2. Refund offer eligibility & link capping (`internal/kernel/transactions/offer.go`, `link.go`):
   - Offered refunds are on/after purchase date, same currency, unlinked, and never push total
     refunded above the original purchase amount;
   - `linkRefund` caps oversized refunds so total linked refunds never exceed the purchase.
3. Purchase group totals (`internal/kernel/transactions/details.go`):
   - Never adds amounts of different currencies together (returns `none`).
4. Booked draft signs (`internal/kernel/transactions/save.go`):
   - Inflows are positive, outflows are negative, magnitude preserved.

Go: internal/kernel/transactions/calendar.go, answer.go, rows.go, offer.go, link.go, details.go, save.go.
-/
namespace CashFlux.TxnLedgerRules

/-! ### 1. Calendar day/week sums and MoneyBack partition (`daySums`, `divide`, `summed`) -/

inductive EntryKind where
  | spent
  | income
  | moved
  | other
  deriving DecidableEq, Repr

structure Hit where
  kind : EntryKind
  amount : Int
  future : Bool
  noRate : Bool
  deriving DecidableEq, Repr

/-- What one hit contributes to `addCounted` (`answer.go:22`). -/
def countedAmt (h : Hit) : Int :=
  if h.future || h.noRate then 0
  else match h.kind with
    | .spent | .income => h.amount
    | .moved | .other => 0

def spentNet (hits : List Hit) : Int :=
  (hits.map fun h => if h.kind == .spent then countedAmt h else 0).sum

def dayIn (hits : List Hit) : Int :=
  (hits.map fun h => if h.kind == .income then countedAmt h else 0).sum

def dayTotal (hits : List Hit) : Int :=
  (hits.map countedAmt).sum

def daySpent (hits : List Hit) : Int :=
  let net := spentNet hits
  if 0 < net then 0 else -net

def dayBack (hits : List Hit) : Int :=
  let net := spentNet hits
  if 0 < net then net else 0

private theorem sum_split_kinds (hits : List Hit) :
    dayTotal hits = dayIn hits + spentNet hits := by
  induction hits with
  | nil => simp [dayTotal, dayIn, spentNet]
  | cons h rest ih =>
    simp only [dayTotal, dayIn, spentNet, List.map_cons, List.sum_cons] at ih ⊢
    rw [ih]
    cases hk : h.kind
    · simp; omega
    · simp; omega
    · have hc : countedAmt h = 0 := by unfold countedAmt; rw [hk]; split <;> rfl
      simp [hc]
    · have hc : countedAmt h = 0 := by unfold countedAmt; rw [hk]; split <;> rfl
      simp [hc]

/-- **Exact calendar day accounting identity: `In - Spent + Back = Total`.** -/
theorem daySum_conservation (hits : List Hit) :
    dayIn hits - daySpent hits + dayBack hits = dayTotal hits := by
  rw [sum_split_kinds]
  unfold daySpent dayBack
  dsimp only
  split <;> omega

/-- **`Spent` and `Back` are non-negative and mutually exclusive.** -/
theorem daySum_spent_back_exclusive (hits : List Hit) :
    0 ≤ daySpent hits ∧ 0 ≤ dayBack hits ∧ (daySpent hits = 0 ∨ dayBack hits = 0) := by
  unfold daySpent dayBack
  dsimp only
  split
  · exact ⟨by omega, by omega, Or.inl rfl⟩
  · exact ⟨by omega, by omega, Or.inr rfl⟩

/-- **Future-dated hits never change `Total`, `In`, `Spent`, or `Back`.** -/
theorem daySum_future_excluded (h : Hit) (hits : List Hit) (hf : h.future = true) :
    dayTotal (h :: hits) = dayTotal hits ∧
    dayIn (h :: hits) = dayIn hits ∧
    daySpent (h :: hits) = daySpent hits ∧
    dayBack (h :: hits) = dayBack hits := by
  have hc : countedAmt h = 0 := by simp [countedAmt, hf]
  have hs : spentNet (h :: hits) = spentNet hits := by
    simp [spentNet, hc]
  refine ⟨by simp [dayTotal, hc], by simp [dayIn, hc], ?_, ?_⟩
  · simp [daySpent, hs]
  · simp [dayBack, hs]

/-- **Transfers and unrated hits never change base-currency `Total`, `In`, `Spent`, or `Back`.** -/
theorem daySum_moved_or_unrated_excluded (h : Hit) (hits : List Hit)
    (hskip : h.kind = .moved ∨ h.kind = .other ∨ h.noRate = true) :
    dayTotal (h :: hits) = dayTotal hits ∧
    dayIn (h :: hits) = dayIn hits ∧
    daySpent (h :: hits) = daySpent hits ∧
    dayBack (h :: hits) = dayBack hits := by
  have hc : countedAmt h = 0 := by
    rcases hskip with hk | hk | hr
    · unfold countedAmt; rw [hk]; split <;> rfl
    · unfold countedAmt; rw [hk]; split <;> rfl
    · simp [countedAmt, hr]
  have hs : spentNet (h :: hits) = spentNet hits := by simp [spentNet, hc]
  refine ⟨by simp [dayTotal, hc], by simp [dayIn, hc], by simp [daySpent, hs], by simp [dayBack, hs]⟩

/-- **Splitting hits across buckets (days or weeks) preserves `dayTotal` exactly.** -/
theorem dayTotal_append (a b : List Hit) :
    dayTotal (a ++ b) = dayTotal a + dayTotal b := by
  simp [dayTotal, List.map_append, List.sum_append]

/-! ### 2. Refund offer eligibility and link cap (`canRefundWith`, `linkRefund`) -/

/-- Exact model of `(*books).canRefundWith` (`internal/kernel/transactions/offer.go:183`):
`origAmt` is the purchase amount (negative for expense), `refunded` is the sum of already-linked
refunds on that purchase, `refundAmt` is the candidate refund (positive for income). -/
def canOfferRefund (origAmt refunded refundAmt : Int)
    (origDay refundDay : Int) (sameCur alreadyLinked : Bool) : Bool :=
  if origAmt ≥ 0 || refundAmt ≤ 0 || !sameCur || alreadyLinked || refundDay < origDay then
    false
  else
    let mag := -origAmt
    let used := min refunded mag
    decide (refundAmt ≤ mag - used)

/-- Exact model of `linkRefund` capping (`internal/kernel/transactions/link.go:95-103`):
returns `none` when nothing refundable remains or inputs are invalid; otherwise returns the
capped refund amount `min refundAmt remaining`. -/
def linkRefundCap (origAmt refunded refundAmt : Int)
    (sameCur alreadyLinked : Bool) : Option Int :=
  if origAmt ≥ 0 || refundAmt ≤ 0 || !sameCur || alreadyLinked then
    none
  else
    let mag := -origAmt
    let used := max 0 (min refunded mag)
    let left := mag - used
    if left ≤ 0 then none
    else some (min refundAmt left)

/-- **An offered refund never pushes total refunded above the original purchase amount.** -/
theorem canOfferRefund_never_overrefunds (origAmt refunded refundAmt origDay refundDay : Int)
    (sameCur alreadyLinked : Bool)
    (hok : canOfferRefund origAmt refunded refundAmt origDay refundDay sameCur alreadyLinked = true) :
    refunded + refundAmt ≤ -origAmt ∧ origDay ≤ refundDay ∧ sameCur = true ∧ alreadyLinked = false := by
  unfold canOfferRefund at hok
  split at hok
  · cases hok
  · rename_i hneg
    simp only [Bool.or_eq_true, decide_eq_true_eq, Bool.not_eq_true', not_or] at hneg
    dsimp only at hok
    simp only [decide_eq_true_eq] at hok
    by_cases hle : refunded ≤ -origAmt
    · rw [Int.min_eq_left hle] at hok
      exact ⟨by omega, by omega, by cases sameCur <;> simp_all, by cases alreadyLinked <;> simp_all⟩
    · rw [Int.min_eq_right (by omega)] at hok
      omega

/-- **A linked refund (even when the incoming credit exceeds the purchase) never exceeds what
remains refundable on the purchase.** -/
theorem linkRefundCap_within_original (origAmt refunded refundAmt cap : Int)
    (sameCur alreadyLinked : Bool)
    (h : linkRefundCap origAmt refunded refundAmt sameCur alreadyLinked = some cap) :
    0 < cap ∧ cap ≤ refundAmt ∧ max 0 (min refunded (-origAmt)) + cap ≤ -origAmt := by
  unfold linkRefundCap at h
  split at h
  · cases h
  · rename_i hneg
    dsimp only at h
    split at h
    · cases h
    · injection h with hcap
      simp only [Bool.or_eq_true, decide_eq_true_eq, Bool.not_eq_true', not_or] at hneg
      omega

/-! ### 3. Purchase group totals (`groupTotal`) -/

/-- Exact model of `(*books).groupTotal` (`internal/kernel/transactions/details.go:299`):
sums amounts when all members share one currency; returns `none` when empty or mixed currencies. -/
def groupTotal : List (Nat × Int) → Option Int
  | [] => none
  | (c0, a0) :: rest =>
    if rest.all (fun p => p.1 == c0) then
      some (a0 + (rest.map Prod.snd).sum)
    else
      none

/-- **`groupTotal` never mixes currencies and equals the exact sum when currencies match.** -/
theorem groupTotal_same_currency (items : List (Nat × Int)) (tot : Int)
    (h : groupTotal items = some tot) :
    ∃ c0, (∀ p ∈ items, p.1 = c0) ∧ tot = (items.map Prod.snd).sum := by
  cases items with
  | nil => simp [groupTotal] at h
  | cons p0 rest =>
    rcases p0 with ⟨c0, a0⟩
    unfold groupTotal at h
    dsimp only at h
    by_cases hall : rest.all (fun p => p.1 == c0) = true
    · simp only [hall, ↓reduceIte, Option.some.injEq] at h
      refine ⟨c0, ?_, ?_⟩
      · intro p hp
        rcases List.mem_cons.mp hp with rfl | hmem
        · rfl
        · have := List.all_eq_true.mp hall p hmem
          simpa using this
      · simp [h]
    · simp [hall] at h

/-! ### 4. Draft booked sign (`Draft.signed`) -/

def draftSigned (comesIn : Bool) (amt : Int) : Int :=
  if comesIn then amt else -amt

/-- **Positive draft amounts book positive for inflows, negative for outflows, with exact magnitude.** -/
theorem draftSigned_spec (comesIn : Bool) (amt : Int) (hpos : 0 < amt) :
    (comesIn = true → 0 < draftSigned comesIn amt) ∧
    (comesIn = false → draftSigned comesIn amt < 0) ∧
    (draftSigned comesIn amt).natAbs = amt.natAbs := by
  cases comesIn <;> simp [draftSigned] <;> omega

end CashFlux.TxnLedgerRules
