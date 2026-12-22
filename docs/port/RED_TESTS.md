# Browser tests that are red on the port branch

These are the tests that only run as js/wasm (`bash tools/wasm-test.sh ./internal/app`). This page lists
those that fail on `port/gowebframewerks` now, who repairs each one, and with which commit.

- The list only gets shorter. A row goes when its repair has landed and the test has passed on the branch.
- A new red test is not added here. It stops the commit that brings it. Since December 22, 2026, a commit
  that adds or changes a browser test lands only after that test has run by name in a browser.
- "Red on main too" explains a test and does not excuse it. A wrong amount still gets a repair.
- A run that was ended because it took too long says nothing about the tests after the one that hung.

**State:** December 22, 2026, 17:20, on `729a476b7`. Screens: [run 51183927222][screens], the whole
package, on the branch and on `main` (`7eadd6e81`, v1.19.162). App: single tests by name in
[run 51180682874][app], because the whole package did not run to its end (see the first row of "Saving").
Everything else with browser tests (`ui`, `uistate`, `store`, `localdb`, `atrest`, `browserstore`, `ai`,
`accountpicker`, `styles`) was green in [run 51171066814][rest], on `09527f1f8`.

[screens]: https://github.com/monstercameron/CashFlux/actions/runs/51183927222
[app]: https://github.com/monstercameron/CashFlux/actions/runs/51180682874
[rest]: https://github.com/monstercameron/CashFlux/actions/runs/51171066814

## Saving, balances, undo and sync

| Test, line | Expected | Is | Red on main | Cause | Issue | Owner | Repair |
|---|---|---|---|---|---|---|---|
| `TestAdminEntryAndPageUseTheSession` (app, `adminprobe_adapter_wasm_test.go`) | the list of users ends | asks the server for ever and stops every test after it | no, new | **Fault in the code:** the kernel went on asking while a server said "there are more", also when it sent nobody new | #458 | Kernel L | `affba9870`, and `9830af4c6` for the test |
| `TestActivityHostUndoStandsOnTheChangeItTakesBack` (screens, `activity_prepared_host_wasm_test.go:71`) | an account is saved | "scope is invalid" | no, new | Fault of the test: its account has no scope. What the lines after it say is not known yet | #594 | Kernel L | coming |
| `TestActivityHostUndoesACommand` (screens, `:188`) | the history opens beside the page | "render fixture ownership contention" | no, new | Fault of the test: it opens a second page while the first is open. The undo itself passes before that line | #594 | Kernel L | coming |
| `TestAFailedReplacementLeavesTheHouseholdSaving` (app, `workspace_commit_wasm_test.go:110`, six ways) | a replacement that fails changes nothing, says so, and saving goes on | it was saved, nothing was said, saving was off | the test is new | Fault of the test: the failure it ordered hit another write, so the replacement succeeded. By itself it passes. Two counter-tests show that a real one is noticed | #651 | Money: books | `a3df2d05` |
| `TestCSADDStorageFailureUsesCatalogAndKeepsFormOpen` (screens, `budgetaddform_csadd_wasm_test.go:420`) | "could not be saved", and the form stays open | other words, and the form stays open | no | Old rule: a household that cannot be read refuses the budget before anything is written. `c629fe47` then says in words that the household could not be read, not that you may only look | #718 | Kernel J | `e386ae12`, `c629fe47` |

## The rest

