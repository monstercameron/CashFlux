---- MODULE SyncLog ----
(***************************************************************************)
(* Devices of a household that keep each other up to date through a       *)
(* server (internal/syncengine). The server numbers the changes it gets   *)
(* in one log without gaps. A device remembers its place in the log: up   *)
(* to there it has everything. What it changes waits in its outbox until  *)
(* the server has it.                                                     *)
(*                                                                         *)
(* A round of a device: look at the log, take its own changes that the    *)
(* server has already out of the outbox, apply the changes of others,     *)
(* save its place, send the outbox, note the numbers the server gave. The *)
(* others go on between any two steps, and the app can be closed at any    *)
(* step, which is also what a lost answer looks like. Then it starts again *)
(* from what it wrote down.                                                *)
(*                                                                         *)
(* A device may upload a snapshot, which is all it has at its place, and   *)
(* the server may then delete the log up to there.                         *)
(*                                                                         *)
(* When a device changed a record without knowing that somebody else did,  *)
(* a person decides: keep this device's copy, take the server's, or put    *)
(* them together. The answer is one change that holds the whole household. *)
(*                                                                         *)
(* A page that a server repeats or leaves out is not here: a device takes  *)
(* it for an error and changes nothing (order_test.go).                    *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets, TLC

CONSTANTS
    Devices, Keys,
    MaxChanges,  \* how many changes and answers there are
    MaxCloses,   \* how often an app is closed
    CheckNext,   \* the place moves on only to the next number
    CheckMark,   \* the numbers are written down before the outbox is emptied
    CheckCrossed,\* an own change that came after an unknown one of others counts as not sent yet
    CheckTail,   \* the log after a snapshot is read with the device's own changes
    CheckAnswer  \* an answer is saved in one step: the household, the outbox, the place and the question

VARIABLES
    log,      \* every change the server ever took, as [id, by, key, base, all]
    gone,     \* the server has deleted the log up to here
    snap,     \* [covers, data]
    has,      \* device -> record -> the change it is from
    at,       \* device -> its place in the log
    ahead,    \* device -> own changes the server took past the place
    out,      \* device -> its outbox
    conflict, \* device -> [to, data], or none
    pc,       \* device -> its step. The app forgets it, read and sent when it is closed.
    read,     \* device -> how far it has read the log
    sent,     \* device -> the changes of its outbox that the server has
    made, closes,
    asked     \* device -> changes of others that a person has decided about

vars == <<log, gone, snap, has, at, ahead, out, conflict, pc, read, sent, made, closes, asked>>
Durable == <<log, gone, snap, has, at, ahead, out, conflict>>

None == [to |-> -1, data |-> <<>>]
Start == [k \in Keys |-> 0]
Everything == 0 \* as the key of a change: the whole household
\* It makes no difference which device or record is which.
Alike == Permutations(Devices) \cup Permutations(Keys)

Put(data, c) == IF c.key = Everything THEN c.all ELSE [data EXCEPT ![c.key] = c.id]
RECURSIVE Replay(_, _)
Replay(data, s) == IF s = <<>> THEN data ELSE Replay(Put(data, Head(s)), Tail(s))

\* The household as the log says up to a number.
Upto(n) == Replay(Start, SubSeq(log, 1, n))
\* The same as a device reads it from the server.
FromServer(d, n) ==
    LET tail == SubSeq(log, snap.covers + 1, n)
    IN Replay(snap.data, IF CheckTail THEN tail ELSE SelectSeq(tail, LAMBDA c : c.id \notin ahead[d]))

Ids(s) == {s[i].id : i \in DOMAIN s}
Meet(a, b) == a.key = b.key \/ a.key = Everything \/ b.key = Everything
Max(a, b) == IF a > b THEN a ELSE b

Init ==
    /\ log = <<>> /\ gone = 0 /\ snap = [covers |-> 0, data |-> Start]
    /\ has = [d \in Devices |-> Start] /\ at = [d \in Devices |-> 0]
    /\ ahead = [d \in Devices |-> {}] /\ out = [d \in Devices |-> <<>>]
    /\ conflict = [d \in Devices |-> None]
    /\ pc = [d \in Devices |-> "rest"] /\ read = [d \in Devices |-> 0]
    /\ sent = [d \in Devices |-> <<>>]
    /\ made = 0 /\ closes = 0 /\ asked = [d \in Devices |-> {}]

Go(d, step) == pc' = [pc EXCEPT ![d] = step]

Change(d, k) ==
    /\ pc[d] \in {"rest", "done"} /\ made < MaxChanges
    /\ made' = made + 1
    /\ has' = [has EXCEPT ![d][k] = made + 1]
    /\ out' = [out EXCEPT ![d] = Append(@, [id |-> made + 1, by |-> d, key |-> k, base |-> at[d], all |-> Start])]
    /\ Go(d, "rest")
    /\ UNCHANGED <<log, gone, snap, at, ahead, conflict, read, sent, closes, asked>>

Look(d) ==
    /\ pc[d] = "rest" \/ (pc[d] = "done" /\ at[d] < Len(log))
    /\ conflict[d] = None
    /\ read' = [read EXCEPT ![d] = Len(log)]
    /\ sent' = [sent EXCEPT ![d] = SelectSeq(out[d], LAMBDA c : c.id \in Ids(SubSeq(log, at[d] + 1, Len(log))))]
    /\ Go(d, IF Len(log) = at[d] THEN "send" ELSE IF at[d] < gone \/ (at[d] = 0 /\ snap.covers > 0) THEN "behind" ELSE "looked")
    /\ UNCHANGED <<Durable, made, closes, asked>>

New(d) == SubSeq(log, at[d] + 1, read[d])

\* Taking changes out of the outbox that the server has is two writes: a mark that they are this
\* device's own, and the outbox without them.
Marked(d) == ahead' = [ahead EXCEPT ![d] = @ \cup Ids(sent[d])] /\ UNCHANGED out
Emptied(d) == out' = [out EXCEPT ![d] = SelectSeq(@, LAMBDA c : c.id \notin Ids(sent[d]))]

TakeOut(d) ==
    /\ \/ pc[d] = "looked" /\ Go(d, "half") /\ IF CheckMark THEN Marked(d) ELSE Emptied(d) /\ UNCHANGED ahead
       \/ pc[d] = "half" /\ Go(d, "ready") /\ IF CheckMark THEN Emptied(d) /\ UNCHANGED ahead ELSE Marked(d)
    /\ UNCHANGED <<log, gone, snap, has, at, conflict, read, sent, made, closes, asked>>

\* Own is what this device knows as its own. Without the mark that is nothing it took out before.
Own(d, c) == c.id \in ahead[d] \cup Ids(out[d])
Others(d) == SelectSeq(New(d), LAMBDA c : ~Own(d, c))
Waiting(d) == \E i \in DOMAIN out[d], j \in DOMAIN New(d) : ~Own(d, New(d)[j]) /\ Meet(out[d][i], New(d)[j])
Crossed(d) == \E i, j \in DOMAIN New(d) :
    i < j /\ ~Own(d, New(d)[i]) /\ Own(d, New(d)[j]) /\ Meet(New(d)[i], New(d)[j])

\* The server's copy is read when it is needed, and may be newer than what the device has just read.
Ask(d) ==
    /\ conflict' = [conflict EXCEPT ![d] = [to |-> Len(log), data |-> FromServer(d, Len(log))]]
    /\ asked' = [asked EXCEPT ![d] = @ \cup Ids(log)]
    /\ Go(d, "rest") /\ UNCHANGED <<has, read>>

Apply(d) ==
    /\ pc[d] = "ready"
    /\ IF Waiting(d) \/ (CheckCrossed /\ Crossed(d)) THEN Ask(d)
       ELSE has' = [has EXCEPT ![d] = Replay(@, Others(d))] /\ Go(d, "applied") /\ UNCHANGED <<conflict, asked, read>>
    /\ UNCHANGED <<log, gone, snap, at, ahead, out, sent, made, closes>>

\* The server does not have the changes after this device's place any more, or a new device starts
\* from the server's whole copy (snapshot) plus the tail even before the server trims the log.
Catch(d) ==
    /\ pc[d] = "behind"
    /\ IF out[d] # <<>> \/ (CheckCrossed /\ ahead[d] # {}) THEN Ask(d)
       ELSE /\ has' = [has EXCEPT ![d] = FromServer(d, Len(log))] /\ read' = [read EXCEPT ![d] = Len(log)]
            /\ Go(d, "applied") /\ UNCHANGED <<conflict, asked>>
    /\ UNCHANGED <<log, gone, snap, at, ahead, out, sent, made, closes>>

Save(d) ==
    /\ pc[d] = "applied"
    /\ at' = [at EXCEPT ![d] = read[d]] /\ ahead' = [ahead EXCEPT ![d] = {}]
    /\ Go(d, "send")
    /\ UNCHANGED <<log, gone, snap, has, out, conflict, read, sent, made, closes, asked>>

\* The server knows a change it has got before.
Send(d) ==
    /\ pc[d] = "send"
    /\ sent' = [sent EXCEPT ![d] = out[d]]
    /\ IF out[d] = <<>> THEN Go(d, "done") /\ UNCHANGED log
       ELSE Go(d, "sent") /\ log' = log \o SelectSeq(out[d], LAMBDA c : c.id \notin Ids(log))
    /\ UNCHANGED <<gone, snap, has, at, ahead, out, conflict, read, made, closes, asked>>

NumberOf(id) == CHOOSE i \in DOMAIN log : log[i].id = id
\* The place after the numbers of the outbox, one after the other.
RECURSIVE Moved(_, _)
Moved(place, ids) ==
    IF ids = <<>> THEN place
    ELSE LET n == NumberOf(Head(ids).id)
         IN Moved(IF n = place + 1 \/ ~CheckNext THEN Max(place, n) ELSE place, Tail(ids))

Heard(d) ==
    /\ at' = [at EXCEPT ![d] = Moved(@, sent[d])]
    /\ ahead' = [ahead EXCEPT ![d] = @ \cup {id \in Ids(sent[d]) : NumberOf(id) > at'[d]}]
    /\ UNCHANGED out

