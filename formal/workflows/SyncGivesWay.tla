---- MODULE SyncGivesWay ----
(***************************************************************************)
(* A bill that one device booked, and that somebody paid by hand on        *)
(* another one (syncengine: give_way.go).                                  *)
(*                                                                         *)
(* On one device a payment that somebody entered is found, and the app     *)
(* does not book the bill any more. Two devices only see that when they    *)
(* meet. What the app booked by itself then gives way, whichever of the    *)
(* two came to the server first. What people did stays: when somebody      *)
(* pressed Pay and somebody else entered the payment, both are there, and  *)
(* only people can say whether it was paid twice. Everybody is told.       *)
(*                                                                         *)
(* A booking has the same id on every device, so that two of them are one. *)
(* It is one of a person when Pay was pressed on any of them, also when    *)
(* that of the app came to the server first and the command of the person  *)
(* is no longer in the history (noteOf), and also when that of the         *)
(* app gave way before (pressedSince).                                     *)
(*                                                                         *)
(* GivesWay, AlsoTheirs, PeopleStay, Remembers and Tells switch the guards *)
(* off one at a time.                                                      *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS Devices, Dates, MostSteps, GivesWay, AlsoTheirs, PeopleStay, Remembers, Tells

App(due) == <<due, "app", 0>>
Pay(due) == <<due, "pay", 0>>
Typed(due, d) == <<due, "typed", d>>

VARIABLES
    has,    \* device -> its payments
    unsent, \* device -> those of them that the server does not have
    server, \* the payments there
    said,   \* the due dates of which the history says that two devices paid them
    told,   \* device -> the due dates of which its page says so
    did,    \* device -> what people did on it
    lost,   \* device -> the due dates of which a sync took a payment away there
    steps

vars == <<has, unsent, server, said, told, did, lost, steps>>

Init ==
    /\ has = [d \in Devices |-> {}] /\ unsent = [d \in Devices |-> {}] /\ server = {} /\ said = {}
    /\ told = [d \in Devices |-> {}] /\ did = [d \in Devices |-> {}] /\ lost = [d \in Devices |-> {}] /\ steps = 0

Of(rows, due) == {r \in rows : r[1] = due}
IsTyped(r) == r[2] = "typed"
Entered(rows, due) == {r \in Of(rows, due) : IsTyped(r)}
Booked(rows, due) == Of(rows, due) \ Entered(rows, due)

\* A device adds a payment for a due date that nobody paid there. A person or the app does it.
Adds(d, row, person) ==
    /\ steps < MostSteps /\ Of(has[d], row[1]) = {}
    /\ steps' = steps + 1
    /\ has' = [has EXCEPT ![d] = @ \cup {row}] /\ unsent' = [unsent EXCEPT ![d] = @ \cup {row}]
    /\ did' = IF person THEN [did EXCEPT ![d] = @ \cup {row}] ELSE did
    /\ UNCHANGED <<server, said, told, lost>>

\* A booking that is there twice is there once, and is one of a person when one of the two is. Without Remembers it is
\* the one that came to the server first.
AsOne(first, second) ==
    IF Remembers THEN {r \in first \cup second : ~(r[2] = "app" /\ Pay(r[1]) \in first \cup second)}
    ELSE first \cup {r \in second : IsTyped(r) \/ Booked(first, r[1]) = {}}

Sync(d) ==
    LET both == AsOne(server, unsent[d])
        \* Two sides paid it: one has a booking that the other did not know, and the other entered it.
        twice == {due \in Dates : Booked(both, due) # {} /\ Entered(both, due) # {}}
        goes == {r \in both : /\ GivesWay /\ r[1] \in twice /\ ~IsTyped(r)
                              /\ (r[2] = "app" \/ ~PeopleStay)
                              /\ (AlsoTheirs \/ r \in unsent[d])}
        now == both \ goes
        news == {due \in twice : Of(unsent[d], due) # {}}
    IN /\ has' = [has EXCEPT ![d] = now]
       /\ unsent' = [unsent EXCEPT ![d] = {}]
       /\ server' = now
       /\ said' = said \cup news
       /\ told' = [told EXCEPT ![d] = @ \cup (IF Tells THEN said \cup news ELSE {})]
       /\ lost' = [lost EXCEPT ![d] = @ \cup {due \in Dates : Of(has[d], due) # {} /\ Booked(has[d], due) # {} /\ Booked(now, due) = {}}]
       /\ UNCHANGED <<did, steps>>

Next == \E d \in Devices :
    \/ Sync(d)
    \/ \E due \in Dates : Adds(d, App(due), FALSE) \/ Adds(d, Pay(due), TRUE) \/ Adds(d, Typed(due, d), TRUE)
Spec == Init /\ [][Next]_vars

----
Met(d) == unsent[d] = {} /\ has[d] = server

\* What the app booked by itself is never next to a payment that somebody entered.
OnlyOnce == \A due \in Dates : Entered(server, due) # {} => App(due) \notin server
\* Nobody loses a payment that they made.
PeoplesStay == \A d \in Devices : did[d] \subseteq has[d]
\* A due date that was paid stays paid.
StaysPaid == \A due \in Dates : (\E d \in Devices : Met(d) /\ Of(did[d], due) # {}) => Of(server, due) # {}
\* Whoever has two payments for a due date, or lost the one of the app, was told.
IsTold == \A d \in Devices :
    /\ lost[d] \subseteq told[d]
    /\ \A due \in Dates : Met(d) /\ Entered(has[d], due) # {} /\ Booked(has[d], due) # {} => due \in told[d]
\* Devices that have everything have the same.
Same == \A d, e \in Devices : Met(d) /\ Met(e) => has[d] = has[e]
====
