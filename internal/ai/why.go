// SPDX-License-Identifier: MIT

package ai

import "encoding/json"

// Cause says what a failed request is about, so that a page can offer the right way on. It is never read
// out of the message, because the service writes a part of some.
type Cause int

const (
	// CauseOther: the service was asked and did not answer in a way that can be used. The message says how.
	CauseOther Cause = iota
	// CauseOff: AI is switched off, and nothing was sent.
	CauseOff
	// CauseNotSent: the address cannot be used, or the key is not for it, and nothing was sent.
	CauseNotSent
	// CauseStopped: the settings changed while the request was under way, and no longer allow it.
	CauseStopped
	// CauseKey: the service does not accept the key.
	CauseKey
	// CauseNotReached: the request did not get to the service.
	CauseNotReached
	// CauseBusy: the service has too much to do or trouble of its own. Soon it may answer.
	CauseBusy
	// CauseNoCredit: the account at the service has nothing left to spend.
	CauseNoCredit
	// CauseModel: the service has no such model, or not for this key.
	CauseModel
	// CauseRejected: the service did not take the request the way it was made, and did no work for it.
	CauseRejected
	// CauseGaveUp: the service, or something before it, gave up on an answer that may have been under way.
	CauseGaveUp
	// CauseCut: the answer reached its longest length and broke off, so a part of it is missing.
	CauseCut
)

// Failure is why a request has no answer. Message is for the person.
type Failure struct {
	Cause   Cause
	Message string
}

// refused reports whether the request was not made. The zero Failure means that it may be.
func (f Failure) refused() bool { return f != Failure{} }

// Free reports whether the request cost nothing, because it was not made or the service did no work for it.
// With any other failure the service may have worked on an answer, and then that costs what an answer does.
func (f Failure) Free() bool {
	switch f.Cause {
	case CauseOff, CauseNotSent, CauseKey, CauseNotReached, CauseBusy, CauseNoCredit, CauseModel, CauseRejected:
		return true
	}
	return false
}

// answered is the failure of a service that answered with an error. Only 401 says that it does not accept
// the key: with 403 the key can be a good one that may not use a model.
func answered(address string, status int, body []byte) Failure {
	out := Failure{Message: ErrorMessage(address, status, body)}
	switch {
	case status == 401:
		out.Cause = CauseKey
	case status == 403 || status == 404:
		out.Cause = CauseModel
	case status == 429 && noCredit(body):
		out.Cause = CauseNoCredit
	case status == 429 || status == 500 || status == 503:
		out.Cause = CauseBusy
	case status > 500:
		out.Cause = CauseGaveUp
	default:
		out.Cause = CauseRejected
	}
	return out
}

// noCredit reports whether an error has the code of an account without credit. A rate limit has the same
// status.
func noCredit(body []byte) bool {
	const code = "insufficient_quota"
	var r ChatResponse
	return json.Unmarshal(body, &r) == nil && r.Error != nil && (r.Error.Code == code || r.Error.Type == code)
}

// unread is the failure of an answer that cannot be read.
func unread(err error) Failure { return Failure{Message: err.Error()} }

// told passes on the message alone, for the screens that show no more than that.
func told(onError func(string)) func(Failure) { return func(f Failure) { onError(f.Message) } }
