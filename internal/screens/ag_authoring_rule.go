// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	rulekernel "github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// assistantRule is a rule the assistant proposed, as the person saw it before approving.
type assistantRule struct {
	draft    rulekernel.Draft
	category string
	problem  string
}

// text says what approving the rule saves.
func (r assistantRule) text() string {
	var parts []string
	if r.draft.Category != "" {
		parts = append(parts, fmt.Sprintf("categorize as %q (category ID %s)", r.category, r.draft.Category))
	}
	if len(r.draft.Tags) > 0 {
		parts = append(parts, "tag "+strings.Join(r.draft.Tags, ", "))
	}
	if r.draft.Rename != "" {
		parts = append(parts, "rename to “"+r.draft.Rename+"”")
	}
	return fmt.Sprintf("When a transaction matches “%s”: %s", r.draft.Text, strings.Join(parts, "; "))
}

// readAssistantRule reads what the assistant asked for. names lists the categories there are.
func readAssistantRule(raw json.RawMessage, category func(string) (domain.Category, bool), names func() string) (out assistantRule) {
	var args struct {
		Match      string   `json:"match"`
		Category   string   `json:"category"`
		Tags       []string `json:"tags"`
		RenameDesc string   `json:"rename_desc"`
	}
	if err := assistantObjectArgs(raw, &args); err != nil {
		out.problem = err.Error()
		return out
	}
	out.draft = rulekernel.Draft{Text: strings.TrimSpace(args.Match), Tags: args.Tags, Rename: strings.TrimSpace(args.RenameDesc)}
	if out.draft.Text == "" {
		out.problem = "A rule needs text to look for."
		return out
	}
	if args.Category != "" {
		found, ok := category(args.Category)
		if !ok {
			out.problem = "No unique category matching “" + args.Category + "”. Use an unambiguous existing name: " + names() + "."
			return out
		}
		out.draft.Category, out.category = found.ID, found.Name
	}
	blank := func(tag string) bool { return strings.TrimSpace(tag) == "" }
	if out.draft.Tags = slices.DeleteFunc(out.draft.Tags, blank); out.draft.Category == "" && len(out.draft.Tags) == 0 && out.draft.Rename == "" {
		out.problem = "A rule needs a category, a tag or a new description to set."
	}
	return out
}

// assistantRuleTool lets the assistant propose a rule. Approving saves the rule and changes no
// transaction.
func assistantRuleTool(category func(string) (domain.Category, bool), names func() string) chatTool {
	const refused = "Can't create that rule: "
	shown := map[string]assistantRule{}
	prepare := func(raw json.RawMessage) (assistantRule, rulekernel.Trial) {
		r, trial := readAssistantRule(raw, category, names), rulekernel.Trial{}
		if r.draft.ID = shown[string(raw)].draft.ID; r.draft.ID == "" {
			r.draft.ID = kernel.NewID()
		}
		if r.problem == "" {
			r.problem = withRules(func(ctx context.Context, api rulekernel.API) (err error) {
				trial, err = api.Try(ctx, r.draft)
				return err
			})
		}
		shown[string(raw)] = r
		return r, trial
	}
	return chatTool{
		spec:    assistantRuleSpec(),
		mutates: true,
		preview: func(raw json.RawMessage) string {
			r, trial := prepare(raw)
			if r.problem != "" {
				return refused + r.problem
			}
			return fmt.Sprintf("Save rule ID %s: %s.\nMatches %d transaction(s) of the last 12 months; existing transactions stay unchanged.", r.draft.ID, r.text(), trial.Fits)
		},
		run: func(raw json.RawMessage) string {
			r, seen := shown[string(raw)]
			if !seen {
				r, _ = prepare(raw)
			}
			if r.problem != "" {
				return refused + r.problem
			}
			now := readAssistantRule(raw, category, names)
			now.draft.ID = r.draft.ID
			if !reflect.DeepEqual(now, r) {
				return "The rule's inputs changed after the preview; review it again. Nothing changed."
			}
			var saved kernel.Receipt
			host, err := uistate.Kernel()
			if err == nil {
				saved, err = host.Rules.Add(context.Background(), r.draft)
			}
			switch {
			case errors.Is(err, kernel.ErrExists), err == nil && !saved.Changed(): // approved twice
				return "That rule is already saved; nothing changed." + openLink("/rules", r.draft.ID)
			case err != nil:
				return "Couldn't save the rule: " + uistate.KernelProblem(err)
			}
			return fmt.Sprintf("Created the rule: %s. Existing transactions stay unchanged.%s", r.text(), openLink("/rules", r.draft.ID))
		},
	}
}
