------------------------------- MODULE Opening -------------------------------
(* What the app does by itself when it is opened, while another device may    *)
(* have done some of it: internal/routines, works.go (waits) and work.        *)
(*                                                                             *)
(* The bills of the day are booked first, and what is moved to savings is     *)
(* what they have left. Until sync has caught up, all of it waits together,   *)
(* for a while at most. The app can be closed, go offline, or see a new day   *)
(* begin at any moment.                                                        *)
EXTENDS Naturals

CONSTANTS
    Days,          \* how many days the model covers
    Patience,      \* how long the work waits for sync
    Waits,         \* the bills wait for sync at all
    AllWait,       \* what follows the bills waits together with them
    StaysWanted,   \* what waits is still wanted afterwards
    EndsOffline,   \* without a connection nothing waits
    OwnDeadline    \* a new day does not go on with what is left of the wait of the day before

VARIABLES
    day,
    sync,     \* "behind", "caught up" or "offline"
    left,     \* how much longer the work waits
    waitDay,  \* the day of that wait
    wanted,   \* there is work to do
    booked,   \* the last day whose bills are in the books
    theirs,   \* the last day whose bills another device has booked and sent
    moved,    \* the last day on which money was moved
    early,    \* money was moved before the bills of its day
    twice,    \* a bill was booked again although waiting would have shown it
    stuck     \* the work waits although nothing can come

vars == <<day, sync, left, waitDay, wanted, booked, theirs, moved, early, twice, stuck>>

Init ==
    /\ day = 1 /\ sync \in {"behind", "caught up", "offline"}
    /\ left = Patience /\ waitDay = 1 /\ wanted = TRUE
    /\ booked = 0 /\ theirs \in {0, 1} /\ moved = 0
    /\ early = FALSE /\ twice = FALSE /\ stuck = FALSE

(* The server answers at the latest when the time is over. After that a device that was not heard can have done the same, *)
(* and SyncMatches says what becomes of it. *)
Time ==
    /\ sync = "behind" /\ left > 0
    /\ left' = left - 1
    /\ UNCHANGED <<day, sync, waitDay, wanted, booked, theirs, moved, early, twice, stuck>>

CatchUp ==
    /\ sync /= "caught up"
    /\ sync' = "caught up"
    /\ booked' = IF theirs > booked THEN theirs ELSE booked
    /\ UNCHANGED <<day, left, waitDay, wanted, theirs, moved, early, twice, stuck>>

Lose ==
    /\ sync' = "offline"
    /\ UNCHANGED <<day, left, waitDay, wanted, booked, theirs, moved, early, twice, stuck>>

(* The app is closed, also while it waits, and opened again. *)
Reopen ==
    /\ sync' \in {"behind", "offline"}
    /\ left' = Patience /\ waitDay' = day /\ wanted' = TRUE
    /\ UNCHANGED <<day, booked, theirs, moved, early, twice, stuck>>

NewDay ==
    /\ day < Days
    /\ day' = day + 1
    /\ wanted' = TRUE
    /\ theirs' \in {theirs, day + 1}
    /\ sync' \in {sync, "behind"}
    /\ UNCHANGED <<left, waitDay, booked, moved, early, twice, stuck>>

(* How long is left when each day has a wait of its own: one that is over on another day begins again. *)
Due == IF waitDay /= day /\ left = 0 THEN Patience ELSE left

Remaining == IF OwnDeadline THEN Due ELSE left

MayWait == sync = "behind" \/ (sync = "offline" /\ ~EndsOffline)

Turn ==
    /\ wanted
    /\ IF Waits /\ MayWait /\ Remaining > 0
       THEN /\ left' = Remaining /\ waitDay' = day
            /\ wanted' = StaysWanted
            /\ stuck' = (stuck \/ sync = "offline")
            /\ IF AllWait THEN UNCHANGED <<moved, early>>
               ELSE moved' = day /\ early' = (early \/ booked < day)
            /\ UNCHANGED <<booked, twice>>
       ELSE /\ wanted' = FALSE
            /\ twice' = (twice \/ (sync = "behind" /\ Due > 0 /\ booked < day /\ theirs = day))
            /\ booked' = day /\ moved' = day
            /\ UNCHANGED <<left, waitDay, early, stuck>>
    /\ UNCHANGED <<day, sync, theirs>>

Next == Time \/ CatchUp \/ Lose \/ Reopen \/ NewDay \/ Turn

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
TypeOK ==
    /\ day \in 1..Days /\ left \in 0..Patience /\ waitDay \in 1..Days
    /\ booked \in 0..Days /\ moved \in 0..Days /\ theirs \in 0..Days

(* What is moved to savings is what the bills of the day have left. *)
BillsFirst == ~early

(* While another device can still be heard, nothing is done that it has done. *)
NotTwice == ~twice

(* When nothing is wanted any more, all of the day is done. *)
NoneLeftOut == ~wanted => (booked = day /\ moved = day)

(* Nothing waits for a device that cannot be heard. *)
NeverStuck == ~stuck
=============================================================================
