---- MODULE DebtRound ----
(***************************************************************************)
(* Reading an expense on an old debt while other devices are not heard     *)
(* (syncstate.FirstRound, internal/debtsign and debtrepair.go in           *)
(* internal/app).                                                          *)
(*                                                                         *)
(* One device has an expense on the debt, "pay", and another one may have  *)
(* the money leaving the bank, "out". With both in one place the expense   *)
(* may be a payment, and a person decides. Without "out" it looks like a   *)
(* purchase. The app can be opened again at any time, the server answers   *)
(* whenever it likes, and of two versions of a record the last one that    *)
(* was sent stays.                                                         *)
(*                                                                         *)
(* WaitUnheard keeps an expense that is alone unread until a round of the  *)
(* sync has succeeded since the app was opened. AskAgain asks when "out"   *)
(* comes in after the expense was read. NoteWho writes on the expense      *)
(* whether a person decided. Only a person takes it for a payment.         *)
(***************************************************************************)
CONSTANTS Devices, WaitUnheard, AskAgain, NoteWho

Unread == [as |-> "unread", by |-> "nobody"]

VARIABLES
    has,       \* device -> which of "pay" and "out" it has
    pay,       \* device -> how its copy of the expense was read, and by whom
    dirty,     \* device -> its reading was not sent yet
    server,    \* what the server has
    kept,      \* how the server's copy of the expense was read
    heard,     \* device -> a round succeeded since the app was opened
    waiting,   \* ghost: device -> what the server had when the app was opened
    rash       \* ghost: a device read the expense alone, without what was there for it

vars == <<has, pay, dirty, server, kept, heard, waiting, rash>>

Init ==
    /\ has \in {h \in [Devices -> SUBSET {"pay", "out"}] :
        /\ \E d \in Devices : "pay" \in h[d]
        /\ \A d, e \in Devices : d /= e => h[d] \cap h[e] = {}}
    /\ pay = [d \in Devices |-> Unread]
    /\ dirty = [d \in Devices |-> FALSE]
    /\ server = {}
    /\ kept = Unread
    /\ heard = [d \in Devices |-> FALSE]
    /\ waiting = [d \in Devices |-> {}]
    /\ rash = FALSE

Open(d) ==
    /\ heard' = [heard EXCEPT ![d] = FALSE]
    /\ waiting' = [waiting EXCEPT ![d] = server]
    /\ UNCHANGED <<has, pay, dirty, server, kept, rash>>

\* A round sends what changed here and fetches the rest.
Round(d) ==
    LET now == IF dirty[d] THEN pay[d] ELSE kept IN
    /\ server' = server \cup has[d]
    /\ has' = [has EXCEPT ![d] = server \cup has[d]]
    /\ kept' = now
    /\ pay' = [pay EXCEPT ![d] = now]
    /\ dirty' = [dirty EXCEPT ![d] = FALSE]
    /\ heard' = [heard EXCEPT ![d] = TRUE]
    /\ UNCHANGED <<waiting, rash>>

Alone(d) == "pay" \in has[d] /\ "out" \notin has[d]
Both(d) == {"pay", "out"} \subseteq has[d]

ReadAlone(d) ==
    /\ Alone(d)
    /\ pay[d] = Unread
    /\ WaitUnheard => heard[d]
    /\ pay' = [pay EXCEPT ![d] = [as |-> "purchase", by |-> "app"]]
    /\ dirty' = [dirty EXCEPT ![d] = TRUE]
    /\ rash' = (rash \/ ~(waiting[d] \subseteq has[d]))
    /\ UNCHANGED <<has, server, kept, heard, waiting>>

Asks(d) ==
    /\ Both(d)
    /\ pay[d] = Unread \/ (AskAgain /\ pay[d].by = "app")

\* A person can decide about an expense that is asked about, and about one that waits.
Answer(d, as) ==
    /\ Asks(d) \/ (Alone(d) /\ pay[d] = Unread)
    /\ pay' = [pay EXCEPT ![d] = [as |-> as, by |-> IF NoteWho THEN "person" ELSE "app"]]
    /\ dirty' = [dirty EXCEPT ![d] = TRUE]
    /\ UNCHANGED <<has, server, kept, heard, waiting, rash>>

Next == \E d \in Devices :
    \/ Open(d) \/ Round(d) \/ ReadAlone(d)
    \/ Answer(d, "purchase")
    \/ (Both(d) /\ Answer(d, "payment"))

Spec == Init /\ [][Next]_vars

----
\* The app reads nothing alone while the server had something for it when it was opened.
NotRash == ~rash

\* With both sides in one place, a person has decided or is asked.
NeverAssumed == \A d \in Devices : Both(d) => Asks(d) \/ pay[d].by = "person"

\* What a person decided is not asked about again.
AskedOnce == \A d \in Devices : Asks(d) => pay[d].as /= "payment"
====
