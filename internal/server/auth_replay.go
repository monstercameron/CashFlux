// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
)

// replayFormat is the first byte of a sealed sign-in answer. JSON never starts with it.
const replayFormat = 1

var errReplay = errors.New("server auth: a remembered answer cannot be opened")

func replayKey(secret []byte) []byte {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte("cashflux remembered sign-in v1"))
	return mac.Sum(nil)
}

// replayPlace ties an answer to the account, the call and the retry key it was given for.
func replayPlace(userID, route, key string) ([]byte, error) {
	return json.Marshal([3]string{userID, route, key})
}

// sealReplay encodes a sign-in answer that is kept for a retry. It holds a whole session, of which the
// store otherwise only has hashes, so it is sealed with the secret that signs sessions.
func (s *authServer) sealReplay(userID, route, key string, answer backendrpc.TokenPairResponse) ([]byte, error) {
	secret := sessionSigningSecret(s.cfg)
	if len(secret) == 0 {
		return nil, errors.New("server auth: no secret to seal a remembered answer with")
	}
	plain, err := json.Marshal(answer)
	if err != nil {
		return nil, fmt.Errorf("server auth: encode remembered answer: %w", err)
	}
	place, err := replayPlace(userID, route, key)
	if err != nil {
		return nil, fmt.Errorf("server auth: encode remembered place: %w", err)
	}
	gcm, err := aesGCM(replayKey(secret))
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("server auth: remembered answer nonce: %w", err)
	}
	return gcm.Seal(append([]byte{replayFormat}, nonce...), nonce, plain, place), nil
}

// openReplay is the reverse of sealReplay. The secret from before a rotation opens it, too.
func (s *authServer) openReplay(kept IdempotencyResult) (backendrpc.TokenPairResponse, error) {
	var answer backendrpc.TokenPairResponse
	place, err := replayPlace(kept.UserID, kept.Route, kept.Key)
	if err != nil {
		return answer, fmt.Errorf("server auth: encode remembered place: %w", err)
	}
	if len(kept.ResponseBody) == 0 || kept.ResponseBody[0] != replayFormat {
		return answer, errReplay
	}
	sealed := kept.ResponseBody[1:]
	for _, secret := range sessionVerifySecrets(s.cfg) {
		gcm, err := aesGCM(replayKey(secret))
		if err != nil {
			return answer, err
		}
		if len(sealed) < gcm.NonceSize() {
			return answer, errReplay
		}
		plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], place)
		if err != nil {
			continue
		}
		if err := json.Unmarshal(plain, &answer); err != nil {
			return answer, fmt.Errorf("server auth: decode remembered answer: %w", err)
		}
		return answer, nil
	}
	return answer, errReplay
}

// forgetReadableReplays removes sign-in answers that earlier versions kept as readable JSON. They only
// ever served a retry of the same request.
func (s *Store) forgetReadableReplays() error {
	var tables int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'idempotency_keys'`).Scan(&tables); err != nil {
		return fmt.Errorf("server store: look for remembered answers: %w", err)
	}
	if tables == 0 {
		return nil
	}
	if _, err := s.db.Exec(`DELETE FROM idempotency_keys WHERE route IN (?, ?, ?) AND substr(CAST(response_body AS BLOB), 1, 1) != x'01'`,
		backendrpc.MethodAuthLogin, backendrpc.MethodAuthRedeemPairingCode, backendrpc.MethodAuthResetPassword); err != nil {
		return fmt.Errorf("server store: forget readable sign-in answers: %w", err)
	}
	return nil
}
