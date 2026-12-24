# About

Baseline: [pages/about.md](../pages/about.md). Issues #453, #454. No kernel area: the page shows fixed text and the version.

## 1. Question and kind

**What happens to my data?** On an ordinary day somebody wants the version for a bug report, or the licence. On a bad day they worry about who can see their money. The second question decides the order. A **Settings** page, read from top to bottom. It has four short sections, so the headings beside the text are the index; there is no second one.

## 2. The answer

One state, for everybody. The first sentence is the answer, the second a note under it:

> CashFlux is a budgeting app that keeps your data on **this device**.
> Cloud sync is off by default.

The sections below do not say it again: they begin with what follows from it.

It joins the old tagline and two of the three old chips. It does not claim whether sync is on right now, because the page reads no settings. Attention: never. No main action, no "More".

## 3. Wireframes

Phone, 360 px:

```
┌──────────────────────────────────┐
│ CashFlux                       🔔│
│ About                            │
│                                  │
│ CashFlux is a budgeting app that │
│ keeps your data on this device.  │
│ Cloud sync is off by default.    │
│ ──────────────────────────────── │
│ Privacy and your data            │
│ CashFlux is local-first. Your    │
│ financial data is stored on this │
│ device only. No account is …     │
│ You can export a full backup …   │
│ CashFlux collects no analytics … │
│ Back up your data                │
│ ──────────────────────────────── │
│ Cloud sync                       │
│ …                                │
│ Set up or turn off sync          │
│ ──────────────────────────────── │
│ AI features                      │
│ …                                │
│ Add or remove your key           │
│ ──────────────────────────────── │
│ This app                         │
│ A local-first, household-aware … │
│ Version                v1.19.162 │
│ Changes  See the full changelog ↗│
│ Source code   Source on GitHub  ↗│
│ CashFlux is open source, …       │
│ ▸ Read the license               │
│ Home  Transactions  Add  Budgets │
└──────────────────────────────────┘
```

Wide, from 56.25 rem. Between that and the phone the sections stay in one column:

```
┌ rail ──┬──────────────────────────────────────────────────────────────────┐
│ …      │ About                                                            │
│ Help   │ CashFlux is a budgeting app that keeps                           │
│ About  │ your data on this device. Cloud sync                             │
│        │ is off by default.                                               │
│        │ ──────────────────────────────────────────────────────────────── │
│        │ Privacy and      CashFlux is local-first. Your financial data is │
│        │ your data        stored on this device only. No account is …     │
│        │                  Back up your data                               │
│        │ ──────────────────────────────────────────────────────────────── │
│        │ Cloud sync       Cloud sync is off by default. When it is …      │
│        │ ──────────────────────────────────────────────────────────────── │
│        │ This app         Version                              v1.19.162  │
└────────┴──────────────────────────────────────────────────────────────────┘
```

A wide window adds only the second column. Text never gets wider than 64 characters.

## 4. Parts

