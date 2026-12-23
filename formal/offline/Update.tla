---- MODULE Update ----
(***************************************************************************)
(* A new version of the app on a device that starts without a network      *)
(* (cmd/cashflux-web/sw.js, #755).                                         *)
(*                                                                         *)
(* The server serves one version and moves on to the next at any moment,   *)
(* also in the middle of a download. A worker downloads a version into a   *)
(* store of its own and then waits. It takes over when a person agrees in  *)
(* a window. A window starts in two steps: its page, then its program. The *)
(* download can end at any step, with a part of the files left behind, and *)
(* the browser can throw away everything that a site has stored.           *)
(*                                                                         *)
(* WhenClosed says whether a version also takes over without a question    *)
(* when no window is open. It does (the owner, 2026-12-23), and both       *)
(* answers are checked. A browser starts the worker of the new version     *)
(* then in any case. With FALSE that worker goes on handing out the        *)
(* version before, so "active" is the version that windows get, whichever  *)
(* worker hands it out.                                                    *)
(*                                                                         *)
(* A version in Broken is stored as a whole and still cannot start. The    *)
(* version before stays until the new one has shown itself in a window. A  *)
(* window in which it cannot goes back.                                    *)
(*                                                                         *)
(* A version in Damaged starts and says that it cannot read the household. *)
(* Nobody can tell whose fault that is, so the version before is asked     *)
(* once. When that one cannot read it either, the new one comes back for   *)
(* good. Nothing is saved before this is decided.                          *)
(*                                                                         *)
(* The current app and the new one are versions like any other here, so    *)
(* the way over and the way back are updates too.                          *)
(*                                                                         *)
(* CheckFiles compares every file with the list of its version. Whole lets *)
(* a worker wait only when it has all files. KeepOthers leaves the stores  *)
(* of the working and of the waiting version alone until another one has   *)
(* taken over, and KeepLoading does so with the store that is being filled *)
(* just then. Names gives each program a name of its own, so that a page   *)
(* cannot get that of another version. Waits lets a new version wait.      *)
(* SaveFirst saves before a window is loaded again, and OnlyMine loads     *)
(* only the window again in which the person agreed. KeepBefore keeps the  *)
(* version before a new one, and Remember does not take one again that     *)
(* could not start. Once does not ask a second time.                       *)
(***************************************************************************)
EXTENDS Integers

CONSTANTS Windows, Last, CheckFiles, Whole, KeepOthers, KeepLoading, Names, Waits, SaveFirst, OnlyMine, WhenClosed, Broken, KeepBefore, Remember, Damaged, Once

Versions == 1..Last
None == 0

VARIABLES
    served,     \* the version on the server
    store,      \* version -> "none", "part", "whole", or "mixed" with a file of another version
    active,     \* the version that windows get from the store, or None
    waiting,    \* the version that is stored and waits, or None
    before,     \* the version that windows got before the active one, until that has started, or None
    bad,        \* the versions that could not start on this device
    asked,      \* the version that had the one before look at the household, or None
    turns,      \* ghost: how often windows got another version since somebody or the browser chose one
    alone,      \* ghost: there was no version on the device when the active one took over
    installing, \* the version that is being downloaded, or None
    window,     \* window -> "closed", "page" when it has only its page, or "open"
    page,       \* window -> the version of its page
    program,    \* window -> the version of its program
    guided,     \* window -> it got its page from the store
    unsaved,    \* window -> it holds something that is not saved
    lost,       \* ghost: the app loaded a window again that held something unsaved
    unasked     \* ghost: another version took over under an open window, and nobody had agreed

vars == <<served, store, active, waiting, before, bad, asked, turns, alone, installing, window, page, program, guided, unsaved, lost, unasked>>

Init ==
    /\ served = 1
    /\ store = [v \in Versions |-> "none"]
    /\ active = None /\ waiting = None /\ installing = None
    /\ before = None /\ bad = {} /\ asked = None /\ turns = 0 /\ alone = TRUE
    /\ window = [w \in Windows |-> "closed"]
    /\ page = [w \in Windows |-> None]
    /\ program = [w \in Windows |-> None]
    /\ guided = [w \in Windows |-> FALSE]
    /\ unsaved = [w \in Windows |-> FALSE]
    /\ lost = FALSE /\ unasked = FALSE

----
Deploy ==
    /\ served < Last
    /\ served' = served + 1
    /\ UNCHANGED <<before, bad, asked, turns, alone, store, active, waiting, installing, window, page, program, guided, unsaved, lost, unasked>>

\* An open window asks which version is served and has its worker installed.
Begin(w) ==
    /\ window[w] = "open" /\ installing = None
    /\ served \notin {active, waiting}
    /\ installing' = served
    /\ store' = [v \in Versions |->
          IF v = served THEN "part"
          ELSE IF KeepOthers /\ v \in {active, waiting, before, asked} THEN store[v] ELSE "none"]
    /\ UNCHANGED <<before, bad, asked, turns, alone, served, active, waiting, window, page, program, guided, unsaved, lost, unasked>>

\* The stores of other versions are deleted. sw.js does so later, when the next version is downloaded or
\* once all windows are closed. No window gets anything from them in between.
\* The version before stays, and when that never started either, the one before it.
TakeOver(v, stored) ==
    LET kept == IF ~KeepBefore \/ before = v THEN None
                ELSE IF before /= None THEN before
                ELSE IF active /= v THEN active ELSE None
    IN /\ active' = v
       /\ waiting' = None
       /\ before' = kept
       /\ alone' = (active = None)
       /\ bad' = bad /\ asked' = None /\ turns' = 0
       /\ store' = [u \in Versions |->
             IF u \in {v, kept} \/ (KeepLoading /\ u = installing) THEN stored[u] ELSE "none"]

