# Server admin

Baseline: [pages/admin.md](../pages/admin.md). Issues: #459 (page), #460 (phone). Shared parts: [KIT.md](../KIT.md). Kernel area `admin`, not moved yet (#457).

## 1. Question and kind

**Is my server in order, and is anybody waiting for me?** Kind: **settings**, with parts one below the other; three parts need no index.

On an ordinary day a sentence answers it. On a bad day a person says "it does not let me in" or "it does not sync", and the operator looks for that person, sees one word (suspended, never synced, payment late), and goes to the console to act.

**Can the page go?** No, but it stays small. It is for looking, with the sign-in the app already has. The console at `/console/` is for doing.

| | This page | The console |
|---|---|---|
| Looks at | who is waiting, the figures, the users | the same, one user in detail, the audit log |
| Changes | nothing | everything |
| Signs in with | the app's connection to the server | an owner's username and password |

So the page has no commands. An app that every member of a household uses should not carry a second set of buttons for running a server. The page says "users" like the console: "member" means the household and "account" means the bank.

## 2. The answer

From `Overview`: is the server all right, and if not, what is wrong and since when. The first sentence is large, the others are notes under it. Counts have thousands separators.

| State | First sentence | Notes |
|---|---|---|
| Nobody waits | Your server is running, and nobody is waiting for access. | It has **42 users**. |
| Somebody waits | **2 devices** are waiting for access. | Your server is running and has **42 users**. |
| No users yet | as above | It has no users yet. (No list of users then.) |
| `Waiting` is nil: the server does not say, or that request failed | Your server is running. | It has **42 users**. Who is waiting could not be checked. |
| No answer (`admin.problem.unreachable`) | Your server does not answer. | Last answer: 2:24 PM. What you see below is from then. |
| Another problem | Something is wrong with your server. | the same |
| Not `Granted` | None; the body says why (section 5) | |

In trouble, "attention" says what to do about it, or the problem in the kernel's words, with **Try again**, which reads "Checking" while the server is asked. The note about the last answer is there only when this visit had one. The page does not know when the trouble began, so it says when all was well last and claims no more. Otherwise there is no "attention": the one thing to act on is the answer itself, and its list comes next.

## 3. Wireframes

Left the page at 360 px, in the middle its end, right somebody who is not an owner.

```
┌────────────────────────────────┐ ┌────────────────────────────────┐ ┌────────────────────────────────┐
│ CashFlux                    🔔 │ │ sam                  Suspended │ │ CashFlux                    🔔 │
│ Server admin                   │ │ 2 devices   Joined Nov 9       │ │ Server admin                   │
│                                │ │ Device user       Never synced │ │                                │
│ 2 devices are waiting for      │ │ ends in 7fK2                   │ │       Only for the owner       │
│ access.                        │ │ 1 device    Joined Dec 1       │ │         of the server          │
│ Your server is running and has │ │ [Show more users]              │ │ Whoever runs it can make you   │
│ 42 users.                      │ └────────────────────────────────┘ │ an owner in its console.       │
│ ┌ Waiting for access 2 ──────┐ │ ┌ The server ────────────────────┐ │                                │
│ │ Names the devices give …   │ │ │ Stored files            3.2 GB │ │                                │
│ │ Firefox on Windows         │ │ │ AI requests today        1,204 │ │                                │
│ │ Asked at 2:22 PM           │ │ │ AI tokens today         96,300 │ │          [Go to Home]          │
│ │ Ends at 2:32 PM            │ │ │ Checked                2:24 PM │ │                                │
│ └────────────────────────────┘ │ └────────────────────────────────┘ │                                │
│ ┌ Users ─────────────────────┐ │                                    │                                │
│ │ [Search users            ] │ │ ┌ Subscriptions ─────────────────┐ │                                │
│ │ maya@example.com           │ │ │ Active                      31 │ │                                │
│ │ Synced today  Owner        │ │ │ On trial                     4 │ │                                │
│ │ Pays yearly  3 devices …   │ │ │ Payment late                 2 │ │                                │
│ └────────────────────────────┘ │ └────────────────────────────────┘ │                                │
└────────────────────────────────┘ └────────────────────────────────┘ └────────────────────────────────┘
```

Until 64 rem, The server and Subscriptions stand side by side below the users, on a phone one below the other. From 64 rem: waiting requests over the full width; below them Users at the left (two thirds), The server and Subscriptions one under the other at the right. The order in the markup stays that of the phone.

#460 asks for users as cards with the status first. They are rows, because users are compared; a status that matters stands on the first line at the right edge, where every list has its reading.

## 4. Parts

`Page(area admin.API) router.PageFunc`. Both parts are read with `design.ReadBy`, and a "round" that goes up with each check makes them load again. The body is a `h.Key` on `Overview.Access`: the parts below only exist while it is `Granted`, and nothing is asked for the users before.

