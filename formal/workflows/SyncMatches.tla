---- MODULE SyncMatches ----
(***************************************************************************)
(* Which payment paid a due date, when two devices without a connection    *)
(* meet (syncengine: worked_out.go, repair_history.go). It is the same for *)
(* a payment that two devices book from one line of the bank               *)
(* (booked_twice.go): there a person is who changed it after the import.   *)
(*                                                                         *)
(* A due date has one match. The app makes it with the payment that        *)
(* somebody enters or imports, or a person says it. So two devices that    *)
(* each enter a payment both make the same record, with other payments.    *)
(* One match stays: the one of a person, or else the one that was there    *)
(* first. A person is only asked when two people said different things.    *)
(* Then every command can still be undone, on either device.               *)
(*                                                                         *)
(* The history says of a command which records it made. An undo is refused *)
(* when two commands that stand say that they made the same one, for then  *)
(* nobody knows what comes back.                                           *)
(*                                                                         *)
(*   GiveWay      a match of the app gives way without a question          *)
(*   PeopleFirst  it gives way to that of a person, whoever was first      *)
(*   Forget       the command whose match gave way does not say any more   *)
(*                that it made one                                         *)
(***************************************************************************)
EXTENDS FiniteSets

CONSTANTS GiveWay, PeopleFirst, Forget

Devices == {1, 2}
None == 0

VARIABLES
    did,     \* device -> "", or who made the match in its command: "app" or "person"
    met,     \* whether the devices have met
    asked,   \* whether somebody had to choose
    pays,    \* the payment that has the match, by the device that entered it, or None
    there,   \* the payments
    says,    \* the commands whose entry says that they made the match
    undone   \* the commands that were undone

vars == <<did, met, asked, pays, there, says, undone>>

Init ==
    /\ did = [d \in Devices |-> ""] /\ met = FALSE /\ asked = FALSE
    /\ pays = None /\ there = {} /\ says = {} /\ undone = {}

Enter(d, who) ==
    /\ ~met /\ did[d] = ""
    /\ did' = [did EXCEPT ![d] = who]
    /\ UNCHANGED <<met, asked, pays, there, says, undone>>

\* The first device was there first. With a question, one command goes with its payment.
Winner == IF PeopleFirst /\ did[2] = "person" /\ did[1] = "app" THEN 2 ELSE 1
Asks == did[1] # "" /\ did[2] # "" /\ (did = [d \in Devices |-> "person"] \/ ~GiveWay)

Meet ==
    /\ ~met /\ \E d \in Devices : did[d] # ""
    /\ met' = TRUE /\ asked' = Asks
    /\ LET entered == {d \in Devices : did[d] # ""}
           first == IF Cardinality(entered) = 2 THEN Winner ELSE CHOOSE d \in entered : TRUE
       IN
       IF Asks THEN \E d \in Devices : pays' = d /\ there' = {d} /\ says' = {d}
       ELSE /\ pays' = first /\ there' = entered
            /\ says' = IF Forget THEN {first} ELSE entered
    /\ UNCHANGED <<did, undone>>

Standing == there \ undone
CanUndo(d) == d \in Standing /\ (d \in says => \A o \in Standing \ {d} : o \notin says)

Undo(d) ==
    /\ met /\ CanUndo(d)
    /\ undone' = undone \cup {d} /\ there' = there \ {d}
    /\ pays' = IF d \in says THEN None ELSE pays
    /\ UNCHANGED <<did, met, asked, says>>

Next == Meet \/ \E d \in Devices : Undo(d) \/ \E who \in {"app", "person"} : Enter(d, who)

Spec == Init /\ [][Next]_vars

----
\* Nobody is asked about what the app did by itself.
NobodyIsAsked == asked => \A d \in Devices : did[d] = "person"

\* No payment goes with a match unless a person chose so.
NoPaymentIsLost == met /\ ~asked => \A d \in Devices : did[d] # "" => d \in there \cup undone

\* What a person said stays until the payment is undone.
APersonIsRight == met /\ ~asked => \A d \in there : did[d] = "person" => pays = d

\* The match is that of a payment that is there, and it is lost only with its own payment.
TheMatchFits == pays # None => pays \in there

EveryUndoWorks == met => \A d \in Standing : CanUndo(d)
====
