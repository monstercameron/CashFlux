// SPDX-License-Identifier: MIT

package connection

// Recovery is a new recovery code, with which its account gets another password when nobody knows the one it has.
type Recovery struct {
	// Server is the address, and Account the name that the account signs in with.
	Server, Account string
	// Code is empty when the server's answer with it was lost. Then only another password brings a new one.
	Code Secret
}

// Recovery is the code that the person has not saved yet, or zero.
func (s *service) Recovery() Recovery {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recovery
}

// RecoverySaved forgets the code that the person has saved. One that came in its place meanwhile stays.
func (s *service) RecoverySaved(saved Recovery) {
	s.change(func() {
		if s.recovery == saved {
			s.recovery = Recovery{}
		}
	})
}

// recoveryCame keeps what came with a sign-in, before anything else can go wrong: the account is there with its code
// even when this device could not sign in.
func (s *service) recoveryCame(server Server, way Way, code Secret, err error) {
	came := Recovery{Server: server.Address, Account: way.Name, Code: code}
	s.change(func() {
		switch {
		case !code.Empty(), way.Kind == WithRecovery && err == nil:
			s.recovery = came
		case way.Kind == WithNewAccount && err == nil && (s.recovery.Server != came.Server || s.recovery.Account != came.Account):
			s.recovery = came // an earlier try has made the account, and its answer never came
		}
	})
}