| Part | Component and options | Data | Action |
|---|---|---|---|
| Frame | `design.Page`; no `ViewOnly`, the page changes nothing for anybody | | |
| Console | `Opening.Links`, a quiet link under the answer: the page is for looking, and the way out of it is no main action | `Overview.ConsoleURL`, always absolute, so that the router leaves it alone | opens the console in a new tab (`target=_blank`, `rel=noopener`); left out when the address is not known |
| Check again | a second link beside it, which reads "Checking" until the answer is there. It is no menu: one entry needs none | | `area.Forget()`, then both load again |
| Waiting for access | `design.Rows` with one `Group{Title, Count, Note}` and `Row{Title, Facts}`; not there when nobody waits | `Waiting.Requests`, at most 10; `Waiting.Count` in `Group.Count` | "See all of them in the console" when there are more |
| Users | `design.Rows` with one `Group{Title, More}`; the answer already says how many there are | `Users.Rows`, `Users.More` | "Show more users" raises `View.Count` by 50. How many are left is not known |
| Search | `design.Filters{Search, KeepSearch: true}`, no filters | `q` | |
| The server | "AI requests", because the old "Requests today" read like visits; panel with `widgets.Descriptions{Inline: true}` | `Files`, `AI`, `Checked` | |
| Subscriptions | the same; there only when `Billing != nil` | `Billing` | |

**A user's row.** Title: `Name`. Reading, from `Status`, so that one word says what matters most: `Suspended` and `PaymentLate` amber, `NeverSynced` in ink. `Synced` is the usual state and therefore the first fact, `Unknown` says nothing. Facts, only those that apply: Owner / Can only look; the plan; {count} devices; Joined {day}. No link and no buttons: the console has no address for one user, and a button on each row that opens the same start page would promise too much. A name that is an address wraps, it is never cut.

## 5. States

| State | What is shown |
|---|---|
| Loading | `design.Load`: four lines for the overview, then eight for the users |
| `NoServer` | `EmptyOpts`: "This app has no server", **Connect a server** → `/settings?view=cloud` |
| `SignedOut`, also when the sign-in ran out | "Sign in to see your server", **Sign in** → `/settings?view=cloud` |
| `Refused` | "Only for the owner of the server", **Go to Home** |
| `Unsupported` | "This server has no admin page": older servers, and servers inside another app |
| The server speaks of more users than it sends | a message above the list; no "Show more users", and no "No user matches" |
| Asked again | what is there stays; the link reads "Checking" |
| The overview failed | the answer says it (section 2); what was loaded before stays, and the list of users does not say it a second time |
| Only the users failed | the list of the same search stays, with "This list is older" and "Try again"; without one, `design.Load` |
| **Access lost later** | what was loaded **goes away**. Access is a value of the answer and not an error, because `design.Load` keeps old data when an error comes. Users answers with `Access` too. When it is not `Granted`, that reason counts for the whole page until a later "Check again" lets the person in, so that nothing comes back in between |
| No user matches; partial | "No user matches", **Clear search**; a figure the server does not send is left out, never 0 |

**The server decides.** Each request carries the person's own credential and the server checks it each time. The page holds no permission of its own; hiding the menu entry or a part is only tidiness and protects nothing. A role in the household changes nothing either: somebody who may only look at the budget can be the owner of the server. What came from the server stays in memory, belongs to one server and one sign-in, and is forgotten on `Forget`, on another sign-in and when access is lost. It is never written into the household's data, a backup or a log, and the assistant does not see it.

## 6. What changed

