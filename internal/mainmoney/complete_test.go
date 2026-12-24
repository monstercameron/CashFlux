// SPDX-License-Identifier: MIT

package mainmoney_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// apart are the packages that keep nothing of a household, or nothing in its data.
var apart = map[string]string{
	"backendrpc":  "what is sent to the server",
	"adminrpc":    "what the operator's console sends to the server and shows, nothing of it is saved",
	"loadgen":     "measures the server",
	"rpcprotocol": "what is sent between two parts of the app",
	"server":      "keeps data that it cannot read",
	"unusualeval": "example data",
}

// The reasons why another main currency leaves a number alone.
const (
	named    = "its currency is saved with it"
	account  = "it counts in the currency of its account"
	inside   = "it counts in the currency of the amount it belongs to, in the same record"
	printed  = "it is what a document says, as it says it"
	assisted = "it is what the assistant reads or writes in one answer, and is not saved"
	moment   = "it is a time"
	counter  = "it is a count"
	message  = "it is part of a message between programs"
	dollars  = "it is what the AI service costs, in billionths of a dollar whatever the main currency is"
	rule     = "a number of a rule, a workflow or a formula does not say what it counts, so nobody can convert it"
)

// left are the numbers that stay as they are, by package, type and name.
var left = map[string]string{
	"aispend.Bucket.unpricedCalls":                                  counter,
	"app.exchangeOAuthCode.expiresIn":                               moment,
	"app.installSessionCookie.expiresIn":                            moment,
	"app.queuedSyncMutation.baseVersion":                            counter,
	"app.syncMeta.version":                                          counter,
	"appstate.init.amount":                                          assisted,
	"assistantdata.Amount.minor":                                    assisted,
	"changes.HLC.wallMillis":                                        moment,
	"cloudoffer.Wire.monthAmount":                                   named,
	"cloudoffer.Wire.yearAmount":                                    named,
	"domain.AIRequest.atMost":                                       dollars,
	"domain.AIRequest.cost":                                         dollars,
	"domain.BalanceSnapshot.balanceMinor":                           named,
	"domain.Budget.limitHistory":                                    inside,
	"domain.Budget.periodBoosts":                                    inside,
	"domain.Budget.periodTopups":                                    inside,
	"domain.DebtMark.covers":                                        account,
	"domain.DebtMark.was":                                           account,
	"domain.DebtPaymentLink.escrowMinor":                            named,
	"domain.DebtPaymentLink.feesMinor":                              named,
	"domain.DebtPaymentLink.interestMinor":                          named,
	"domain.DebtPaymentLink.principalMinor":                         named,
	"domain.DebtRepair.after":                                       account,
	"domain.DebtRepair.before":                                      account,
	"domain.DocumentRow.amount":                                     printed,
	"domain.Holding.costBasisMinor":                                 named,
	"domain.Holding.currentPriceMinorPerShare":                      named,
	"domain.Lot.costBasisMinor":                                     inside,
	"domain.RealizedSale.basisMinor":                                named,
	"domain.RealizedSale.gainMinor":                                 named,
	"domain.RealizedSale.longTermGainMinor":                         named,
	"domain.RealizedSale.proceedsMinor":                             named,
	"domain.RealizedSale.shortTermGainMinor":                        named,
	"domain.Reconciliation.differenceMinor":                         account,
	"domain.RecurringCover.amountFormula":                           rule,
	"domain.RecurringCover.amountMinor":                             inside,
	"domain.SaleDetails.undatedGainMinor":                           inside,
	"domain.SoldLot.basisMinor":                                     inside,
	"domain.SoldLot.leftMinor":                                      inside,
	"domain.SoldLot.proceedsMinor":                                  inside,
	"domain.SweepRule.keepMinor":                                    account,
	"domain.SweepRule.minSweepMinor":                                account,
	"domain.TaskResolve.matchAmountMinor":                           "it is compared with an entry in the currency of that entry, or in the one saved with it",
	"domain.TaskResolve.matchToleranceMinor":                        "it is compared with an entry in the currency of that entry, or in the one saved with it",
	"domain.TxnTemplate.amountMinor":                                named,
	"importai.DecodeStatementExtraction.amount":                     printed,
	"importai.DecodeStatementExtraction.closing_balance":            printed,
	"importai.DecodeStatementExtraction.opening_balance":            printed,
	"importai.StatementBalances.closing_balance":                    printed,
	"importai.StatementBalances.opening_balance":                    printed,
	"importai.documentAccount.balance_at_end":                       printed,
	"importai.documentAccount.balance_at_start":                     printed,
	"importai.documentRow.amount":                                   printed,
	"importai.wireRow.amount":                                       printed,
	"importdraft.StatementMeta.closingMinor":                        printed,
	"importdraft.StatementMeta.openingMinor":                        printed,
	"jev.response.input_tokens":                                     counter,
	"kernel/apphost.PriceTool.amount":                               assisted,
	"kernel/assistant.sheetLine.amount":                             assisted,
	"kernel/assistant.sheetTotal.amount":                            assisted,
	"kernel/assistant.wish.amount":                                  assisted,
	"kernel/documents.balances.end":                                 printed,
	"kernel/documents.balances.off":                                 printed,
	"kernel/documents.balances.start":                               printed,
	"kernel/documents.edit.amount":                                  printed,
	"kernel/documents.layout.end":                                   printed,
	"kernel/documents.layout.start":                                 printed,
	"kernel/documents.outcome.amount":                               printed,
	"kernel/documents.outcome.balance":                              printed,
	"kernel/documents.part.amount":                                  printed,
	"kernel/documents.purchase.total":                               printed,
	"kernel/reports.keptAmount.minor":                               named,
	"kernelread/aibudget.open.atMost":                               dollars,
	"notifyfeed.Item.at":                                            moment,
	"notifyfeed.Item.dueAt":                                         moment,
	"notifyfeed.Item.from":                                          moment,
	"notifyfeed.Item.snoozedUntil":                                  moment,
	"notifyfeed.Item.to":                                            moment,
	"notifyhistory.Record.at":                                       moment,
	"prefs.Prefs.roundUpGranularityMinor":                           account,
	"reportsnap.LabelAmount.amount":                                 named,
	"reportsnap.Snapshot.expense":                                   named,
	"reportsnap.Snapshot.income":                                    named,
	"screens.accountBalanceWriteArgs.balance":                       assisted,
	"screens.accountTransferWriteArgs.amount":                       assisted,
	"screens.accountTransferWriteArgs.received_amount":              assisted,
	"screens.agToolsBenchmark.amount":                               assisted,
	"screens.agTxnFilter.max_amount":                                assisted,
	"screens.agTxnFilter.min_amount":                                assisted,
	"screens.assistantFinancialPreferences.budgetPaycheckMinMinor":  assisted,
	"screens.assistantFinancialPreferences.monthlyIncomeMinor":      assisted,
	"screens.assistantFinancialPreferences.roundUpGranularityMinor": assisted,
	"screens.assistantFinancialPreferences.sweepBufferMinor":        assisted,
	"screens.assistantFinancialSettings.flexBudget":                 assisted,
	"screens.assistantPaidOccurrence.paidAt":                        moment,
	"screens.assistantPlanDebt.yearlyRateBips":                      "it is a rate",
	"screens.assistantRetirementAssumptions.contribution":           assisted,
	"screens.assistantRetirementAssumptions.spend":                  assisted,
	"screens.transactionWriteArgs.amount":                           assisted,
	"serverlink.session.expiresIn":                                  moment,
	"serverlink.visit.expiresIn":                                    moment,
	"settings.PayoffBaseline.totalOwed":                             named,
	"smart.Digest.lastRun":                                          moment,
	"smart.Helper.lastRun":                                          moment,
	"smart.Helper.since":                                            moment,
	"smart.Settings.lastRun":                                        moment,
	"smart.Settings.snoozedUntil":                                   moment,
	"syncengine.ChangeBatch.baseSeq":                                counter,
	"syncengine.OutboxEntry.baseSeq":                                counter,
	"syncengine.StatusSnapshot.appliedSeq":                          counter,
	"syncengine.StoredConflict.serverHeadSeq":                       counter,
	"syncengine.WorkspaceCursor.appliedSeq":                         counter,
	"syncengine.WorkspaceCursor.snapshotSeq":                        counter,
	"unusual.Evidence.amount_minor":                                 message,
	"unusual.Evidence.delta_minor":                                  message,
	"unusual.Evidence.mad_minor":                                    message,
	"unusual.Evidence.typical_minor":                                message,
	"workflow.Action.transferAmount":                                account,
	"workflow.Action.step":                                          account,
	"workflow.Effect.transferAmount":                                account,
	"workflow.Effect.step":                                          account,
	"websync.PutSnapshot.coversSeq":                                 counter,
}

