---- MODULE Reseal ----
(***************************************************************************)
(* The passcode changes while a household is synced. The server cannot     *)
(* read anything, so a device seals everything anew: the changes in the    *)
(* log, one copy and a mark at the end of the log that tells the other     *)
(* devices. Answers get lost, and other devices send at the same time.     *)
(*                                                                         *)
(* On the server:                                                          *)
(*   log      the changes, each with its id and the passcode it opens with *)
(*   copy     the passcode of the household's copy, and the ids in it      *)
(*   since    the number of the last mark                                  *)
(* On each device, on disk:                                                *)
(*   own      the passcode that opens CashFlux on it                       *)
(*   code     the passcode of the server's copy, when that is another one  *)
(*   reseal   whether this device has to seal the server's copy with own   *)
(*   seen     how much of the log it has read                              *)
(*   waiting  its changes that the server has not confirmed                *)
(*   asked    whether it asks the person for the passcode of the server    *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS
    Devices,
    MaxCode,         \* passcodes are 1..MaxCode, and 1 is the first of all devices
    MaxEdits,
    CheckKeepOld,    \* a device goes on with the passcode of before until the server has the new seal
    CheckHead,       \* the server seals anew only when the device has read the whole log
    CheckSeen,       \* the server takes only changes of devices that have read the last mark
    CheckOwnNext     \* a device that does not know whether it was heard tries its own passcode next

VARIABLES log, copy, since, own, code, reseal, seen, waiting, asked, codes, edits

vars == <<log, copy, since, own, code, reseal, seen, waiting, asked, codes, edits>>
server == <<log, copy, since>>

None == 0
Mark == 0

\* The passcode that a device uses for the server.
Uses(d) == IF code[d] = None THEN own[d] ELSE code[d]

Init ==
    /\ log = <<>>
    /\ copy = [code |-> 1, ids |-> {}]
    /\ since = 0
    /\ own = [d \in Devices |-> 1]
    /\ code = [d \in Devices |-> None]
    /\ reseal = [d \in Devices |-> FALSE]
    /\ seen = [d \in Devices |-> 0]
    /\ waiting = [d \in Devices |-> {}]
    /\ asked = [d \in Devices |-> FALSE]
    /\ codes = 1
    /\ edits = 0

Edit(d) ==
    /\ edits < MaxEdits
    /\ edits' = edits + 1
    /\ waiting' = [waiting EXCEPT ![d] = @ \cup {edits + 1}]
    /\ UNCHANGED <<server, own, code, reseal, seen, asked, codes>>

\* Somebody chooses another passcode on a device.
Choose(d) ==
    /\ codes < MaxCode
    /\ codes' = codes + 1
    /\ own' = [own EXCEPT ![d] = codes + 1]
    /\ code' = [code EXCEPT ![d] = IF CheckKeepOld THEN Uses(d) ELSE None]
    /\ reseal' = [reseal EXCEPT ![d] = TRUE]
    /\ UNCHANGED <<server, seen, waiting, asked, edits>>

Next1(d) == log[seen[d] + 1]
Behind(d) == seen[d] < Len(log)

\* Reads the next change. One that waited here is confirmed by that.
Read(d) ==
    /\ Behind(d)
    /\ Next1(d).code = Uses(d)
    /\ seen' = [seen EXCEPT ![d] = @ + 1]
    /\ waiting' = [waiting EXCEPT ![d] = @ \ {Next1(d).id}]
    /\ asked' = [asked EXCEPT ![d] = FALSE]
    /\ UNCHANGED <<server, own, code, reseal, codes, edits>>

\* The mark opens with the device's own passcode: the server has the seal, and only the answer was lost.
Heard(d) ==
    /\ CheckOwnNext
    /\ reseal[d]
    /\ Behind(d)
    /\ Next1(d).code # Uses(d)
    /\ Next1(d).code = own[d]
    /\ code' = [code EXCEPT ![d] = None]
    /\ reseal' = [reseal EXCEPT ![d] = FALSE]
    /\ UNCHANGED <<server, own, seen, waiting, asked, codes, edits>>

Ask(d) ==
    /\ Behind(d)
    /\ Next1(d).code # Uses(d)
    /\ ~(CheckOwnNext /\ reseal[d] /\ Next1(d).code = own[d])
    /\ asked' = [asked EXCEPT ![d] = TRUE]
    /\ UNCHANGED <<server, own, code, reseal, seen, waiting, codes, edits>>

\* The person enters the passcode that was chosen on another device, and that one stays.
Enter(d) ==
    /\ asked[d]
    /\ Behind(d)
    /\ code' = [code EXCEPT ![d] = Next1(d).code]
    /\ reseal' = [reseal EXCEPT ![d] = FALSE]
    /\ asked' = [asked EXCEPT ![d] = FALSE]
    /\ UNCHANGED <<server, own, seen, waiting, codes, edits>>

\* The answer to this may be lost. Then the device reads its own change later.
Send(d) ==
    \E id \in waiting[d] :
        /\ \A i \in 1..Len(log) : log[i].id # id
        /\ id \notin copy.ids
        /\ CheckSeen => seen[d] >= since
        /\ log' = Append(log, [id |-> id, code |-> Uses(d)])
        /\ UNCHANGED <<copy, since, own, code, reseal, seen, waiting, asked, codes, edits>>

\* The device hands in what it has read. heard is whether the answer arrives.
Reseal(d) ==
    \E heard \in BOOLEAN :
        /\ reseal[d]
        /\ CheckHead => ~Behind(d)
        /\ LET known == SubSeq(log, 1, seen[d]) IN
            /\ log' = [i \in 1..seen[d] |-> [known[i] EXCEPT !.code = own[d]]] \o <<[id |-> Mark, code |-> own[d]]>>
            /\ copy' = [code |-> own[d], ids |-> {known[i].id : i \in 1..seen[d]}]
            /\ since' = seen[d] + 1
        /\ code' = [code EXCEPT ![d] = IF heard THEN None ELSE @]
        /\ reseal' = [reseal EXCEPT ![d] = ~heard]
        /\ UNCHANGED <<own, seen, waiting, asked, codes, edits>>

Next == \E d \in Devices : Edit(d) \/ Choose(d) \/ Read(d) \/ Heard(d) \/ Ask(d) \/ Enter(d) \/ Send(d) \/ Reseal(d)

Spec == Init /\ [][Next]_vars

\* Everything on the server opens with one passcode, so whoever joins or reads on needs only that one.
OneSeal == \A i \in 1..Len(log) : log[i].code = copy.code

\* A change that no device waits with is in the log.
NothingLost == \A id \in 1..edits : (\E d \in Devices : id \in waiting[d]) \/ (\E i \in 1..Len(log) : log[i].id = id)

\* Nobody is asked for a passcode that the device has.
NoNeedlessQuestion == \A d \in Devices : asked[d] /\ Behind(d) => Next1(d).code # own[d]
====