| Part | Component and options | Data | Action |
| --- | --- | --- | --- |
| Head, answer | `design.Page` with `Title`, `Opening`: `design.Say("web.about.answer", design.Figure("place", …, design.Plain))` | fixed | |
| Each section | `widgets.SpecSection`: `Title`, `RuleStyle: RuleSubtle`, the standard heading width (the compact one does not stack on a phone, [GoWebFrameWidgets#235](https://github.com/monstercameron/GoWebFrameWidgets/issues/235)). No panels: this is a text, not a set of cards | | |
| Paragraphs | `h.P(ds.Prose, kit.Msg(key).Node(ctx))`, one per message | fixed | |
| Link at the end of a section | `kit.Link`, on a line of its own | | `/settings?view=data`, `/settings?view=cloud`, `/settings?view=ai` |
| Version, changes, source | `widgets.Descriptions`, `Inline: true`; the links are `kit.Link` with `External: true`, which opens a new tab and says so | `version.Label()` | the three addresses of the baseline, changelog and source |
| License | `kit.Disclosure`, `Quiet: true`, closed. Inside, the text of `LICENSE` word for word: one `h.P(ds.Prose, …)` with `lang="en"` per paragraph, in a `widgets.Stack` | a constant in `license.go` | |

The license is not a message, because a translation of it would not be the license. A test compares the constant with the file `LICENSE`, and the version on the page with `version.Label()`.

## 5. States

- **Loading, empty, failed, conflict, partial**: cannot happen. Nothing is read, so nothing is awaited.
- **Offline**: everything is there, now the license too. Only the two GitHub links need the internet; the browser says so in their tab.
- **Read-only member**: the same page, without the line about view-only, since there is nothing to change. The linked sections of Settings decide for themselves what a member may do.
- **Signed out on a hosted server**: the page has to open all the same, see section 9.

## 6. What moved, merged or went away

| Baseline | Now |
| --- | --- |
| Subtitle; "local-first budgeting · built in the open"; the three chips | The answer. "Tracking: None" is the third paragraph on privacy, "built in the open" the paragraph on the license |
| Tile "CashFlux" with the tagline | First paragraph of "This app" |
| Version, shown twice | Once, in "This app" |
| Privacy, cloud sync, AI: nine paragraphs | The same nine subjects in the same order, corrected where the code does something else, and one on what the assistant keeps back, see section 8 |
| "Settings → Data", "Settings → Cloud" as words | Still named in the text, and a link below it |
| "Add or remove your key in Settings → AI." | A link |
| Changelog, source | Links in the facts |
| "View license →" to GitHub | The license itself, on the page. The link goes away |
| `/privacy` as a second copy of the page | Leads to `/about`, where privacy comes first |
| "About & privacy" in the household menu | "About" in the menu. The household menu belongs to the shell |

New: the license can be read offline. Nothing is dropped.

**Who owns what.** About owns the version and the privacy promise; Help and the assistant's key form link here instead of wording it again, as #614 asks. Whether there is a newer version, and "Check for updates", stay in Settings for now, because About cannot act on them. When the shell gets its update notice, the status could become one more line under "Version".

## 7. Addresses and keys

`/about`, no parameters. `/privacy` leads there (`internal/webui/pages.go` has it). No keys of its own: Tab goes through the three links, the two GitHub links and the license, which Enter or Space opens. Focus goes to the title when the page opens, as everywhere. All targets are at least 44 px under a finger; `kit.Link` and `kit.Disclosure` see to it, and the pictures have to show it.

## 8. Copy

Keys start with `web.about.`. No plural forms. The last column says what differs from the old wording. "Corrected" sentences were changed because the code does something else (#614).

| Key | Text | Changed |
| --- | --- | --- |
| `title` | About | |
| `answer`, `answer.sync` | CashFlux is a budgeting app that keeps your data on {place}.<br>Cloud sync is off by default. | new sentence, old facts |
| `answer.place` | this device | |
| `privacy` | Privacy and your data | "&" |
| `privacy.local` | Your financial data is stored on this device. You need no account, and nothing is uploaded by default. Some servers that offer CashFlux ask you to sign in first. | corrected |
| `privacy.export` | You can export a full backup of your data at any time from Settings, under Data. The app works offline. It asks its own site for new versions. Nothing about you or your money is sent unless you turn on a feature that does. | corrected |
| `privacy.tracking` | CashFlux collects no analytics and no crash reports, and has no ads. | corrected |
| `privacy.link` | Back up your data | new |
| `sync` | Cloud sync | |
| `sync.off` | While cloud sync is off, only AI features can send financial data. | corrected |
| `sync.on` | When cloud sync is on (Settings, under Cloud), CashFlux sends an encrypted copy of your budget over HTTPS to the server you chose. The server cannot read your records. It does see the names of your households, your devices and when you sync. | corrected |
| `sync.control` | You can turn sync off at any time and delete the copy on your server without the app. | no "backend" |
| `sync.link` | Set up or turn off sync | new |
| `ai` | AI features | |
| `ai.key` | AI features use the provider you choose, such as OpenAI, with your own API key. | corrected |
| `ai.storage` | Your key is stored on this device. If you save it on your server instead, the server sends the requests for you and can read them. | corrected |
| `ai.usage` | An AI request carries what it needs for the answer. That can include single transactions, documents, and the photo of a receipt you want read. | corrected |
| `ai.limits` | In the assistant, “Totals only” keeps single payments and shops on this device. Helpers you let run by themselves send without asking each time. | new, in the words of the assistant's own design |
| `ai.link` | Add or remove your key | shorter |
| `app` | This app | was "Version & changelog" |
| `app.tagline` | Track spending, set budgets and goals, and see where your money goes, by yourself or as a household. | what the answer says already is left out |
| `app.version` | Version | |
| `app.changes`, `app.changelog` | Changes<br>See the full changelog | |
| `app.source`, `app.github` | Source code<br>Source on GitHub | |
| `license` | CashFlux is open source, released under the MIT License. | |
| `license.read` | Read the license | was "View license" |

## 9. Missing

**9a. Decided** ([DECISIONS.md](../DECISIONS.md), section 5): the page never promises what the code does not do, so the statements that #614 lists are corrected in section 8. "Totals only" and helpers that run by themselves are the words of the new Assistant; its page has to keep them true. "Off by default" in the answer stays: on a hosted server, too, nothing is sent before the person has set a passcode. Settings has to keep it so.

**9b. From the coordinator**

- `"internal/version"` in `webAllowed` (`tools/kernelgate/source.go`), so that the page may call `version.Label() string`. Agreed.
- #643: when the new interface gets the sign-in screen of hosted servers, `/about` and `/privacy` stay outside it. People should be able to read the privacy text before they make an account.
- Settings needs the sections `data`, `cloud` and `ai` under these names.

**9c. Shared parts, Widgets, Werks**: nothing. Help, Plans and Setup have running text too and should use the same pair, `SpecSection` and `ds.Prose`.

**9d. To think about**: the app contains fonts and libraries under licenses that ask to be named. No page does that. A second disclosure under the license, "Work by others", would be the place; the list should be generated when the app is built, not typed here.