// same are the second types for a value: the one that a former page or the assistant reads it with.
var same = map[string]string{
	"kernel/reports.oldPlan.paidToDateMinor":      "uistate.TaxPlan.paidToDateMinor",
	"kernel/reports.oldPlan.priorYearIncomeMinor": "uistate.TaxPlan.priorYearIncomeMinor",
	"kernel/reports.oldPlan.priorYearTaxMinor":    "uistate.TaxPlan.priorYearTaxMinor",
	"kernelread.ReadDebtPlan.defaultExtraMinor":   "uistate.DebtConfig.defaultExtraMinor",
	"uistate.PlanningConfig.affordReserveMinor":   "bills.Keep.affordReserveMinor",
	"uistate.PlanningConfig.runwayBufferMinor":    "bills.Keep.runwayBufferMinor",
}

// amountName finds the names under which an amount may be saved as text or as another kind of number.
var amountName = regexp.MustCompile(`(?i)amount|minor|balance|price|costb`)

// Every number that is saved and could be an amount in the main currency is either converted, which the
// examples prove, or it is on a list that says why it stays. The numbers are found in the code by their
// type: every whole number of 64 bits, alone or in a list, as amounts are kept, and every other number
// and text with the name of an amount. A new one is on neither list, and this test fails until somebody
// decides. An amount saved as money.Money names its currency and does not come up here.
func TestEveryAmountIsConvertedOrLeftOnPurpose(t *testing.T) {
	converted := map[string]bool{}
	for _, e := range examples {
		for _, field := range e.fields {
			converted[field] = true
		}
	}
	found := storedNumbers(t)
	for field, at := range found {
		first, second := same[field]
		decided := 0
		for _, yes := range []bool{converted[field], left[field] != "", second} {
			if yes {
				decided++
			}
		}
		switch {
		case decided == 0:
			t.Errorf("%s: %s is saved and could be an amount without a currency. Save it as money.Money. If that cannot be, convert it when the main currency changes (package mainmoney, with an example in this test), or say in left why it stays", at, field)
		case decided > 1:
			t.Errorf("%s: %s is on two lists", at, field)
		case second && !converted[first]:
			t.Errorf("%s: %s stands for %s, which is not converted", at, field, first)
		}
	}
	for _, list := range []map[string]string{left, same} {
		for field := range list {
			if found[field] == "" {
				t.Errorf("%s is on a list and not in the code any more", field)
			}
		}
	}
	for field := range converted {
		if found[field] == "" {
			t.Errorf("an example names %s, which is not in the code", field)
		}
	}
	if len(found) < 100 {
		t.Errorf("found only %d numbers", len(found))
	}
}

