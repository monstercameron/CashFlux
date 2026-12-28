---- MODULE Budgets ----
(***************************************************************************)
(* Budget cover, move, month-close rollover, undo, and real server sync    *)
(* across two devices (internal/kernel/budgets, internal/budgeting,        *)
(* internal/monthclose, internal/syncengine, internal/kernel).             *)
(*                                                                         *)
(* Three spending budgets share a household currency in month 0:           *)
(*   - A ("transport"): limit 4, spent 0, PaidByTransfer 2, Required 0     *)
(*   - B ("utilities"): base 3 + top-up 1 = 4, spent 0, PaidByTransfer 0,  *)
(*                      Required 2                                         *)
(*   - C ("dining"):    limit 2, spent 0, PaidByTransfer 0, Required 0     *)
(* A fourth one is over (limit 1, spent 2) and takes part in no cover: it  *)
(* only counts when month 0 ends.                                          *)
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
(* cover, and Sync through a shared server following syncengine's real     *)
(* protocol:                                                               *)
(*   - SyncClean: auto-merge when local pending and server changes are     *)
(*     disjoint (ReconcileBatches finds no colliding keys).                *)
(*   - SyncConflict: pause in conflict when local and server changes       *)
(*     overlap on any budget (never silently overwrite).                   *)
(*   - Resolve: user chooses "here" (ResolveKeepLocal), "server"           *)
(*     (ResolveUseServer), or "combine_local"/"combine_server"             *)
(*     (MergeDatasets + keepWhole taking coupled batches as a whole).      *)
(*                                                                         *)
(* Fourteen boolean guard constants toggle each guard off one at a time in *)
(* the corresponding Budgets.*.broken.cfg files:                           *)
(*   CheckPaidByTransfer, CheckRequired, CheckPositiveFloor,               *)
(*   CheckBalancedMove, CheckStamp, CheckRolloverNoStack,                  *)
(*   CheckRolloverOnlyTopups, CheckUndoGuard, CheckAtomicSync,             *)
(*   CheckCarryPaidByTransfer, CheckCarrySkipSaving,                       *)
(*   CheckCarrySkipTracking, CheckCarryNoUnfundedTopups,                   *)
(*   CheckCarryNetsOver.                                                   *)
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
    CheckAtomicSync,
    CheckCarryPaidByTransfer,
    CheckCarrySkipSaving,
    CheckCarrySkipTracking,
    CheckCarryNoUnfundedTopups,
    CheckCarryNetsOver

Devices == {1, 2}
A == "a"
B == "b"
C == "c"
Budgets == {A, B, C}
Choices == {"here", "server", "combine_local", "combine_server"}

BaseLimit      == [b \in Budgets |-> IF b = A THEN 4 ELSE IF b = B THEN 3 ELSE 2]
InitTopup      == [b \in Budgets |-> IF b = B THEN 1 ELSE 0]
Spent          == [b \in Budgets |-> 0]
Required       == [b \in Budgets |-> IF b = B THEN 2 ELSE 0]
PaidByTransfer == [b \in Budgets |-> IF b = A THEN 2 ELSE 0]
InitTotal      == (BaseLimit[A] + InitTopup[A]) + (BaseLimit[B] + InitTopup[B]) + (BaseLimit[C] + InitTopup[C])
SavingLimit    == 2
TrackingLimit  == 2
OverLimit      == 1
OverSpent      == 2
FundedCarryTotal ==
    (BaseLimit[A] + BaseLimit[B] + BaseLimit[C])
    - (Spent[A] + Spent[B] + Spent[C])
    - (PaidByTransfer[A] + PaidByTransfer[B] + PaidByTransfer[C])
    + (OverLimit - OverSpent)

ZeroBudgets == [b \in Budgets |-> 0]
NoReceipt == [has |-> FALSE, src |-> A, dst |-> B, beforeMove |-> ZeroBudgets, afterRev |-> ZeroBudgets]
NoCarry == [done |-> FALSE, fromA |-> 0, fromB |-> 0, fromC |-> 0, fromSav |-> 0, fromTrk |-> 0, total |-> 0, moveA |-> 0, moveB |-> 0]

Min(x, y) == IF x <= y THEN x ELSE y
Max(x, y) == IF x >= y THEN x ELSE y

VARIABLES
    move,             \* device -> budget -> net month-0 period move delta
    nextTopup,        \* device -> budget -> month-1 carried-forward top-up
    rev,              \* device -> budget -> revision stamp of last write
    shown,            \* device -> budget -> revision stamp last seen on screen
    receipt,          \* device -> last cover receipt for Undo
    carried,          \* device -> month-0 leftover carried into month 1
    pending,          \* device -> subset of Budgets modified locally since last sync
    conflict,         \* device -> whether paused in a sync conflict awaiting Resolve
    srvMove,          \* server -> budget -> net month-0 period move delta
    srvTopup,         \* server -> budget -> month-1 carried-forward top-up
    srvRev,           \* server -> budget -> revision stamp of last write
    baseRev,          \* device -> server's srvRev as of device's last sync
    ops,              \* global monotonic write counter (bounds state space)
    staleCover,       \* ghost: a cover ran against a stale target stamp
    clobbered,        \* ghost: an undo overwrote a budget changed since receipt
    stackedRollover,  \* ghost: rollover added onto an existing month-1 top-up
    copiedMove        \* ghost: rollover copied a period-move leg into month 1

vars == <<move, nextTopup, rev, shown, receipt, carried, pending, conflict, srvMove, srvTopup, srvRev, baseRev, ops, staleCover, clobbered, stackedRollover, copiedMove>>

Limit0(d, b) == BaseLimit[b] + InitTopup[b] + move[d][b]
Remaining0(d, b) == Limit0(d, b) - Spent[b]
TotalLimit(d) == Limit0(d, A) + Limit0(d, B) + Limit0(d, C)
SrvTotalLimit == (BaseLimit[A] + InitTopup[A] + srvMove[A]) + (BaseLimit[B] + InitTopup[B] + srvMove[B]) + (BaseLimit[C] + InitTopup[C] + srvMove[C])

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

\* Pooled leftover carried from ended month 0 into month 1 (picture.monthEnd in
\* internal/kernel/budgets/together.go): subtracts PaidByTransfer for ended periods,
\* skips saving and tracking-only budgets, and excludes unfunded PeriodTopups. What one
\* budget is over is taken off the others, and together it is never less than nothing.
CarriedBudget(d, b) ==
    LET funded == BaseLimit[b] + move[d][b] + IF CheckCarryNoUnfundedTopups THEN 0 ELSE InitTopup[b]
        rem == funded - Spent[b]
        left == IF CheckCarryPaidByTransfer THEN rem - PaidByTransfer[b] ELSE rem
    IN left

CarriedSaving == IF CheckCarrySkipSaving THEN 0 ELSE SavingLimit
CarriedTracking == IF CheckCarrySkipTracking THEN 0 ELSE TrackingLimit

CarriedOver == IF CheckCarryNetsOver THEN OverLimit - OverSpent ELSE Max(0, OverLimit - OverSpent)

CarriedIn(d) ==
    Max(0, CarriedBudget(d, A) + CarriedBudget(d, B) + CarriedBudget(d, C) + CarriedOver + CarriedSaving + CarriedTracking)

SrvChanged(d) == {b \in Budgets : srvRev[b] # baseRev[d][b]}

Init ==
    /\ move = [d \in Devices |-> ZeroBudgets]
    /\ nextTopup = [d \in Devices |-> ZeroBudgets]
    /\ rev = [d \in Devices |-> ZeroBudgets]
    /\ shown = [d \in Devices |-> ZeroBudgets]
    /\ receipt = [d \in Devices |-> NoReceipt]
    /\ carried = [d \in Devices |-> NoCarry]
    /\ pending = [d \in Devices |-> {}]
    /\ conflict = [d \in Devices |-> FALSE]
    /\ srvMove = ZeroBudgets
    /\ srvTopup = ZeroBudgets
    /\ srvRev = ZeroBudgets
    /\ baseRev = [d \in Devices |-> ZeroBudgets]
    /\ ops = 0
    /\ staleCover = FALSE
    /\ clobbered = FALSE
    /\ stackedRollover = FALSE
    /\ copiedMove = FALSE

\* Device d refreshes its view of budget stamps.
Look(d) ==
    /\ ~conflict[d]
    /\ ops < MaxOps
    /\ shown[d] # rev[d]
    /\ shown' = [shown EXCEPT ![d] = rev[d]]
    /\ UNCHANGED <<move, nextTopup, rev, receipt, carried, pending, conflict, srvMove, srvTopup, srvRev, baseRev, ops, staleCover, clobbered, stackedRollover, copiedMove>>

\* Device d covers budget dst by moving amt from budget src.
Cover(d, src, dst, amt) ==
    /\ ~conflict[d]
    /\ ops < MaxOps
    /\ src # dst
    /\ amt \in 1..Free(d, src)
    /\ LET stale == shown[d][dst] # rev[d][dst]
           nextOp == ops + 1
           touched == IF CheckBalancedMove THEN {src, dst} ELSE {dst}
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
          /\ pending' = [pending EXCEPT ![d] = @ \cup touched]
          /\ receipt' = [receipt EXCEPT ![d] = [has |-> TRUE, src |-> src, dst |-> dst, beforeMove |-> move[d], afterRev |-> nextRev]]
          /\ staleCover' = (staleCover \/ stale)
          /\ UNCHANGED <<nextTopup, shown, carried, conflict, srvMove, srvTopup, srvRev, baseRev, clobbered, stackedRollover, copiedMove>>

\* Device d runs month-close rollover (monthclose.CopyBoosts): copies month-0
\* unfunded top-ups into month 1 without stacking or copying move legs.
Rollover(d) ==
    /\ ~conflict[d]
    /\ ops < MaxOps
    /\ LET carry(b) == IF CheckRolloverOnlyTopups
                       THEN InitTopup[b]
                       ELSE Max(0, InitTopup[b] + move[d][b])
           eligible(b) == carry(b) > 0 /\ (CheckRolloverNoStack => nextTopup[d][b] = 0)
           nextTop == [b \in Budgets |-> IF eligible(b) THEN nextTopup[d][b] + carry(b) ELSE nextTopup[d][b]]
           touched == {b \in Budgets : nextTop[b] # nextTopup[d][b]}
           nextOp == ops + 1
           nextRev == [b \in Budgets |-> IF b \in touched THEN nextOp ELSE rev[d][b]]
           didStack == \E b \in Budgets : eligible(b) /\ nextTopup[d][b] > 0
           didCopyMove == \E b \in Budgets : eligible(b) /\ carry(b) # InitTopup[b]
       IN /\ touched # {}
          /\ ops' = nextOp
          /\ nextTopup' = [nextTopup EXCEPT ![d] = nextTop]
          /\ rev' = [rev EXCEPT ![d] = nextRev]
          /\ pending' = [pending EXCEPT ![d] = @ \cup touched]
          /\ stackedRollover' = (stackedRollover \/ didStack)
          /\ copiedMove' = (copiedMove \/ didCopyMove)
          /\ UNCHANGED <<move, shown, receipt, carried, conflict, srvMove, srvTopup, srvRev, baseRev, staleCover, clobbered>>

\* Device d undoes its last cover receipt. kernel.Undo refuses if any record
\* written by the receipt was changed since (including by a synced edit from
\* the other device).
Undo(d) ==
    /\ ~conflict[d]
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
          /\ pending' = [pending EXCEPT ![d] = @ \cup {r.src, r.dst}]
          /\ receipt' = [receipt EXCEPT ![d] = NoReceipt]
          /\ clobbered' = (clobbered \/ changed)
          /\ UNCHANGED <<nextTopup, shown, carried, conflict, srvMove, srvTopup, srvRev, baseRev, staleCover, stackedRollover, copiedMove>>

\* Device d syncs cleanly with the server when local pending changes and
\* remote server changes touch disjoint budgets (ReconcileBatches auto-merge).
SyncClean(d) ==
    /\ ~conflict[d]
    /\ LET locChanged == pending[d]
           srvCh == SrvChanged(d)
           mergedMove == [b \in Budgets |-> IF b \in locChanged THEN move[d][b] ELSE srvMove[b]]
           mergedTop  == [b \in Budgets |-> IF b \in locChanged THEN nextTopup[d][b] ELSE srvTopup[b]]
           mergedRev  == [b \in Budgets |-> IF b \in locChanged THEN rev[d][b] ELSE srvRev[b]]
       IN /\ locChanged \cap srvCh = {}
          /\ (locChanged # {} \/ srvCh # {})
          /\ move' = [move EXCEPT ![d] = mergedMove]
          /\ nextTopup' = [nextTopup EXCEPT ![d] = mergedTop]
          /\ rev' = [rev EXCEPT ![d] = mergedRev]
          /\ pending' = [pending EXCEPT ![d] = {}]
          /\ srvMove' = mergedMove
          /\ srvTopup' = mergedTop
          /\ srvRev' = mergedRev
          /\ baseRev' = [baseRev EXCEPT ![d] = mergedRev]
          /\ UNCHANGED <<shown, receipt, carried, conflict, ops, staleCover, clobbered, stackedRollover, copiedMove>>

\* Device d detects overlapping local and server edits and pauses in conflict
\* without overwriting either copy.
SyncConflict(d) ==
    /\ ~conflict[d]
    /\ pending[d] \cap SrvChanged(d) # {}
    /\ conflict' = [conflict EXCEPT ![d] = TRUE]
    /\ UNCHANGED <<move, nextTopup, rev, shown, receipt, carried, pending, srvMove, srvTopup, srvRev, baseRev, ops, staleCover, clobbered, stackedRollover, copiedMove>>

\* User settles device d's conflict by choosing "here" (ResolveKeepLocal),
\* "server" (ResolveUseServer), or "combine_local"/"combine_server"
\* (MergeDatasets + keepWhole). With CheckAtomicSync = TRUE, colliding coupled
\* batches are taken as a whole from the preferred side; with FALSE, combine
\* decides record by record and breaks TotalConserved.
Resolve(d, choice) ==
    /\ conflict[d]
    /\ choice \in Choices
    /\ LET locChanged == pending[d]
           srvCh == SrvChanged(d)
           colliding == locChanged \cap srvCh
           whole == locChanged \cup srvCh
           takeLocal(b) ==
               CASE choice = "here" -> TRUE
                 [] choice = "server" -> FALSE
                 [] choice = "combine_local" ->
                      IF CheckAtomicSync THEN b \in whole ELSE b \in locChanged
                 [] choice = "combine_server" ->
                      IF CheckAtomicSync THEN FALSE ELSE b \in (locChanged \ colliding)
           mergedMove == [b \in Budgets |-> IF takeLocal(b) THEN move[d][b] ELSE srvMove[b]]
           mergedTop  == [b \in Budgets |-> IF takeLocal(b) THEN nextTopup[d][b] ELSE srvTopup[b]]
           mergedRev  == [b \in Budgets |-> IF takeLocal(b) THEN rev[d][b] ELSE srvRev[b]]
           publishes  == choice # "server"
       IN /\ move' = [move EXCEPT ![d] = mergedMove]
          /\ nextTopup' = [nextTopup EXCEPT ![d] = mergedTop]
          /\ rev' = [rev EXCEPT ![d] = mergedRev]
          /\ pending' = [pending EXCEPT ![d] = {}]
          /\ conflict' = [conflict EXCEPT ![d] = FALSE]
          /\ srvMove' = IF publishes THEN mergedMove ELSE srvMove
          /\ srvTopup' = IF publishes THEN mergedTop ELSE srvTopup
          /\ srvRev' = IF publishes THEN mergedRev ELSE srvRev
          /\ baseRev' = [baseRev EXCEPT ![d] = mergedRev]
          /\ UNCHANGED <<shown, receipt, carried, ops, staleCover, clobbered, stackedRollover, copiedMove>>

\* Month 0 ends on device d and pooled leftover is carried into month 1
\* (picture.carriedIn in internal/kernel/budgets/totals.go):
\* subtracts PaidByTransfer for ended periods, skips saving and tracking-only
\* budgets, and leaves out unfunded PeriodTopups.
CarryLeftover(d) ==
    /\ ~conflict[d]
    /\ ~carried[d].done
    /\ ops < MaxOps
    /\ LET fA == CarriedBudget(d, A)
           fB == CarriedBudget(d, B)
           fC == CarriedBudget(d, C)
           fS == CarriedSaving
           fT == CarriedTracking
       IN /\ carried' = [carried EXCEPT ![d] = [
               done    |-> TRUE,
               fromA   |-> fA,
               fromB   |-> fB,
               fromC   |-> fC,
               fromSav |-> fS,
               fromTrk |-> fT,
               total   |-> CarriedIn(d),
               moveA   |-> move[d][A],
               moveB   |-> move[d][B]
             ]]
          /\ ops' = ops + 1
          /\ UNCHANGED <<move, nextTopup, rev, shown, receipt, pending, conflict, srvMove, srvTopup, srvRev, baseRev, staleCover, clobbered, stackedRollover, copiedMove>>

Next ==
    \E d \in Devices :
        \/ Look(d)
        \/ Rollover(d)
        \/ CarryLeftover(d)
        \/ Undo(d)
        \/ \E src \in Budgets, dst \in Budgets : \E amt \in 1..Free(d, src) : Cover(d, src, dst, amt)
        \/ SyncClean(d)
        \/ SyncConflict(d)
        \/ \E c \in Choices : Resolve(d, c)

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

\* Moving money between budgets conserves the household total on every device and on the server.
TotalConserved ==
    /\ \A d \in Devices : TotalLimit(d) = InitTotal
    /\ SrvTotalLimit = InitTotal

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

\* Bills paid by transfer in an ended period are subtracted from the leftover carried into month 1.
CarrySubtractedTransfer ==
    \A d \in Devices :
        carried[d].done =>
            carried[d].fromA <= Max(0, BaseLimit[A] + InitTopup[A] + carried[d].moveA - Spent[A] - PaidByTransfer[A])

\* Saving budgets never carry leftover into next month's spending pool.
CarrySkipsSaving ==
    \A d \in Devices : carried[d].done => carried[d].fromSav = 0

\* Tracking-only budgets never carry leftover into next month's spending pool.
CarrySkipsTracking ==
    \A d \in Devices : carried[d].done => carried[d].fromTrk = 0

\* Unfunded period top-ups never inflate the leftover carried into next month's pool.
CarryNoUnfundedTopups ==
    \A d \in Devices :
        carried[d].done =>
            carried[d].fromB <= Max(0, BaseLimit[B] + carried[d].moveB - Spent[B])

\* Total carried-in leftover across all budgets equals the exact funded leftover,
\* what one is over included, conserved across moves, undo, rollover, and sync.
CarryConserved ==
    \A d \in Devices : carried[d].done => carried[d].total = FundedCarryTotal
====
