# Browser tests that are red on the port branch

These are the tests that only run as js/wasm (`bash tools/wasm-test.sh ./internal/app`). This page lists
those that fail on `port/gowebframewerks` now, who repairs each one, and with which commit.

- The list only gets shorter. A row goes when its repair has landed and the test has passed on the branch.
- A new red test is not added here. It stops the commit that brings it. Since December 22, 2026, a commit
  that adds or changes a browser test lands only after that test has run by name in a browser.
- "Red on main too" explains a test and does not excuse it. A wrong amount still gets a repair.
- A run that was ended because it took too long says nothing about the tests after the one that hung.

**State:** December 22, 2026, 19:50. All browser tests ran to their end in [run 51196145282][all], on
`5f5513263` with the change of the exchange rates (#650) on top, which has not landed. One is red in the app
package and three in the screens, and all four are below. All others (`ui`, `uistate`, `store`, `localdb`,
`atrest`, `browserstore`, `ai`, `accountpicker`, `styles`) are green. What `main` does was seen in
[run 51183927222][screens] (`7eadd6e81`, v1.19.162).

[all]: https://github.com/monstercameron/CashFlux/actions/runs/51196145282
[screens]: https://github.com/monstercameron/CashFlux/actions/runs/51183927222

## Saving, balances, undo and sync

| Test, line | Expected | Is | Red on main | Cause | Issue | Owner | Repair |
|---|---|---|---|---|---|---|---|
| `TestActivityHostUndoStandsOnTheChangeItTakesBack` (screens, `activity_prepared_host_wasm_test.go:71`) | an account is saved | "scope is invalid" | no, new | Fault of the test: its account has no scope. What the lines after it say is not known yet | #594 | Kernel L | coming |
| `TestActivityHostUndoesACommand` (screens, `:188`) | the history opens beside the page | "render fixture ownership contention" | no, new | Fault of the test: it opens a second page while the first is open. The undo itself passes before that line | #594 | Kernel L | coming |
| `TestAFailedReplacementLeavesTheHouseholdSaving` (app, `workspace_commit_wasm_test.go:110`, six ways) | a replacement that fails changes nothing, says so, and saving goes on | it was saved, nothing was said, saving was off | the test is new | Fault of the test: the failure it ordered hit another write, so the replacement succeeded. By itself it passes. Two counter-tests show that a real one is noticed | #651 | Money: books | `db164b8b` |

## The rest

| Test, line | Expected | Is | Red on main | Cause | Issue | Owner | Repair |
|---|---|---|---|---|---|---|---|
| `TestRuleFormNewCategoryAndKindFilteredPaths` (screens, `category_actions_cat345_wasm_test.go:143`) | no income category in the list for a rule | Salary is in it | yes | Old rule: the form now offers income categories for money that comes in and spending ones for money that goes out, and the test looked at another list | #562 | Kernel I | `a3b21e2f` |
| `TestSOLP2NotificationCheckTime3300` (app, `persist_solp2_wasm_test.go:646`) | the check takes at most 150 ms | 130 to 244 ms, as fast as the runner is | yes | Fault of the test: the limit measured the runner. It is now compared with reading the same rows in the same run | #746 | Page: Notifications | `88093a40` |

`TestSOLP2` was under its limit in the last two full runs. It stays here until its repair has landed, because
that depends on the runner.

## Off the list today

These were red on December 22 and have passed on the branch after their repair.

| Test | What it was | Repair |
|---|---|---|
| `TestSmartImportReviewAndAccountPlacement`, `TestImportUXReviewAutoShownAndFooter` | **Fault in the code (#701).** When there was no key for the address, the dialog said that OpenAI could not read the file, though nothing had been sent. The tests also had no key for the address | `503b5273e`, `a01159a53` |
| `TestImportSmartPlusSendsAggregatedHistoryToAI`, `TestMergeDuplicateToolShowsSurvivorAndUsesCanonicalMerge` | Old rules: a sentence was shortened on purpose, and merging needs an open household | `a01159a53` |
| `TestCSADDStorageFailureUsesCatalogAndKeepsFormOpen` | Old rule: a household that cannot be read refuses the budget before anything is written. That it says so in the right words comes with #718 | `a01159a53` |
| `TestAdminEntryAndPageUseTheSession` | **Fault in the code (#458).** The list of users of a server was asked for without end while the server said "there are more" and sent nobody new. It also stopped every app test after it | `abfc792a2`, and `a35e35c36` for the test |
| `TestINT3WeeklyPlanUsesViewedBaseAfterMidmonthChange` | **Fault in the code (#706).** A weekly limit had been raised from $500.00 to $600.00 during the month. The plan of the viewed week said **$489.25**, worked out with the $500.00 of the 1st; right is **$587.10**, with the $600.00 of that week. Red on main too, with the same two figures | `97fabaa14` |
| `TestLOCKREGFreshAppLockBudgetSurvivesReloadAndUnlock` | **Fault in the code (#710).** Settings read while the budget was locked were given again right after unlocking, and a change in that moment wrote the defaults over the saved ones. `main` still has it, and the repair fits there by itself ([run 51183075250](https://github.com/monstercameron/CashFlux/actions/runs/51183075250)) | `54f608215` |
| `TestGoalContributionHostOverflowDeletedGoalAndCurrencyConflictDoNotMutate` | **Fault in the code (#711).** Money was set aside for a goal that cannot count it. | `1bc7fb99e` |
| `TestV5SUMCategoryFilterSelectionAndScope`, `TestTCS2CategoryPathsUseLiveReviewConfirmation` | Old rules: with a category chosen only that one is listed (#158), and somebody who picks a category for a split entry is asked first (#65). Beside it a **fault in the code (#707)** that no test had noticed: the one category stood under "All categories". Both red on main | `2fd4fac0b` |
| `TestHOSTGATEPullUpdatesMountedLoadingGate`, `TestLegacyMigrationLoadsPromptsEncryptsAndRefusesDowngrade`, `TestQBANBannerFlowsBeforeAppAndHideKeepsQuarantineCopy` | Old rule: the passcode form is a real form now, and the banner has one line more | `86f05db8e` |
| `TestENC35CookieExchangeAndOAuthCode` | Old rule. | `8af880e56` |
| `TestBR2CardFigures…`, `TestBR2ProjectionCommitments…`, `TestCSCOVERRow…`, `TestAssistantGoalCoach…`, `TestCSCALWeekHeader…`, `TestCSCALWeekRow…`, `TestR4CWhoHeader…`, `TestR1HToday…`, `TestR3MCalendarMoney…`, `TestR4CalendarScheduled…` | Old rules, decided since. All red on main | `9f0858d79` |
| `TestR1ACountLine…`, `TestUXT1CategoryLegend…`, `TestV5SUMCategoryBreakdown…`, `TestR4ASearchAllDates…` | Fault of the tests: "this month" with dates written down for October. They passed only while a test before them had left its filter behind | `9f0858d79` |