Hear(d) ==
    /\ \/ pc[d] = "sent" /\ Go(d, "heard") /\ IF CheckMark THEN Heard(d) ELSE Emptied(d) /\ UNCHANGED <<at, ahead>>
       \/ /\ pc[d] = "heard"
          /\ IF CheckMark THEN Emptied(d) /\ UNCHANGED <<at, ahead>> ELSE Heard(d)
          /\ Go(d, IF ahead'[d] = {} THEN "done" ELSE "rest")
    /\ UNCHANGED <<log, gone, snap, has, conflict, read, sent, made, closes, asked>>

Upload(d) ==
    /\ pc[d] = "done" /\ at[d] > snap.covers
    /\ snap' = [covers |-> at[d], data |-> has[d]]
    /\ UNCHANGED <<log, gone, has, at, ahead, out, conflict, pc, read, sent, made, closes, asked>>
Tidy ==
    /\ gone < snap.covers /\ gone' = snap.covers
    /\ UNCHANGED <<log, snap, has, at, ahead, out, conflict, pc, read, sent, made, closes, asked>>

\* A person decides. The first two send the whole household.
Decide(d) ==
    /\ conflict[d] # None /\ pc[d] = "rest"
    /\ LET server == conflict[d].data
           changed == {k \in Keys : \E i \in DOMAIN out[d] : out[d][i].key \in {k, Everything}}
                      \cup {k \in Keys : \E i \in DOMAIN log : log[i].id \in ahead[d] /\ log[i].key \in {k, Everything}}
           together == [k \in Keys |-> IF k \in changed THEN has[d][k] ELSE server[k]]
       IN \/ \E data \in {has[d], together} :
              /\ made < MaxChanges /\ made' = made + 1
              /\ has' = [has EXCEPT ![d] = data]
              /\ out' = [out EXCEPT ![d] = <<[id |-> made + 1, by |-> d, key |-> Everything, base |-> conflict[d].to, all |-> data]>>]
          \/ has' = [has EXCEPT ![d] = server] /\ out' = [out EXCEPT ![d] = <<>>] /\ UNCHANGED made
    /\ at' = [at EXCEPT ![d] = Max(@, conflict[d].to)] /\ ahead' = [ahead EXCEPT ![d] = {}]
    /\ conflict' = [conflict EXCEPT ![d] = None]
    /\ UNCHANGED <<log, gone, snap, pc, read, sent, closes, asked>>

\* An answer that is saved in parts, and the app that is closed after the first one, the household.
HalfAnswer(d) ==
    /\ ~CheckAnswer /\ conflict[d] # None /\ pc[d] = "rest" /\ closes < MaxCloses /\ closes' = closes + 1
    /\ has' = [has EXCEPT ![d] = conflict[d].data]
    /\ UNCHANGED <<log, gone, snap, at, ahead, out, conflict, pc, read, sent, made, asked>>

Close(d) ==
    /\ pc[d] \notin {"rest", "done"} /\ closes < MaxCloses /\ closes' = closes + 1
    /\ Go(d, "rest")
    /\ UNCHANGED <<Durable, read, sent, made, asked>>

Step(d) == Look(d) \/ TakeOut(d) \/ Apply(d) \/ Catch(d) \/ Save(d) \/ Send(d) \/ Hear(d) \/ Decide(d)
Next == Tidy \/ \E d \in Devices : Step(d) \/ Upload(d) \/ Close(d) \/ HalfAnswer(d) \/ \E k \in Keys : Change(d, k)
Spec == Init /\ [][Next]_vars /\ \A d \in Devices : WF_vars(Step(d))

\* A device that says it is up to date has everything up to its place, as the log says.
NothingMissing == \A d \in Devices : pc[d] = "done" => has[d] = Upto(at[d])

\* A snapshot holds exactly what it says, so that a new device that starts from it misses nothing.
SnapshotTrue == snap.data = Upto(snap.covers)

\* What waits in the outbox is also what the device shows, so that what a person chooses next is what they see.
WaitingIsHere == \A d \in Devices : Replay(has[d], out[d]) = has[d]

Quiet == \A d \in Devices : pc[d] = "done" /\ at[d] = Len(log)
AllTheSame == Quiet => \A d, e \in Devices : has[d] = has[e]

\* Nobody loses a change to another one that was made without knowing of it, unless a person was asked.
NobodyOverwrittenUnasked == \A d \in Devices : pc[d] = "done" =>
    \A i, j \in DOMAIN log :
        i < j /\ i <= at[d] /\ log[j].by = d /\ log[i].by # d /\ log[j].base < i /\ Meet(log[i], log[j]) => log[i].id \in asked[d]

\* When nobody changes anything any more, all come to rest with the same household.
InTheEndTheSame == <>[](Quiet /\ \A d, e \in Devices : has[d] = has[e])
====