\* All files were loaded. After a deploy the rest came from another version, and what was put into a
\* store that is gone is gone too.
Stored ==
    /\ installing /= None
    /\ served = installing \/ ~CheckFiles
    /\ LET now == [store EXCEPT ![installing] =
                  IF served /= installing THEN "mixed" ELSE IF store[installing] = "none" THEN "none" ELSE "whole"]
       IN IF active = None \/ ~Waits
          THEN /\ TakeOver(installing, now)
               /\ unasked' = (unasked \/ \E w \in Windows : window[w] /= "closed" /\ guided[w])
          ELSE waiting' = installing /\ store' = now /\ UNCHANGED <<active, before, bad, asked, turns, alone, unasked>>
    /\ installing' = None
    /\ UNCHANGED <<served, window, page, program, guided, unsaved, lost>>

\* The download ends early: no network, no room, the wrong file, or the browser stops the worker.
Fails ==
    /\ installing /= None
    /\ installing' = None
    /\ IF Whole
       THEN UNCHANGED <<store, waiting>>
       ELSE waiting' = installing /\ UNCHANGED store
    /\ UNCHANGED <<before, bad, asked, turns, alone>>
    /\ UNCHANGED <<served, active, window, page, program, guided, unsaved, lost, unasked>>

\* No window belongs to the version that works, so the browser starts the worker of the next one.
NoWindow ==
    /\ WhenClosed
    /\ waiting /= None
    /\ Remember => waiting \notin bad \cup {asked}
    /\ \A w \in Windows : window[w] = "closed" \/ ~guided[w]
    /\ TakeOver(waiting, store)
    /\ UNCHANGED <<served, installing, window, page, program, guided, unsaved, lost, unasked>>

Agree(w) ==
    /\ window[w] = "open" /\ waiting /= None
    /\ Remember => waiting \notin bad \cup {asked}
    /\ SaveFirst => ~unsaved[w]
    /\ TakeOver(waiting, store)
    /\ LET again == IF OnlyMine THEN {w} ELSE {o \in Windows : window[o] = "open"}
       IN /\ window' = [o \in Windows |-> IF o \in again THEN "closed" ELSE window[o]]
          /\ unsaved' = [o \in Windows |-> unsaved[o] /\ o \notin again]
          /\ lost' = (lost \/ \E o \in again : unsaved[o])
    /\ UNCHANGED <<served, installing, page, program, guided, unasked>>

----
OpenPage(w) ==
    /\ window[w] = "closed"
    /\ window' = [window EXCEPT ![w] = "page"]
    /\ guided' = [guided EXCEPT ![w] = active /= None]
    /\ page' = [page EXCEPT ![w] = IF active /= None THEN active ELSE served]
    /\ program' = [program EXCEPT ![w] = None]
    /\ UNCHANGED <<before, bad, asked, turns, alone, served, store, active, waiting, installing, unsaved, lost, unasked>>

\* The program a page gets: from the worker that answers now, or from the server.
Found(w) ==
    IF Names
    THEN IF (guided[w] /\ page[w] = active) \/ page[w] = served THEN page[w] ELSE None
    ELSE IF guided[w] /\ active /= None THEN active ELSE served

