// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// allAccountKinds lists every account variant a person can add in the form.
var allAccountKinds = []struct {
	name string
	kind domain.AccountType
	debt bool
}{
	{"checking", domain.TypeChecking, false},
	{"debit", domain.TypeDebit, false},
	{"savings", domain.TypeSavings, false},
	{"cash", domain.TypeCash, false},
	{"credit_card", domain.TypeCreditCard, true},
	{"line_of_credit", domain.TypeLineOfCredit, true},
	{"loan", domain.TypeLoan, true},
	{"personal_loan", domain.TypePersonalLoan, true},
	{"mortgage", domain.TypeMortgage, true},
	{"investment", domain.TypeInvestment, false},
	{"retirement", domain.TypeRetirement, false},
	{"crypto", domain.TypeCrypto, false},
	{"property", domain.TypeProperty, false},
	{"vehicle", domain.TypeVehicle, false},
	{"other_owned", domain.TypeOther, false},
	{"other_debt", domain.TypeOther, true},
}

func seedCustomFields(t *testing.T, app *webuitest.App) {
	t.Helper()
	kerneltest.Seed(t, app.Fixture, kernel.CustomFields,
		customfields.Def{ID: "cf-1", Key: "branch_code", Label: "Branch code", EntityType: "account", Type: customfields.TypeText},
		customfields.Def{ID: "cf-2", Key: "tier_rank", Label: "Tier rank", EntityType: "account", Type: customfields.TypeNumber},
		customfields.Def{ID: "cf-3", Key: "review_on", Label: "Review date", EntityType: "account", Type: customfields.TypeDate},
		customfields.Def{ID: "cf-4", Key: "perk_tier", Label: "Perk tier", EntityType: "account", Type: customfields.TypeSelect, Options: []string{"Silver", "Gold"}},
		customfields.Def{ID: "cf-5", Key: "paperless", Label: "Paperless", EntityType: "account", Type: customfields.TypeBool},
	)
}

func switchOn(s *webuitest.Screen, label string) bool {
	val, _ := s.Find("switch", label).Attr("aria-checked")
	return val == "true"
}

func expandMore(s *webuitest.Screen) {
	if len(s.QueryAll(`[role="dialog"] textarea`)) == 0 && has(s, "More choices")() {
		inDrawer(s, "More choices")
	}
}

