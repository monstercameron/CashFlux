---- MODULE Reading ----
(***************************************************************************)
(* Having a file read by a service (internal/kernel/documents, asking.go   *)
(* and understanding.go).                                                  *)
(*                                                                         *)
(* A file waits, or the device has read it. Somebody agrees to send it,    *)
(* the service takes minutes, and then its lines take the place of those   *)
(* that were there. Meanwhile somebody else in the household can have the  *)
(* same file read, answer questions about its lines, or add them. A        *)
(* statement of several accounts becomes one import for each. The browser  *)
(* can stop at any step, and a service can fail or answer half.            *)
(*                                                                         *)
(* Each guard is a constant:                                               *)
(*   OneCommit    all accounts of an answer are saved in one commit        *)
(*   CheckTurn    an answer is taken only when nothing was read since it   *)
(*                was asked for                                            *)
(*   CheckSaid    an answer is not taken when somebody answered questions    *)
(*                while the service was reading                            *)
(*   CheckOpen    an answer is not taken once the import was added         *)
(*   WholeAnswer  half an answer is no answer                              *)
(*   AskMiss      lines that miss the statement are asked about before     *)
(*                they are added                                           *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS OneCommit, CheckTurn, CheckSaid, CheckOpen, WholeAnswer, AskMiss

People == {"one", "other"}
Accounts == {"checking", "savings"}
Whole == Accounts

VARIABLES
    turn,      \* how often a service read the file
    lines,     \* the accounts whose lines are there, and by which reading
    said,      \* the reading whose lines a person has answered questions about, or 0
    lost,      \* ghost: the answers of a person were replaced without them agreeing to that
    added,     \* the import was added
    booked,    \* the lines that were booked with it
    short,     \* the lines there miss the balances of the statement: the service left some out
    accepted,  \* a person looked at lines that miss the statement and accepted them
    request,   \* person -> what they wait for: the turn it was asked in, which answers they saw, what came back, and whether lines are missing in it
    saving     \* the accounts of an answer that are still to be saved, for a model without OneCommit

state == <<added, booked>>
vars == <<turn, lines, said, lost, added, booked, short, accepted, request, saving>>

None == [at |-> -1, saw |-> 0, got |-> {}, short |-> FALSE]
Idle == [who |-> "nobody", rest |-> {}]
Here(by) == {[account |-> a, by |-> by] : a \in Whole}

Init ==
    /\ turn = 0
    /\ lines \in {{}, {[account |-> "checking", by |-> 0]}}   \* it waits, or the device has read one account
    /\ said = 0 /\ lost = FALSE /\ added = FALSE /\ booked = {} /\ short = FALSE /\ accepted = FALSE
    /\ request = [p \in People |-> None]
    /\ saving = Idle

Agree(p) ==
    /\ ~added /\ saving = Idle /\ request[p] = None /\ turn < 2
    /\ request' = [request EXCEPT ![p] = [at |-> turn, saw |-> said, got |-> {}, short |-> FALSE]]
    /\ UNCHANGED <<turn, lines, said, lost, state, short, accepted, saving>>

\* The service answers all of it, or what it says breaks off.
Reply(p) ==
    /\ request[p] # None /\ request[p].got = {}
    /\ \E got \in {Whole, {"checking"}}, few \in BOOLEAN :
           request' = [request EXCEPT ![p].got = got, ![p].short = few]
    /\ UNCHANGED <<turn, lines, said, lost, state, short, accepted, saving>>

\* The service fails, the person stops it, or the browser goes.
GiveUp(p) ==
    /\ request[p] # None
    /\ request' = [request EXCEPT ![p] = None]
    /\ UNCHANGED <<turn, lines, said, lost, state, short, accepted, saving>>

Takes(p) ==
    /\ CheckTurn => request[p].at = turn
    \* The code compares what people said, not when: the same words count as the same.
    /\ CheckSaid => (said # 0) = (request[p].saw # 0)
    /\ CheckOpen => ~added
    /\ WholeAnswer => request[p].got = Whole

Take(p) ==
    /\ request[p].got # {} /\ saving = Idle /\ Takes(p)
    /\ turn' = turn + 1
    /\ LET new == {[account |-> a, by |-> turn + 1] : a \in request[p].got} IN
       IF OneCommit THEN lines' = new /\ saving' = saving
       ELSE \E first \in new : lines' = {first} /\ saving' = [who |-> p, rest |-> new \ {first}]
    /\ lost' = (lost \/ (said # 0 /\ request[p].saw # said))
    /\ said' = 0 /\ accepted' = FALSE /\ short' = request[p].short
    /\ request' = [request EXCEPT ![p] = None]
    /\ UNCHANGED state

SaveRest ==
    /\ saving # Idle
    /\ lines' = lines \cup saving.rest /\ saving' = Idle
    /\ UNCHANGED <<turn, said, lost, state, short, accepted, request>>

\* The browser stops between two commits.
Stop ==
    /\ saving # Idle /\ saving' = Idle
    /\ UNCHANGED <<turn, lines, said, lost, state, short, accepted, request>>

Answer ==
    /\ ~added /\ lines # {} /\ said # turn + 1
    /\ said' = turn + 1
    /\ UNCHANGED <<turn, lines, lost, state, short, accepted, request, saving>>

Accept ==
    /\ short /\ ~accepted /\ ~added /\ accepted' = TRUE /\ said' = turn + 1
    /\ UNCHANGED <<turn, lines, lost, state, short, request, saving>>

Add ==
    /\ ~added /\ lines # {} /\ saving = Idle
    /\ (AskMiss /\ short) => accepted
    /\ added' = TRUE /\ booked' = lines
    /\ UNCHANGED <<turn, lines, said, lost, short, accepted, request, saving>>

Next ==
    \/ \E p \in People : Agree(p) \/ Reply(p) \/ GiveUp(p) \/ Take(p)
    \/ SaveRest \/ Stop \/ Answer \/ Accept \/ Add

Spec == Init /\ [][Next]_vars

----
\* The lines that are there come from one reading, and all of it.
AllOrNothing == \A l \in lines : l.by > 0 => lines = Here(l.by)

\* What was booked is what the import says.
BooksAgree == added => booked = lines

\* Nobody's answers go away because somebody else had the file read.
NothingLost == ~lost

\* Lines that miss the statement are booked only when a person saw that.
NeverShort == (added /\ short) => accepted
====
