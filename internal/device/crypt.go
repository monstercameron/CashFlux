// SPDX-License-Identifier: MIT

package device

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/cryptobox"
)

// errPassphrase says that a passphrase does not fit. A file that was damaged after it was encrypted
// looks the same.
var errPassphrase = errors.New("device: the passphrase does not open the file")

const saltSize, keySize = 16, 32

func lock(passphrase string, salt []byte) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, passphrase, salt, cryptobox.PBKDF2Iterations, keySize)
	if err != nil {
		return nil, fmt.Errorf("device: derive a key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("device: derive a key: %w", err)
	}
	return cipher.NewGCM(block)
}

// seal encrypts data the way earlier versions did, so that they can open it and the other way round.
func seal(data []byte, passphrase string) ([]byte, error) {
	salt := make([]byte, saltSize)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("device: make a salt: %w", err)
	}
	box, err := lock(passphrase, salt)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, box.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("device: make a nonce: %w", err)
	}
	text := base64.StdEncoding.EncodeToString
	return cryptobox.Marshal(cryptobox.Envelope{
		V: cryptobox.CurrentVersion, Alg: cryptobox.AlgAESGCM, Salt: text(salt), IV: text(nonce), Cipher: text(box.Seal(nil, nonce, data, nil)),
	}), nil
}

// unseal decrypts what seal made.
func unseal(sealed cryptobox.Envelope, passphrase string) ([]byte, error) {
	var parts [3][]byte
	for i, text := range []string{sealed.Salt, sealed.IV, sealed.Cipher} {
		part, err := base64.StdEncoding.DecodeString(text)
		if err != nil {
			return nil, fmt.Errorf("device: read an encrypted file: %w", err)
		}
		parts[i] = part
	}
	box, err := lock(passphrase, parts[0])
	if err != nil {
		return nil, err
	}
	if len(parts[1]) != box.NonceSize() {
		return nil, errors.New("device: read an encrypted file: its nonce has another size")
	}
	out, err := box.Open(nil, parts[1], parts[2], nil)
	if err != nil {
		return nil, errPassphrase
	}
	return out, nil
}