\* A page that does not find its program loads itself again. Nothing was entered in it yet. When its
\* program cannot start, or finds the household damaged, windows get the version before again. The
\* worker of the newer one goes on waiting.
LoadProgram(w) ==
    LET found == Found(w)
        mine == guided[w] /\ page[w] = active
        fails == found \in Broken
        damaged == found \in Damaged \ Broken
        \* The one before cannot read it either, or cannot start.
        return == mine /\ (fails \/ damaged) /\ asked /= None
        back == mine /\ (fails \/ damaged) /\ asked = None /\ before /= None
        starts == found /= None /\ ~fails /\ ~return /\ ~back
    IN /\ window[w] = "page"
       /\ window' = [window EXCEPT ![w] = IF starts THEN "open" ELSE "closed"]
       /\ program' = [program EXCEPT ![w] = found]
       /\ CASE return ->
                 /\ active' = asked /\ asked' = None /\ turns' = turns + 1
                 /\ before' = IF Once THEN None ELSE found
                 /\ waiting' = IF waiting = asked THEN None ELSE waiting
                 /\ UNCHANGED <<store, bad, alone>>
            [] back ->
                 /\ active' = before /\ before' = None /\ alone' = FALSE /\ turns' = turns + 1
                 /\ bad' = IF fails THEN bad \cup {found} ELSE bad
                 /\ asked' = IF fails THEN None ELSE found
                 /\ waiting' = IF waiting = None THEN found ELSE waiting
                 /\ UNCHANGED store
            [] OTHER ->
                 /\ before' = IF starts /\ mine THEN None ELSE before
                 /\ bad' = IF starts /\ mine /\ asked /= None THEN bad \cup {asked} ELSE bad
                 /\ asked' = IF starts /\ mine THEN None ELSE asked
                 /\ store' = [v \in Versions |->
                       IF starts /\ mine /\ v = before /\ v /= active THEN "none" ELSE store[v]]
                 /\ UNCHANGED <<active, waiting, turns, alone>>
       /\ UNCHANGED <<served, installing, page, guided, unsaved, lost, unasked>>

Change(w) ==
    /\ window[w] = "open" /\ ~unsaved[w]
    /\ unsaved' = [unsaved EXCEPT ![w] = TRUE]
    /\ UNCHANGED <<before, bad, asked, turns, alone, served, store, active, waiting, installing, window, page, program, guided, lost, unasked>>

Save(w) ==
    /\ unsaved[w]
    /\ unsaved' = [unsaved EXCEPT ![w] = FALSE]
    /\ UNCHANGED <<before, bad, asked, turns, alone, served, store, active, waiting, installing, window, page, program, guided, lost, unasked>>

\* A person closes a window. What that does to something unsaved is in formal/saved.
Close(w) ==
    /\ window[w] /= "closed"
    /\ window' = [window EXCEPT ![w] = "closed"]
    /\ unsaved' = [unsaved EXCEPT ![w] = FALSE]
    /\ UNCHANGED <<before, bad, asked, turns, alone, served, store, active, waiting, installing, page, program, guided, lost, unasked>>

\* The browser needs the room, or nobody came for a long time.
Cleared ==
    /\ \A w \in Windows : window[w] = "closed"
    /\ active' = None /\ waiting' = None /\ installing' = None
    /\ before' = None /\ bad' = {} /\ asked' = None /\ turns' = 0 /\ alone' = TRUE
    /\ store' = [v \in Versions |-> "none"]
    /\ UNCHANGED <<served, window, page, program, guided, unsaved, lost, unasked>>

Next ==
    \/ Deploy \/ Stored \/ Fails \/ NoWindow \/ Cleared
    \/ \E w \in Windows : Begin(w) \/ Agree(w) \/ OpenPage(w) \/ LoadProgram(w) \/ Change(w) \/ Save(w) \/ Close(w)

\* A download that always fails is no fault of the app, so it is only asked to succeed sometimes. One
\* that gets the files of another version ends by itself.
Fair == SF_vars(Stored) /\ WF_vars(Fails /\ served /= installing) /\ \A w \in Windows : SF_vars(Begin(w)) /\ WF_vars(LoadProgram(w))

Spec == Init /\ [][Next]_vars /\ Fair

----
\* What windows get has every file of its version: the app starts without a network.
StartsAlone == active /= None => store[active] = "whole"

\* So does one that waits, because it may take over at any moment.
ReadyIsWhole == waiting /= None => store[waiting] = "whole"

NeverMixed == \A w \in Windows : window[w] = "open" => program[w] = page[w]

\* When a version cannot start, one that was there before it still can.
ComesBack == active \in Broken /\ ~alone => before /= None /\ store[before] = "whole"

\* Nobody gets one again that could not start.
NotAgain == active \notin bad

\* A version that asks still has all its files when it comes back.
AskedIsWhole == asked /= None => store[asked] = "whole"

\* Windows go back once, and at most once more to the new version.
NoToAndFro == turns <= 2

NothingLost == ~lost

NobodySurprised == ~unasked

\* A window that stays open is offered the version that is served in the end.
Offered == \A w \in Windows :
    window[w] = "open" /\ served = Last ~> served \in {active, waiting} \/ window[w] /= "open"
====
