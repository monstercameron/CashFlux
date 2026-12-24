# Starting without a network, new versions, and the way back

The new app has to start without a network like the current one, and take over from it without losing
anything (#755). This page says how that works, what was measured and what is still open.

| Part | What it does |
| --- | --- |
| [tools/webrelease](../../tools/webrelease/main.go) | Makes the folder that is served: hashed names, the list of files for the worker, `build.json` |
| [sw.js](../../cmd/cashflux-web/sw.js) | Stores a release and hands it out |
| `internal/webui/update` | Looks for new versions, asks the person, and makes sure that no window loses anything |
| [formal/offline](../../formal/offline/Update.tla) | The model of the three, with a broken configuration for each guard |
| [worker.mjs](../../tools/webpreview/pages/worker.mjs) | Tries the worker in a browser, with a tiny program |
| [quietupdate.mjs](../../tools/webpreview/pages/quietupdate.mjs) | Has the real app store itself, take over a new version and go back from a broken one |
| [savedupdate.mjs](../../tools/webpreview/pages/savedupdate.mjs) | The same with a saved household, also with one that is damaged |
| [secondstart.mjs](../../tools/webpreview/pages/secondstart.mjs) | Starts a release with the real program without a network, and measures it |

A build that is no release has the id `dev`. It asks for no `build.json` and registers no worker, so a
preview always shows what was built last.

## The rules

1. **A version is stored as a whole or not at all.** Each has a store of its own. Every file is compared
   with its hash, and a mark is written last. A failed download changes nothing for the version that runs.
2. **A window never gets files of two versions.** One note says which version windows get. It changes in one
   step.
   The worker that is there hands out the new version as well. The new worker takes its place once all windows
   are closed. Chromium lost a page now and then that was loaded while one worker took the place of another, and
   the window stayed empty: 23 of 548 on GitHub (run 51338190726), and none of 840 since the worker waits.
3. **The person agrees to a new version**, and only the window in which they did is loaded again. Before
   that this window saves, and asks the other windows whether a form is open or something is not saved.
4. **Nothing else is stored**, above all no answer of a server. Addresses of the server, `build.json` and
   `sw.js` go past the worker.
5. **The worker is our own only until GoWebFrameWerks can do this**, monstercameron/GoWebFrameWerks#249. It
   gets no other task.
6. **A version that cannot start gives way to the one before.** That one stays on the device until the new one
   has started: its page is drawn and the household is read. The program says so itself (`hasStarted` in
   [index.html](../../cmd/cashflux-web/index.html), decided by `update.Start`), and the Keeper and file store
   write nothing earlier (`keep.Options.Ready` and `artifactstore.Files.Ready`), since the version before
   could not read it. A household that waits for its passcode, or that the device did not hand out, decides
   nothing yet. A program that ends or breaks before that has failed. It is tried twice, then every
   window gets the version before, and the broken one is not tried again until the server has another. A
   start that takes long, or a file that does not come, is no failure. The version number of the browser's
   databases (`browserstore`) must not go up while the version before can still come back, because that one
   could not open them any more: only after a release that can already open the higher number.
7. **When a new version finds the household damaged, or repaired with something possibly missing, the one before looks once.**
   It can be the fault of the version (`canAsk` in `index.html`). When the one before reads all of the household, it stays and
   the new one counts as broken. When it says that the household is damaged, may lack something, or that a newer CashFlux saved
   it, the new one comes back for good and shows the household or its ways out.

`-when-closed` of `tools/webrelease` lets a new version take over without a question when every window was
closed. It is off by default until enabled on a release build. In a window that saves nothing (a preview opened
with `?start=empty`), nobody is asked to open a new version, because loading the page again would lose
everything. This works between versions of the new app only: when the
current app is replaced, or comes back, its own worker and page decide, and there a version that waits takes
over once all windows are closed.

## Why the program is not packed

The program has 260 MB, and 45 MB with gzip. Storing the packed file and unpacking it in the worker would take
less room on the device. Measured on GitHub (run 51211970714, four processors, Chromium, three starts each,
middle one):

| | Heading after | Page four times slower |
| --- | --- | --- |
| Asked from the server, which says that nothing changed | 2.1 s | 8.0 s |
| Stored as the server sent it | 1.9 s | 8.1 s |
| Stored packed, unpacked by the worker | 5.4 s | 12.7 s |

A browser keeps the compiled program only for an answer that came from the server. Packed, it compiled
everything again each time, and what it kept grew from 106 to 445 MB. So the program is stored as it came.

The finished worker with the real program (run 51220108199, 261.5 MB): Home, Budgets, Transactions and a page
somebody made themselves start with the server switched off, each in a new process of the browser. The heading is
there after 1.8 s, and after 7.4 s with the page four times slower. The store takes 280 MB and the compiled program 51 MB.

## The first start, and memory

Measured by the owner of Accounts, also on GitHub with four processors and Chromium, on `/accounts` with the
sample household. Each start had a new browser, and a server on the same computer sent the program unpacked, so
the time of a real network comes on top. The middle one of five starts (run 51210734977, 257.9 MB):

| | Fetched | Compiled | Heading | First click answered |
| --- | --- | --- | --- | --- |
| Full speed | 0.77 s | 0.98 s | 4.61 s | 5.89 s |
| Page four times slower | 1.72 s | 2.57 s | 10.95 s | 12.96 s |

The second starts above were measured on Home and on other machines, so the two tables don't compare
directly.

**The process of the page needs 1328 to 1367 MB at its highest**, and 1160 to 1179 MB three seconds after
the heading (run 51216064813). Go's own memory is only 167 to 174 MB of it. That was Chromium on Linux; how much
Safari needs is not known.

Nobody has measured a phone yet.

## Safari

Safari deletes everything a site has stored when the site was not used for seven days, unless it is on the home
screen or was granted lasting storage. This concerns the household as well as the program. CashFlux will ask
for lasting storage once. Where it is refused, Settings will say so and show the way to a backup. Neither is
built yet.

## Going back to the current app

Serving the current app again is enough for the program: its worker is offered like any new version and clears
the stores of the new app away.

The household is another matter. From version 3 of the format on the current app refuses to open what the new app
has saved. So the new app will keep the household as it was in version 2, in the same step in which it saves
version 3 for the first time, and later saves will leave that copy alone. This is part of #695 and comes with
version 3.

A window of the new app that is still open then, knew version 3 and finds an older household will stop
and not write over it.

What a person has to be told before they go back:

> CashFlux can open your household as it was on 22 December. What you entered after that day is not in
> it. Download it first if you want to keep it.

The current app can't say this yet. Asking there needs a change of `main`, which waits for the owner. Until then,
going back is something for us and not for people at home.

## What is still open

- The first point of [PHONE_CHECKLIST.md](PHONE_CHECKLIST.md): whether it starts on an iPhone at all.
- The first start after the switch says what is new and that a copy was kept.
- Lasting storage, and two sentences in Settings: about it, and about starting without a network.
- A change of `main`, if a version that waits is never to take over by itself.