| Before | Now |
|---|---|
| Nine tiles in one grid | The answer, and two short lists. Subscriptions only when the server takes payments: 0 of everything says nothing to somebody with a server at home |
| Est. MRR | "Income per month" in Subscriptions, with what it includes. **Not shown until the server sends a right figure** (#542) |
| Past due and canceled in red | Late payments amber in the user's row, ink in the list. Canceled is not an error |
| "Stats as of" and "fetched at", twice, "cached" | "Checked at 2:24 PM", once, and "since midnight UTC" at the figures of today |
| Table with email, provider, plan, status, joined | Rows. The status is part of the plan's fact, and late payment is the reading. Provider is dropped: nobody acts on it here, and the console has it |
| The first 50 users | Search, and 50 more at a time |
| A server that does not answer is an error in place of the page | It is the answer of the page, with the last figures below |
| "Sign in" and "not allowed" for the same answer | Two states |

New: who is waiting for access, because a request ends after ten minutes and nobody sees it unless the console is open; suspended, last sync, devices and role, which the server already sends. Not here, and still in the console: approving and rejecting, one user in detail, usage per user with the estimated cost, all changes, moving data, the audit log, the first owner.

## 7. Addresses and keys

`/admin`, `?q=<text>`. The search also finds usernames, emails, workspaces and devices, so a workspace id from an error message leads to its user. How many rows are shown is not in the address. `/` goes to the search; arrows move between titles as in every list. There is no `n`: nothing is added here. The page does not ask again by itself. The server notes every look in its audit log, and a page left open would fill it. Requests show the time they end, so an old list is never wrong about them.

## 8. Copy

Keys start with `web.admin.`. Plural forms are written one / other.

| About | Key and text |
|---|---|
| page | `title` Server admin<br>`console` Open the console<br>`again` Check again<br>`checking` Checking<br>`home` Go to Home |
| answer | `answer.runs` Your server is running.<br>`answer.none` Your server is running, and nobody is waiting for access.<br>`answer.waiting` {number} device is waiting for access. / {number} devices are waiting for access.<br>`answer.noUsers` It has no users yet.<br>`answer.users` It has {number} user. / It has {number} users.<br>`answer.runsWith` Your server is running and has {number} user. / Your server is running and has {number} users.<br>`answer.runsEmpty` Your server is running and has no users yet.<br>`answer.unchecked` Who is waiting could not be checked. |
| trouble | `trouble.silent` Your server does not answer.<br>`trouble.wrong` Something is wrong with your server.<br>`trouble.since` Last answer: {time}. What you see below is from then.<br>`trouble.check` Check that it is running and that you are online.<br>`trouble.said` {problem}<br>`trouble.retry` Try again |
| waiting | `waiting` Waiting for access<br>`waiting.note` These are the names the devices give themselves. Approve a device in the console only if you know whose it is.<br>`waiting.asked` Asked at {time}<br>`waiting.ends` Ends at {time}<br>`waiting.all` See all of them in the console<br>`waiting.unnamed` Device without a name |
| users | `users` Users<br>`users.search` Search users<br>`users.more` Show more users<br>`users.old` This list is older<br>`users.incomplete` Your server did not send all of its users, so this list may not be complete.<br>`users.none` No user matches<br>`users.clear` Clear search<br>`user.device` Device user, ends in {end}<br>`user.unnamed` User, ends in {end} |
| a row | `status.suspended` Suspended<br>`status.late` Payment late<br>`status.never` Never synced<br>`status.synced` Synced {day}<br>`role.owner` Owner<br>`role.viewer` Can only look<br>`plan.monthly` Pays monthly<br>`plan.yearly` Pays yearly<br>`plan.other` Plan: {name}<br>`plan.trial` On trial<br>`plan.canceled` Canceled<br>`devices` {count} device / {count} devices<br>`joined` Joined {day} |
| the server | `server` The server<br>`server.files` Stored files<br>`server.requests` AI requests today (UTC)<br>`server.tokens` AI tokens today (UTC)<br>`server.checked` Checked |
| subscriptions | `subs` Subscriptions<br>`subs.active` Active<br>`subs.trial` On trial<br>`subs.late` Payment late<br>`subs.canceled` Canceled<br>`subs.income` Income per month<br>`subs.incomeNote` Active subscriptions at the price of their plan, before fees. A yearly one counts as a twelfth.<br>`subs.unpriced` It leaves out {count} subscription that has no known price. / It leaves out {count} subscriptions that have no known price. |
| nothing to see | `noServer.title` This app has no server<br>`noServer.text` This page is for people who run a CashFlux server.<br>`noServer.do` Connect a server<br>`signedOut.title` Sign in to see your server<br>`signedOut.text` Use the sign-in of the server's owner.<br>`signedOut.do` Sign in<br>`refused.title` Only for the owner of the server<br>`refused.text` Whoever runs it can make you an owner in its console.<br>`unsupported.title` This server has no admin page<br>`unsupported.text` It may be an older version, or part of another app. |

Problem codes, worded in `internal/i18n`: `admin.problem.unreachable` The server does not answer. Check that it is running and that you are online. `admin.problem.failed` The server answered with an error ({status}). `admin.problem.unreadable` The server's answer could not be read.

## 9. Missing

**9a.** The interface is `internal/kernel/admin/api.go`, and its comments are the rules. `New(k, server)` takes a `Server`, which `internal/adminclient` is, with the credential of the current session and not the one in the settings. An app without one says "This app has no server".

**9b. The coordinator**
- A sign-in to a server in the new app. Until then `cmd/cashflux-web` has no `Server` to hand over. A preview has a made-up one at `/admin?server=example`: it answers inside the page, asks no address, and the page says "Example data". It needs the build tag `preview`, and `TestNoExampleServerForUsers` shows that no build for users has it.
- A kind of error for the world outside: `kernel.ErrUnavailable`. Sync and the assistant need it too.
- The menu entry "Server admin" under "Set up", there only while `Access` is `Granted`, taken away when it is not. Something like `shell.Options.ServerAdmin rx.Getter[bool]`. The shell does not list the page at all today.

**9c. Shared parts:** none. `Clock`, `Moment`, `Bytes` and `Decimal` do what is needed.

**9d. The server** (`internal/server`, nobody's lane so far)
- Income from subscriptions, right and with its currency (#542). Until then `Income` stays nil.
- `operator bool` in `GET /v1/me`, for the menu entry. Today the app finds out by asking for the overview, which the server notes as a refused attempt for everybody who is not an owner.
- Later, an address for one user in the console, such as `/console/?user=<id>`. Then titles in the list become links.

**9e.** Settings owns connecting and signing in: this design uses `/settings?view=cloud` and follows if Settings names it otherwise. Nothing is missing in Werks and Widgets.
