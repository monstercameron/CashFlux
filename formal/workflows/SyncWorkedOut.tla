---- MODULE SyncWorkedOut ----
(***************************************************************************)
(* What the app works out by itself, when two devices without a connection *)
(* meet (syncengine: worked_out.go, replay.go, repair_loans.go; the Undo   *)
(* is bookShares of internal/kernel/loans).                                *)
(*                                                                         *)
(* Each month with a payment has one entry of interest, which counts what  *)
(* was paid in the months before. So a payment changes the entries of all  *)
(* later months, and two devices that each pay write the same entries      *)
(* with other amounts. Nobody has to choose between them, no payment goes  *)
(* with them, and after the sync they are what all payments make. What a   *)
(* person wrote into an entry stays. After the sync somebody can take a    *)
(* step back on either device, and that counts what the sync brought.      *)
(* formal/goals/Meeting.tla says the same of the money of goals.           *)
(*                                                                         *)
(* NobodyAsks, WorkOutAgain, LaterMonths, Release, PeopleFirst and         *)
(* UndoCounts switch the guards off one at a time.                         *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets, TLC

CONSTANTS LastMonth, MostSteps,
          NobodyAsks, WorkOutAgain, LaterMonths, Release, PeopleFirst, UndoCounts

Devices == {1, 2}
Months == 1..LastMonth
None == -1
ByHand == 90                    \* what a person writes; no payment makes it
Owed == 10                      \* before the first month

VARIABLES
    has,    \* device -> payments <<month, who>>, the interest of each month, and what a person wrote there
    did,    \* device -> its commands: what it was, and the book before and after it
    met,    \* the book after the sync, or <<>>
    undone  \* whether somebody took a step back after the sync

vars == <<has, did, met, undone>>

PaidIn(pays, m) == \E p \in pays : p[1] = m
Interest(pays, m) == IF PaidIn(pays, m) THEN Owed - Cardinality({p \in pays : p[1] < m}) ELSE None
\* The interest that belongs to payments, and to what people wrote.
Right(pays, hand) == [m \in Months |-> IF hand[m] # None THEN hand[m] ELSE Interest(pays, m)]

NoHand == [m \in Months |-> None]
Start == [pays |-> {<<1, 0>>, <<2, 0>>}, hand |-> NoHand, int |-> Right({<<1, 0>>, <<2, 0>>}, NoHand)]

Init == has = [d \in Devices |-> Start] /\ did = [d \in Devices |-> <<>>] /\ met = <<>> /\ undone = FALSE

Act(d, next) ==
    /\ met = <<>> /\ Len(did[d]) < MostSteps
    /\ has' = [has EXCEPT ![d] = next]
    /\ did' = [did EXCEPT ![d] = Append(@, [before |-> has[d], after |-> next])]
    /\ UNCHANGED <<met, undone>>

With(b, pays) == [b EXCEPT !.pays = pays, !.int = Right(pays, b.hand)]
Pay(d, m) == <<m, d>> \notin has[d].pays /\ Act(d, With(has[d], has[d].pays \cup {<<m, d>>}))
\* Two devices that remove the same payment do one thing.
Remove(d, p) == p \in has[d].pays /\ Act(d, With(has[d], has[d].pays \ {p}))
Write(d, m) ==
    /\ has[d].int[m] # None /\ has[d].hand[m] = None /\ has[3 - d].hand[m] = None
    /\ Act(d, [has[d] EXCEPT !.hand[m] = ByHand, !.int[m] = ByHand])

\* What both have together, before anything is worked out.
Payments == {p \in has[1].pays \cup has[2].pays : p \in Start.pays => p \in has[1].pays /\ p \in has[2].pays}
Hands == [m \in Months |-> IF has[1].hand[m] # None THEN has[1].hand[m] ELSE has[2].hand[m]]
Colliding == {m \in Months : /\ has[1].int[m] # has[2].int[m] /\ has[1].int[m] # Start.int[m] /\ has[2].int[m] # Start.int[m]
                             /\ Hands[m] = None}
\* A record that only the first device changed is its, and the others are those of the second one.
Records == [m \in Months |-> IF has[1].hand[m] # None \/ (has[2].hand[m] = None /\ has[2].int[m] = Start.int[m])
                             THEN has[1].int[m] ELSE has[2].int[m]]
\* Months in which a payment is not the same on both devices.
Touched == {m \in Months : {p \in has[1].pays : p[1] = m} # {p \in has[2].pays : p[1] = m}}

WorkedOut(pays) ==
    LET right == Right(pays, IF PeopleFirst THEN Hands ELSE NoHand) IN
    [m \in Months |->
        IF ~WorkOutAgain \/ (~LaterMonths /\ m \notin Touched) \/ (~Release /\ ~PaidIn(pays, m)) THEN Records[m] ELSE right[m]]

Meet ==
    /\ met = <<>>
    /\ LET asked == ~NobodyAsks /\ Colliding # {}
           \* Somebody has to choose, and what collides takes the whole command with it.
           pays == IF asked THEN Payments \ {p \in Payments : p[2] = 1} ELSE Payments
       IN met' = <<[pays |-> pays, hand |-> Hands, int |-> WorkedOut(pays)]>>
    /\ UNCHANGED <<has, did, undone>>

\* The last step of a device is taken back after the sync. What another step made of the same record stays.
Undo(d) ==
    /\ met # <<>> /\ ~undone /\ did[d] # <<>> /\ undone' = TRUE
    /\ LET one == did[d][Len(did[d])]
           added == one.after.pays \ one.before.pays
           gone == one.before.pays \ one.after.pays
           b == met[1]
           pays == (b.pays \ added) \cup gone
           hand == [m \in Months |-> IF one.before.hand[m] # one.after.hand[m] THEN one.before.hand[m] ELSE b.hand[m]]
           back == [m \in Months |-> IF one.before.int[m] # one.after.int[m] THEN one.before.int[m] ELSE b.int[m]]
       IN met' = <<[pays |-> pays, hand |-> hand, int |-> IF UndoCounts THEN Right(pays, hand) ELSE back]>>
    /\ UNCHANGED <<has, did>>

Next ==
    \/ Meet
    \/ \E d \in Devices : Undo(d)
    \/ \E d \in Devices, m \in Months : Pay(d, m) \/ Write(d, m)
    \/ \E d \in Devices : \E p \in Start.pays \cup {<<m, d>> : m \in Months} : Remove(d, p)

Spec == Init /\ [][Next]_vars

\* No payment is lost because of an entry that the app wrote next to it, and none is there twice.
PaymentsStay == met = <<>> \/ undone \/ met[1].pays = Payments
\* Every month has the interest that all payments make, or what a person wrote.
InterestFits == met = <<>> \/ met[1].int = Right(met[1].pays, met[1].hand)
\* What a person wrote is there on both devices.
PeopleStay == met = <<>> \/ undone \/ \A d \in Devices, m \in Months : has[d].hand[m] # None => met[1].int[m] = has[d].hand[m]
====
