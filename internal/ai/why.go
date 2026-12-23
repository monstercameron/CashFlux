// SPDX-License-Identifier: MIT

package ai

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
)

// Failure is why a request has no answer. Message is for the person.
type Failure struct {
	Cause   Cause
	Message string
}

// refused reports whether the request was not made. The zero Failure means that it may be.
func (f Failure) refused() bool { return f != Failure{} }

// answered is the failure of a service that answered with an error. Only 401 says that it does not accept
// the key: with 403 the key can be a good one that may not use a model.
func answered(address string, status int, body []byte) Failure {
	out := Failure{Message: ErrorMessage(address, status, body)}
	if status == 401 {
		out.Cause = CauseKey
	}
	return out
}

// unread is the failure of an answer that cannot be read.
func unread(err error) Failure { return Failure{Message: err.Error()} }

// told passes on the message alone, for the screens that show no more than that.
func told(onError func(string)) func(Failure) { return func(f Failure) { onError(f.Message) } }