| Test, line | Expected | Is | Red on main | Cause | Issue | Owner | Repair |
|---|---|---|---|---|---|---|---|
| `TestSmartImportReviewAndAccountPlacement` (screens, `import_smartimport_wasm_test.go:216`, four ways) | the file goes to the AI service | nothing is sent, and the dialog says that OpenAI could not read it | no | Both: requests need a key that was entered for this address, which the test did not do; and the dialog gave a **wrong reason**, which is the fault in the code | #701 | Kernel J | `22097d52` |
| `TestImportUXReviewAutoShownAndFooter` (screens, `import_ux_wasm_test.go:145`) | the button waits while the file is read | nothing was sent, so nothing waits | yes, at `:171` for another reason | The same as above, and an old rule: the button now names the account that is missing | #701 | Kernel J | `22097d52`, `e386ae12` |
| `TestImportSmartPlusSendsAggregatedHistoryToAI` (screens, `import_category_smart_wasm_test.go:91`) | the longer sentence about past choices | the shorter one | yes | Old rule: the sentence was shortened on purpose; it still comes before anything is sent | #295 | Kernel J | `e386ae12` |
| `TestMergeDuplicateToolShowsSurvivorAndUsesCanonicalMerge` (screens, `chat_agent_transaction_writes_wasm_test.go:141`) | two entries become one | "the dataset is not open yet" | no | Old rule: merging goes through the kernel, which needs an open household with the account of the entries | #295 | Kernel J | `e386ae12` |
| `TestRuleFormNewCategoryAndKindFilteredPaths` (screens, `category_actions_cat345_wasm_test.go:143`) | no income category in the list for a rule | Salary is in it | yes | Old rule: the form now offers income categories for money that comes in and spending ones for money that goes out, and the test looked at another list | #562 | Kernel I | `a3b21e2f` |
| `TestSOLP2NotificationCheckTime3300` (app, `persist_solp2_wasm_test.go:646`) | the check takes at most 150 ms | 130 to 244 ms, as fast as the runner is | yes | Fault of the test: the limit measured the runner. It is now compared with reading the same rows in the same run | #746 | Page: Notifications | `88093a40` |

`e386ae12` and `22097d52` have passed by name in a browser
([run 51183646900](https://github.com/monstercameron/CashFlux/actions/runs/51183646900)); they wait for their train.

## Off the list today

These were red on December 22 and passed on `729a476b7` after their repair.

| Test | What it was | Repair |
|---|---|---|
| `TestINT3WeeklyPlanUsesViewedBaseAfterMidmonthChange` | **Fault in the code (#706).** A weekly limit had been raised from $500.00 to $600.00 during the month. The plan of the viewed week said **$489.25**, worked out with the $500.00 of the 1st; right is **$587.10**, with the $600.00 of that week. Red on main too, with the same two figures | `97fabaa14` |
| `TestLOCKREGFreshAppLockBudgetSurvivesReloadAndUnlock` | **Fault in the code (#710).** Settings read while the budget was locked were given again right after unlocking, and a change in that moment wrote the defaults over the saved ones. `main` still has it, and the repair fits there by itself ([run 51183075250](https://github.com/monstercameron/CashFlux/actions/runs/51183075250)) | `54f608215` |
| `TestGoalContributionHostOverflowDeletedGoalAndCurrencyConflictDoNotMutate` | **Fault in the code (#711).** Money was set aside for a goal that cannot count it. Not run again on the branch yet, as the app package hung | `1bc7fb99e` |
| `TestV5SUMCategoryFilterSelectionAndScope`, `TestTCS2CategoryPathsUseLiveReviewConfirmation` | Old rules: with a category chosen only that one is listed (#158), and somebody who picks a category for a split entry is asked first (#65). Beside it a **fault in the code (#707)** that no test had noticed: the one category stood under "All categories". Both red on main | `2fd4fac0b` |
| `TestHOSTGATEPullUpdatesMountedLoadingGate`, `TestLegacyMigrationLoadsPromptsEncryptsAndRefusesDowngrade`, `TestQBANBannerFlowsBeforeAppAndHideKeepsQuarantineCopy` | Old rule: the passcode form is a real form now, and the banner has one line more | `86f05db8e` |
| `TestENC35CookieExchangeAndOAuthCode` | Old rule. Not run again on the branch yet, as the app package hung | `8af880e56` |
| `TestBR2CardFigures…`, `TestBR2ProjectionCommitments…`, `TestCSCOVERRow…`, `TestAssistantGoalCoach…`, `TestCSCALWeekHeader…`, `TestCSCALWeekRow…`, `TestR4CWhoHeader…`, `TestR1HToday…`, `TestR3MCalendarMoney…`, `TestR4CalendarScheduled…` | Old rules, decided since. All red on main | `9f0858d79` |
| `TestR1ACountLine…`, `TestUXT1CategoryLegend…`, `TestV5SUMCategoryBreakdown…`, `TestR4ASearchAllDates…` | Fault of the tests: "this month" with dates written down for October. They passed only while a test before them had left its filter behind | `9f0858d79` |
