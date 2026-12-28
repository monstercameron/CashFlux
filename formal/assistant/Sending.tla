---- MODULE Sending ----
(***************************************************************************)
(* Requests to an AI service under a monthly limit (send.go, ask.go and    *)
(* cost.go in internal/kernel/assistant).                                  *)
(*                                                                         *)
(* A request is noted in one commit, made outside, and booked in another.  *)
(* In between, another page can send too, the app can be closed so that    *)
(* the answer never comes, somebody can remove the conversation, and a     *)
(* request without an answer is given up on after a while.                 *)
(*                                                                         *)
(* Keep counts what is on its way against the limit. Consent makes one     *)
(* only for data that a person looked at as it is now. A conversation that *)
(* was agreed to needs no new look for the kinds of data that were named   *)
(* before; that part is in send.go and its tests only. Settle books what   *)
(* goes away before its answer came. Once ignores an answer to a request   *)
(* that is not open any more.                                              *)
(***************************************************************************)
EXTENDS Integers

CONSTANTS Messages, Limit, Most, Keep, Consent, Settle, Once

Costs == 1..Most

VARIABLES
    message, \* message -> what stands in the record
    asked,   \* message -> the cost of its request at the service, 0 when none was made
    booked,  \* what the record says was spent
    data,    \* the version of the household's data
    shown,   \* message -> the version a person agreed to send, 0 for none
    blind    \* ghost: something was sent that nobody had looked at

vars == <<message, asked, booked, data, shown, blind>>

Init ==
    /\ message = [m \in Messages |-> "waits"]
    /\ asked = [m \in Messages |-> 0]
    /\ booked = 0
    /\ data = 1
    /\ shown = [m \in Messages |-> 0]
    /\ blind = FALSE

RECURSIVE Count(_)
Count(S) == IF S = {} THEN 0 ELSE LET m == CHOOSE m \in S : TRUE IN 1 + Count(S \ {m})

Open == {m \in Messages : message[m] = "open"}
OnTheWay == IF Keep THEN Most * Count(Open) ELSE 0

\* The preview, with everything that would be sent.
Look(m) ==
    /\ message[m] = "waits"
    /\ shown' = [shown EXCEPT ![m] = data]
    /\ UNCHANGED <<message, asked, booked, data, blind>>

Change ==
    /\ data < 2
    /\ data' = data + 1
    /\ UNCHANGED <<message, asked, booked, shown, blind>>

\* The first commit, and the request. The service charges whatever becomes of the answer.
Send(m) ==
    /\ message[m] = "waits" /\ asked[m] = 0
    /\ shown[m] > 0
    /\ Consent => shown[m] = data
    /\ booked + OnTheWay + Most <= Limit
    /\ message' = [message EXCEPT ![m] = "open"]
    /\ \E c \in Costs : asked' = [asked EXCEPT ![m] = c]
    /\ blind' = (blind \/ shown[m] /= data)
    /\ UNCHANGED <<booked, data, shown>>

\* The second commit.
Receive(m) ==
    /\ asked[m] > 0
    /\ message[m] = "open" \/ (~Once /\ message[m] = "given up")
    /\ message' = [message EXCEPT ![m] = "answered"]
    /\ booked' = booked + asked[m]
    /\ UNCHANGED <<asked, data, shown, blind>>

Leaves(m, as) ==
    /\ message[m] = "open"
    /\ message' = [message EXCEPT ![m] = as]
    /\ booked' = IF Settle THEN booked + Most ELSE booked
    /\ UNCHANGED <<asked, data, shown, blind>>

Next ==
    \/ Change
    \/ \E m \in Messages : Look(m) \/ Send(m) \/ Receive(m) \/ Leaves(m, "removed") \/ Leaves(m, "given up")

Spec == Init /\ [][Next]_vars

----
RECURSIVE Sum(_)
Sum(S) == IF S = {} THEN 0 ELSE LET m == CHOOSE m \in S : TRUE IN asked[m] + Sum(S \ {m})

\* What the service charged is never more than the limit.
WithinLimit == Sum(Messages) <= Limit

\* Once nothing is on its way, the record has at least what was charged.
NothingForgotten == Open = {} => booked >= Sum(Messages)

\* No request is in the record twice.
BookedOnce == booked <= Limit

\* Nothing leaves the device that a person did not look at.
Seen == ~blind
====
