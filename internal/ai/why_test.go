// SPDX-License-Identifier: MIT

package ai

import (
	"errors"
	"testing"
)

// What a request failed for does not depend on words, of which the service writes some.
func TestWhyARequestFailed(t *testing.T) {
	says := func(text string) []byte { return []byte(`{"error":{"message":"` + text + `"}}`) }
	for name, c := range map[string]struct {
		got  Failure
		want Cause
	}{
		"off":                      {notSent(refusedOff), CauseOff},
		"no address":               {notSent(refusedAddress), CauseNotSent},
		"the key of another place": {notSent(refusedKey), CauseNotSent},
		"changed":                  {changed, CauseStopped},
		"no connection":            {unreachable("https://ai.example/v1"), CauseNotReached},
		"the key":                  {answered("", 401, nil), CauseKey},
		"the key and a model":      {answered("", 401, says("model does not exist")), CauseKey},
		"a model for others":       {answered("", 403, says("Your API key may not use this model")), CauseModel},
		"no such model":            {answered("", 404, nil), CauseModel},
		"a request about a key":    {answered("", 400, says("Invalid api key, your key is wrong")), CauseRejected},
		"a request about reaching": {answered("", 400, says("Couldn't reach the tool")), CauseRejected},
		"a request that says off":  {answered("", 418, says(refusedOff)), CauseRejected},
		"trouble":                  {answered("", 500, nil), CauseBusy},
		"no room":                  {answered("", 503, nil), CauseBusy},
		"no answer behind it":      {answered("", 502, nil), CauseGaveUp},
		"too slow behind it":       {answered("", 504, nil), CauseGaveUp},
		"no words":                 {unread(errors.New("ai: the response was empty")), CauseOther},
		"too many requests":        {answered("", 429, says("Rate limit reached. Check your quota.")), CauseBusy},
		"no credit":                {answered("", 429, []byte(`{"error":{"message":"You exceeded it","code":"insufficient_quota"}}`)), CauseNoCredit},
	} {
		if c.got.Cause != c.want || c.got.Message == "" || !c.got.refused() {
			t.Errorf("%s: %+v, want %d", name, c.got, c.want)
		}
	}
	if got := answered("", 401, says("model does not exist")).Message; got != "OpenAI didn't accept your API key. Check it in Settings." {
		t.Error(got)
	}
	if (Failure{}).refused() {
		t.Error("nothing is in the way")
	}
}

// Only what cannot have made the service work is free.
func TestWhatIsFree(t *testing.T) {
	for cause := CauseOther; cause <= CauseGaveUp; cause++ {
		worked := cause == CauseOther || cause == CauseStopped || cause == CauseGaveUp
		if got := (Failure{Cause: cause, Message: "x"}).Free(); got == worked {
			t.Errorf("cause %d: free is %v", cause, got)
		}
	}
}