// dialogFieldLabels returns every visible labeled control in the open drawer (excluding radio option labels).
func dialogFieldLabels(s *webuitest.Screen) []string {
	var out []string
	add := func(raw string) {
		name, _, _ := strings.Cut(raw, " *")
		name = strings.TrimSpace(name)
		if name == "" || slices.Contains([]string{"Everyone's", "Ana", "Ben", "You owe", "In your favor", "None", "Silver", "Gold"}, name) {
			return
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	for _, label := range s.QueryAll(`[role="dialog"] label, [role="dialog"] legend`) {
		if id, _ := label.Attr("for"); id != "" && len(s.QueryAll(`[id="`+id+`"][type="radio"]`)) > 0 {
			continue
		}
		add(label.Text())
	}
	for _, sw := range s.QueryAll(`[role="dialog"] [role="switch"]`) {
		if label, ok := sw.Attr("aria-label"); ok && label != "" {
			add(label)
			continue
		}
		if id, ok := sw.Attr("aria-labelledby"); ok && id != "" {
			if els := s.QueryAll(`[id="` + id + `"]`); len(els) > 0 {
				add(els[0].Text())
				continue
			}
		}
		add(sw.Text())
	}
	return out
}

// For every kind of account offered in "Add account", every field the form asks for must be kept
// when saved and shown again with the same value when Edit is opened (and in Details where shown).
func TestAddAccountRoundTripsEveryFieldForEveryKind(t *testing.T) {
	for _, tc := range allAccountKinds {
		t.Run(tc.name, func(t *testing.T) {
			app, api := household(t, checking())
			seedCustomFields(t, app)
			s := open(t, app, api, "/accounts?open=new")
			s.WaitFor("add form", has(s, "More choices"))

			s.Field("Kind").Change(string(tc.kind))
			if tc.kind == domain.TypeOther && tc.debt {
				s.Find("switch", "I owe this money").Click()
			}
			expandMore(s)
			s.Field("Notes")

			// Fill every visible field and record what we expect back in Edit.
			wantText := map[string]string{}
			wantChecked := map[string]bool{}
			wantDetail := []string{}
			accountName := "RoundTrip " + tc.name
			seen := map[string]bool{}

			// Change Currency first when present so amounts entered afterwards use that currency.
			labels := dialogFieldLabels(s)
			if slices.Contains(labels, "Currency") {
				s.Field("Currency").Change("EUR")
				wantText["Currency"] = "EUR"
			}

			for _, label := range labels {
				seen[label] = true
				switch label {
				case "Name":
					enter(s, label, accountName)
					wantText[label] = accountName
				case "Kind":
					wantText[label] = string(tc.kind)
				case "I owe this money":
					wantChecked[label] = tc.debt
				case "How much is in it now?", "How much do you owe now?", "What is it worth now?":
					enter(s, label, "345.67")
					wantText["Starting balance"] = "345.67"
				case "Bank":
					enter(s, label, "Harbor Bank")
					wantText[label] = "Harbor Bank"
					wantDetail = append(wantDetail, "Harbor Bank")
				case "Whose":
					// Default is Everyone's; shares below test split ownership.
				case "Credit limit":
					enter(s, label, "4000")
					wantText[label] = "4,000.00"
					wantDetail = append(wantDetail, "4,000")
				case "Interest per year (%)":
					enter(s, label, "14.25")
					wantText[label] = "14.25"
					wantDetail = append(wantDetail, "14.25%")
				case "Minimum payment":
					enter(s, label, "75")
					wantText[label] = "75.00"
					wantDetail = append(wantDetail, "75")
				case "Payment day":
					enter(s, label, "12")
					wantText[label] = "12"
					wantDetail = append(wantDetail, "Day 12 of the month")
				case "Currency":
					// Already changed above before amounts.
				case "Statement day":
					enter(s, label, "25")
					wantText[label] = "25"
					wantDetail = append(wantDetail, "Day 25 of the month")
				case "Interest earned per year (%)":
					enter(s, label, "4.125")
					wantText[label] = "4.125"
					wantDetail = append(wantDetail, "4.125%")
				case "Expected growth per year (%)":
					val := "6.5"
					if tc.kind == domain.TypeVehicle {
						val = "-8.5"
					}
					enter(s, label, val)
					wantText[label] = val
					wantDetail = append(wantDetail, strings.ReplaceAll(val, "-", "−")+"%")
				case "Locked until":
					s.Field(label).Change("2028-04-15")
					wantText[label] = "2028-04-15"
					wantDetail = append(wantDetail, "Apr 15, 2028")
				case "Share of Ana (%)":
					enter(s, label, "60")
					wantText[label] = "60"
				case "Share of Ben (%)":
					enter(s, label, "40")
					wantText[label] = "40"
					wantDetail = append(wantDetail, "Ana 60% and Ben 40%")
				case "Leave out of net worth":
					s.Find("switch", label).Click()
					wantChecked[label] = true
					wantDetail = append(wantDetail, "Left out")
				case "Days between checks of the balance":
					enter(s, label, "45")
					wantText[label] = "45"
				case "Never remind me to confirm it":
					// Tested separately in Edit so Days between checks stays visible here.
					wantChecked[label] = false
				case "Who inherits it":
					enter(s, label, "Pat")
					wantText[label] = "Pat"
					wantDetail = append(wantDetail, "Pat")
				case "Notes":
					enter(s, label, "Keep safe")
					wantText[label] = "Keep safe"
					wantDetail = append(wantDetail, "Keep safe")
				case "Branch code":
					enter(s, label, "BR-99")
					wantText[label] = "BR-99"
					wantDetail = append(wantDetail, "BR-99")
				case "Tier rank":
					enter(s, label, "7")
					wantText[label] = "7"
					wantDetail = append(wantDetail, "7")
				case "Review date":
					s.Field(label).Change("2027-09-01")
					wantText[label] = "2027-09-01"
					wantDetail = append(wantDetail, "Sep 1, 2027")
				case "Perk tier":
					s.Find("radio", "Gold").Click()
					wantDetail = append(wantDetail, "Gold")
				case "Paperless":
					s.Find("switch", label).Click()
					wantChecked[label] = true
					wantDetail = append(wantDetail, "Yes")
				default:
					t.Fatalf("unrecognized Add account field %q on kind %s — add it to the round-trip test", label, tc.name)
				}
			}

			if len(seen) < 10 {
				t.Fatalf("too few fields found (%d): %v", len(seen), seen)
			}

			inDrawer(s, "Add account")
			s.WaitFor("account added", has(s, "Account added"))

			var added domain.Account
			for _, a := range kerneltest.All(t, app.Fixture, kernel.Accounts) {
				if a.Name == accountName {
					added = a
					break
				}
			}
			if added.ID == "" {
				t.Fatalf("account %q was not stored", accountName)
			}

			// Reopen Edit and verify every single entered value came back intact.
			s = open(t, app, api, "/accounts?edit="+added.ID)
			s.WaitFor("edit form", has(s, "Save changes"))
			expandMore(s)
			s.Field("Notes")

			for label, want := range wantText {
				if got := s.Field(label).Value(); got != want {
					t.Errorf("Add->Edit field %q = %q, want %q", label, got, want)
				}
			}
			for label, want := range wantChecked {
				if got := switchOn(s, label); got != want {
					t.Errorf("Add->Edit switch %q = %v, want %v", label, got, want)
				}
			}
			if !s.Find("radio", "Gold").Checked() {
				t.Errorf("Add->Edit custom select Perk tier did not keep Gold")
			}
			if tc.debt {
				if !s.Find("radio", "You owe").Checked() {
					t.Error("Add->Edit debt At the start did not keep 'You owe'")
				}
			}

			// Open Details and verify every displayable field is shown.
			s = open(t, app, api, "/accounts?open="+added.ID)
			s.WaitFor("details", has(s, "Details"))
			for _, want := range wantDetail {
				if !has(s, want)() {
					t.Errorf("Details missing %q for %s: %s", want, tc.name, s.Text())
				}
			}
		})
	}
}

// For every kind of account in "Edit" (including legacy utilities, pre-filled Lender, and debt
// starting "In your favor"), every visible field edited by the user is kept and shown again.
func TestEditAccountRoundTripsEveryFieldForEveryKind(t *testing.T) {
	type editCase struct {
		name  string
		start func() domain.Account
	}
	var cases []editCase
	for _, tc := range allAccountKinds {
		tc := tc
		cases = append(cases, editCase{
			name: tc.name,
			start: func() domain.Account {
				var a domain.Account
				if tc.debt {
					a = card("target", "Start "+tc.name, 100_00)
					a.Type = tc.kind
					if tc.kind != domain.TypeCreditCard && tc.kind != domain.TypeLineOfCredit {
						a.CreditLimit = usd(0)
					}
					if tc.kind == domain.TypeLoan {
						a.Lender = "First Lender"
					}
				} else {
					a = asset("target", "Start "+tc.name, tc.kind, 100_00)
				}
				return a
			},
		})
	}
	cases = append(cases, editCase{
		name: "utilities_legacy",
		start: func() domain.Account {
			a := card("target", "Start utilities", 100_00)
			a.Type, a.CreditLimit = domain.TypeUtilities, usd(0)
			return a
		},
	})

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start := tc.start()
			app, api := household(t, checking(), start)
			seedCustomFields(t, app)

			s := open(t, app, api, "/accounts?edit=target")
			s.WaitFor("edit form", has(s, "Save changes"))
			expandMore(s)
			s.Field("Notes")

			wantText := map[string]string{}
			wantChecked := map[string]bool{}
			newName := "Edited " + tc.name

			// Change Currency first when present so amounts entered afterwards use that currency.
			labels := dialogFieldLabels(s)
			if slices.Contains(labels, "Currency") {
				s.Field("Currency").Change("GBP")
				wantText["Currency"] = "GBP"
			}

			for _, label := range labels {
				switch label {
				case "Name":
					enter(s, label, newName)
					wantText[label] = newName
				case "Kind":
					wantText[label] = string(start.Type)
				case "I owe this money":
					wantChecked[label] = start.IsLiability()
				case "Bank":
					enter(s, label, "Oak Credit Union")
					wantText[label] = "Oak Credit Union"
				case "Whose":
					// Switch to Ana (and leave shares empty).
					s.Find("radio", "Ana").Click()
				case "Credit limit":
					enter(s, label, "7500")
					wantText[label] = "7,500.00"
				case "Interest per year (%)":
					val := "9.75"
					if tc.name == "credit_card" {
						val = "0"
					}
					enter(s, label, val)
					wantText[label] = val
				case "Minimum payment":
					enter(s, label, "120")
					wantText[label] = "120.00"
				case "Payment day":
					enter(s, label, "5")
					wantText[label] = "5"
				case "Currency":
					// Already changed above before amounts.
				case "Statement day":
					enter(s, label, "18")
					wantText[label] = "18"
				case "Lender":
					enter(s, label, "Updated Lender")
					wantText[label] = "Updated Lender"
				case "Interest earned per year (%)":
					enter(s, label, "3.25")
					wantText[label] = "3.25"
				case "Expected growth per year (%)":
					enter(s, label, "5.5")
					wantText[label] = "5.5"
				case "Locked until":
					s.Field(label).Change("2029-01-10")
					wantText[label] = "2029-01-10"
				case "Starting balance":
					enter(s, label, "250.50")
					wantText[label] = "250.50"
				case "At the start":
					s.Find("radio", "In your favor").Click()
				case "Share of Ana (%)", "Share of Ben (%)":
					// Hidden after switching Whose to Ana.
				case "Leave out of net worth":
					s.Find("switch", label).Click()
					wantChecked[label] = true
				case "Days between checks of the balance":
					// Hidden once "Never remind me" is turned on below.
				case "Never remind me to confirm it":
					s.Find("switch", label).Click()
					wantChecked[label] = true
				case "Who inherits it":
					enter(s, label, "Jordan")
					wantText[label] = "Jordan"
				case "Notes":
					enter(s, label, "Updated notes")
					wantText[label] = "Updated notes"
				case "Branch code":
					enter(s, label, "ED-42")
					wantText[label] = "ED-42"
				case "Tier rank":
					enter(s, label, "3")
					wantText[label] = "3"
				case "Review date":
					s.Field(label).Change("2028-11-20")
					wantText[label] = "2028-11-20"
				case "Perk tier":
					s.Find("radio", "Silver").Click()
				case "Paperless":
					s.Find("switch", label).Click()
					wantChecked[label] = true
				default:
					t.Fatalf("unrecognized Edit field %q on kind %s — add it to the round-trip test", label, tc.name)
				}
			}

			s.Press("button", "Save changes")
			s.WaitFor("saved", has(s, "Changes saved"))

			// Reopen Edit and check every single value came back.
			s = open(t, app, api, "/accounts?edit=target")
			s.WaitFor("edit reopened", has(s, "Save changes"))
			expandMore(s)
			s.Field("Notes")

			if !s.Find("radio", "Ana").Checked() {
				t.Errorf("Whose did not keep Ana after edit on %s", tc.name)
			}
			if !s.Find("radio", "Silver").Checked() {
				t.Errorf("Edit->Edit custom select Perk tier did not keep Silver on %s", tc.name)
			}
			if start.IsLiability() {
				if !s.Find("radio", "In your favor").Checked() {
					t.Errorf("At the start did not keep 'In your favor' after edit on %s", tc.name)
				}
				if got := stored(t, app, "target").OpeningBalance; got.Amount != 250_50 || got.Currency != "GBP" {
					t.Errorf("debt OpeningBalance = %v, want +250.50 GBP", got)
				}
			}
			for label, want := range wantText {
				if got := s.Field(label).Value(); got != want {
					t.Errorf("Edit->Edit field %q = %q, want %q", label, got, want)
				}
			}
			for label, want := range wantChecked {
				if got := switchOn(s, label); got != want {
					t.Errorf("Edit->Edit switch %q = %v, want %v", label, got, want)
				}
			}
			if has(s, "Days between checks of the balance")() {
				t.Errorf("Days between checks stayed visible when Never remind was on (%s)", tc.name)
			}
			if got := fmt.Sprint(stored(t, app, "target").Custom["branch_code"]); got != "ED-42" {
				t.Errorf("custom branch_code = %q, want ED-42", got)
			}
		})
	}
}