// storedNumbers returns where each number stands, by package, type and the name it is saved under. A
// type inside a function goes by the name of the function.
func storedNumbers(t *testing.T) map[string]string {
	t.Helper()
	root := ".."
	found := make(map[string]string)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dir, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		dir = filepath.ToSlash(dir)
		if d.IsDir() {
			if apart[dir] != "" || d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		in := func(owner string, n ast.Node) {
			ast.Inspect(n, func(n ast.Node) bool {
				if fields, ok := n.(*ast.StructType); ok {
					for _, field := range fields.Fields.List {
						for _, name := range numberNames(field) {
							found[dir[:strings.LastIndex(dir, "/")]+"."+owner+"."+name] = set.Position(field.Pos()).String()
						}
					}
				}
				return true
			})
		}
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				in(decl.Name.Name, decl)
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					switch spec := spec.(type) {
					case *ast.TypeSpec:
						in(spec.Name.Name, spec)
					case *ast.ValueSpec:
						in(spec.Names[0].Name, spec)
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// numberNames returns the names under which a field is saved, when it could hold an amount.
func numberNames(field *ast.Field) []string {
	if field.Tag == nil {
		return nil
	}
	tag := reflect.StructTag(strings.Trim(field.Tag.Value, "`")).Get("json")
	saved, _, _ := strings.Cut(tag, ",")
	if tag == "" || saved == "-" {
		return nil
	}
	whole, other := false, false
	ast.Inspect(field.Type, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.StructType:
			return false // its fields come up by themselves
		case *ast.Ident:
			whole = whole || n.Name == "int64"
			other = other || n.Name == "int" || n.Name == "int32" || n.Name == "float64" || n.Name == "string" || n.Name == "Number"
		}
		return true
	})
	var out []string
	for _, name := range field.Names {
		label := saved
		if label == "" {
			label = name.Name
		}
		if whole || other && amountName.MatchString(label) {
			out = append(out, label)
		}
	}
	return out
}
