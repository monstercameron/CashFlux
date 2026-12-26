---- MODULE Budgets ----
(***************************************************************************)
(* Budget cover, move, month-close rollover, undo, and sync across two     *)
(* devices (internal/kernel/budgets, internal/budgeting,                   *)
(* internal/monthclose, internal/kernel).                                  *)
(*                                                                         *)
(* Three spending budgets share a household currency in month 0:           *)
(*   - A ("transport"): limit 4, spent 0, PaidByTransfer 2, Required 0     *)
(*   - B ("utilities"): base 3 + top-up 1 = 4, spent 0, PaidByTransfer 0,  *)
(*                      Required 2                                         *)
(*   - C ("dining"):    limit 2, spent 0, PaidByTransfer 0, Required 0     *)
(*                                                                         *)
(* Slice 2 settled semantics (internal/budgeting/committed.go,             *)
(* sourcefunds.go, transfer.go):                                           *)
(*   Remaining = Limit - Spent                                             *)
(*   Movable   = max(0, min(Remaining - PaidByTransfer, Limit - 1))        *)
(*   Kept      = min(Required, Movable)                                    *)
(*   Free      = Movable - Kept                                            *)
(*   Committed + PaidByTransfer + FreeMeter == Remaining                   *)
(*   Spent + Committed + PaidByTransfer + FreeMeter == Limit               *)
(*                                                                         *)
(* Two devices can independently Look, Cover (move money from src to dst), *)
(* Rollover (carry month-0 unfunded top-ups into month 1), Undo their last *)
(* cover, and Sync state with each other.                                  *)
(*                                                                         *)
(* Nine boolean guard constants toggle each guard off one at a time in the *)
(* corresponding Budgets.*.broken.cfg files:                               *)
(*   CheckPaidByTransfer, CheckRequired, CheckPositiveFloor,               *)
(*   CheckBalancedMove, CheckStamp, CheckRolloverNoStack,                  *)
(*   CheckRolloverOnlyTopups, CheckUndoGuard, CheckAtomicSync.             *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS
    MaxOps,
    CheckPaidByTransfer,
    CheckRequired,
    CheckPositiveFloor,
    CheckBalancedMove,
    CheckStamp,
    CheckRolloverNoStack,
    CheckRolloverOnlyTopups,
    CheckUndoGuard,
    CheckAtomicSync

Devices == {1, 2}
A == "a"
B == "b"
C == "c"
Budgets == {A, B, C}

BaseLimit      == [b \in Budgets |-> IF b = A THEN 4 ELSE IF b = B THEN 3 ELSE 2]
InitTopup      == [b \in Budgets |-> IF b = B THEN 1 ELSE 0]
Spent          == [b \in Budgets |-> 0]
Required       == [b \in Budgets |-> IF b = B THEN 2 ELSE 0]
PaidByTransfer == [b \in Budgets |-> IF b = A THEN 2 ELSE 0]
InitTotal      == (BaseLimit[A] + InitTopup[A]) + (BaseLimit[B] + InitTopup[B]) + (BaseLimit[C] + InitTopup[C])

ZeroBudgets == [b \in Budgets |-> 0]
NoReceipt == [has |-> FALSE, src |-> A, dst |-> B, beforeMove |-> ZeroBudgets, afterRev |-> ZeroBudgets]

Min(x, y) == IF x <= y THEN x ELSE y
Max(x, y) == IF x >= y THEN x ELSE y

VARIABLES
    move,             \* device -> budget -> net month-0 period move delta
    nextTopup,        \* device -> budget -> month-1 carried-forward top-up
    rev,              \* device -> budget -> revision stamp of last write
    epoch,            \* device -> monotonic commit epoch of month-0 state
    shown,            \* device -> budget -> revision stamp last seen on screen
    receipt,          \* device -> last cover receipt for Undo
    ops,              \* global monotonic write counter (bounds state space)
    staleCover,       \* ghost: a cover ran against a stale target stamp
    clobbered,        \* ghost: an undo overwrote a budget changed since receipt
    stackedRollover,  \* ghost: rollover added onto an existing month-1 top-up
    copiedMove        \* ghost: rollover copied a period-move leg into month 1

vars == <<move, nextTopup, rev, epoch, shown, receipt, ops, staleCover, clobbered, stackedRollover, copiedMove>>

Limit0(d, b) == BaseLimit[b] + InitTopup[b] + move[d][b]
Remaining0(d, b) == Limit0(d, b) - Spent[b]
TotalLimit(d) == Limit0(d, A) + Limit0(d, B) + Limit0(d, C)

\* CoverSourceFunds free amount available to move out of budget b on device d.
Free(d, b) ==
    LET lim == Limit0(d, b)
        rem == Remaining0(d, b)
        afterTransfer == IF CheckPaidByTransfer THEN rem - PaidByTransfer[b] ELSE rem
        rawMov == IF CheckPositiveFloor THEN Min(afterTransfer, lim - 1) ELSE afterTransfer
        mov == Max(0, rawMov)
        kept == IF CheckRequired THEN Min(Required[b], mov) ELSE 0
    IN mov - kept

\* Meter partition from budgeting.PartitionCommitted (Slice 2).
CommittedSeg(d, b) ==
    LET afterTransfer == Remaining0(d, b) - PaidByTransfer[b]
    IN IF afterTransfer <= 0 THEN 0 ELSE Min(Required[b], afterTransfer)

FreeMeter(d, b) ==
    LET afterTransfer == Remaining0(d, b) - PaidByTransfer[b]
    IN IF afterTransfer <= 0 THEN afterTransfer ELSE afterTransfer - CommittedSeg(d, b)

Init ==
    /\ move = [d \in Devices |-> ZeroBudgets]
    /\ nextTopup = [d \in Devices |-> ZeroBudgets]
    /\ rev = [d \in Devices |-> ZeroBudgets]
    /\ epoch = [d \in Devices |-> 0]
    /\ shown = [d \in Devices |-> ZeroBudgets]
    /\ receipt = [d \in Devices |-> NoReceipt]
    /\ ops = 0
    /\ staleCover = FALSE
    /\ clobbered = FALSE
    /\ stackedRollover = FALSE
    /\ copiedMove = FALSE

\* Device d refreshes its view of budget stamps.
Look(d) ==
    /\ ops < MaxOps
    /\ shown[d] # rev[d]
    /\ shown' = [shown EXCEPT ![d] = rev[d]]
    /\ UNCHANGED <<move, nextTopup, rev, epoch, receipt, ops, staleCover, clobbered, stackedRollover, copiedMove>>

\* Device d covers budget dst by moving amt from budget src.
Cover(d, src, dst, amt) ==
    /\ ops < MaxOps
    /\ src # dst
    /\ amt \in 1..Free(d, src)
    /\ LET stale == shown[d][dst] # rev[d][dst]
           nextOp == ops + 1
           nextMove ==
               IF CheckBalancedMove
               THEN [move[d] EXCEPT ![src] = @ - amt, ![dst] = @ + amt]
               ELSE [move[d] EXCEPT ![dst] = @ + amt]
           nextRev ==
               IF CheckBalancedMove
               THEN [rev[d] EXCEPT ![src] = nextOp, ![dst] = nextOp]
               ELSE [rev[d] EXCEPT ![dst] = nextOp]
       IN /\ CheckStamp => ~stale
          /\ ops' = nextOp
          /\ move' = [move EXCEPT ![d] = nextMove]
          /\ rev' = [rev EXCEPT ![d] = nextRev]
          /\ epoch' = [epoch EXCEPT ![d] = nextOp]
          /\ receipt' = [receipt EXCEPT ![d] = [has |-> TRUE, src |-> src, dst |-> dst, beforeMove |-> move[d], afterRev |-> nextRev]]
          /\ staleCover' = (staleCover \/ stale)
          /\ UNCHANGED <<nextTopup, shown, clobbered, stackedRollover, copiedMove>>

\* Device d runs month-close rollover (monthclose.CopyBoosts): copies month-0
\* unfunded top-ups into month 1 without stacking or copying move legs.
Rollover(d) ==
    /\ ops < MaxOps
    /\ LET carry(b) == IF CheckRolloverOnlyTopups
                       THEN InitTopup[b]
                       ELSE Max(0, InitTopup[b] + move[d][b])
           eligible(b) == carry(b) > 0 /\ (CheckRolloverNoStack => nextTopup[d][b] = 0)
           nextTop == [b \in Budgets |-> IF eligible(b) THEN nextTopup[d][b] + carry(b) ELSE nextTopup[d][b]]
           didStack == \E b \in Budgets : eligible(b) /\ nextTopup[d][b] > 0
           didCopyMove == \E b \in Budgets : eligible(b) /\ carry(b) # InitTopup[b]
       IN /\ nextTop # nextTopup[d]
          /\ ops' = ops + 1
          /\ nextTopup' = [nextTopup EXCEPT ![d] = nextTop]
          /\ stackedRollover' = (stackedRollover \/ didStack)
          /\ copiedMove' = (copiedMove \/ didCopyMove)
          /\ UNCHANGED <<move, rev, epoch, shown, receipt, staleCover, clobbered>>

\* Device d undoes its last cover receipt. kernel.Undo refuses if any record
\* written by the receipt was changed since (including by a synced edit from
\* the other device).
Undo(d) ==
    /\ ops < MaxOps
    /\ receipt[d].has
    /\ LET r == receipt[d]
           changed == rev[d][r.src] # r.afterRev[r.src] \/ rev[d][r.dst] # r.afterRev[r.dst]
           nextOp == ops + 1
           nextMove == [move[d] EXCEPT ![r.src] = r.beforeMove[r.src], ![r.dst] = r.beforeMove[r.dst]]
           nextRev == [rev[d] EXCEPT ![r.src] = nextOp, ![r.dst] = nextOp]
       IN /\ CheckUndoGuard => ~changed
          /\ ops' = nextOp
          /\ move' = [move EXCEPT ![d] = nextMove]
          /\ rev' = [rev EXCEPT ![d] = nextRev]
          /\ epoch' = [epoch EXCEPT ![d] = nextOp]
          /\ receipt' = [receipt EXCEPT ![d] = NoReceipt]
          /\ clobbered' = (clobbered \/ changed)
          /\ UNCHANGED <<nextTopup, shown, staleCover, stackedRollover, copiedMove>>

\* Device d syncs state from device e. Atomic sync takes the newer month-0
\* commit as a whole so concurrent overlapping covers never tear and break
\* conservation; month-1 rollover top-ups merge idempotently.
Sync(d, e) ==
    /\ d # e
    /\ LET nextMove ==
               IF CheckAtomicSync
               THEN IF epoch[e] > epoch[d] THEN move[e] ELSE move[d]
               ELSE [b \in Budgets |-> IF rev[e][b] > rev[d][b] THEN move[e][b] ELSE move[d][b]]
           nextRev ==
               IF CheckAtomicSync
               THEN IF epoch[e] > epoch[d] THEN rev[e] ELSE rev[d]
               ELSE [b \in Budgets |-> IF rev[e][b] > rev[d][b] THEN rev[e][b] ELSE rev[d][b]]
           nextEpoch == Max(epoch[d], epoch[e])
           nextTop == [b \in Budgets |-> Max(nextTopup[d][b], nextTopup[e][b])]
       IN /\ \/ nextMove # move[d]
             \/ nextRev # rev[d]
             \/ nextEpoch # epoch[d]
             \/ nextTop # nextTopup[d]
          /\ move' = [move EXCEPT ![d] = nextMove]
          /\ rev' = [rev EXCEPT ![d] = nextRev]
          /\ epoch' = [epoch EXCEPT ![d] = nextEpoch]
          /\ nextTopup' = [nextTopup EXCEPT ![d] = nextTop]
          /\ UNCHANGED <<shown, receipt, ops, staleCover, clobbered, stackedRollover, copiedMove>>

Next ==
    \E d \in Devices :
        \/ Look(d)
        \/ Rollover(d)
        \/ Undo(d)
        \/ \E src \in Budgets, dst \in Budgets : \E amt \in 1..Free(d, src) : Cover(d, src, dst, amt)
        \/ \E e \in Devices \ {d} : Sync(d, e)

Spec == Init /\ [][Next]_vars

----
\* Every budget keeps a positive limit (>= 1).
PositiveLimits ==
    \A d \in Devices : \A b \in Budgets : Limit0(d, b) >= 1

\* Already-paid transfer bills can never be moved out of a budget.
PaidByTransferProtected ==
    \A d \in Devices : \A b \in Budgets : Remaining0(d, b) >= PaidByTransfer[b]

\* Unpaid recurring bills due this period stay funded after PaidByTransfer.
BillsProtected ==
    \A d \in Devices : \A b \in Budgets :
        Required[b] > 0 => Remaining0(d, b) - PaidByTransfer[b] >= Required[b]

\* A cover never executes against a stale target stamp.
CoverMatchesShown == ~staleCover

\* Undoing a receipt never clobbers a newer edit (local or synced from the other device).
UndoNoClobber == ~clobbered

\* Moving money between budgets conserves the household total on every device.
TotalConserved ==
    \A d \in Devices : TotalLimit(d) = InitTotal

\* Month-close rollover never stacks onto an existing next-month top-up.
RolloverNoStack == ~stackedRollover

\* Month-close rollover copies only unfunded top-ups, never period-move legs.
RolloverNoMoves == ~copiedMove

\* Month-1 top-ups stay bounded to either 0 or the exact unfunded month-0 top-up.
RolloverExact ==
    \A d \in Devices : \A b \in Budgets : nextTopup[d][b] \in {0, InitTopup[b]}

\* Slice 2 meter partition reconciles exactly on every budget and device.
PartitionReconciles ==
    \A d \in Devices : \A b \in Budgets :
        /\ CommittedSeg(d, b) + PaidByTransfer[b] + FreeMeter(d, b) = Remaining0(d, b)
        /\ Spent[b] + CommittedSeg(d, b) + PaidByTransfer[b] + FreeMeter(d, b) = Limit0(d, b)
====
