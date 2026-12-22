// SPDX-License-Identifier: MIT

package artifactstore

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
)

// EncryptedMIME marks an authenticated local artifact record. The actual MIME
// and file bytes are sealed together; this marker discloses neither.
const EncryptedMIME = "application/x-cashflux-encrypted-artifact"

// Cipher seals artifact contents under a workspace-scoped key bound to the ID.
type Cipher interface {
	SealArtifact(id string, plaintext []byte) ([]byte, error)
	OpenArtifact(id string, sealed []byte) ([]byte, error)
}

// EncryptedStore keeps binary data and MIME private in the underlying store.
// Legacy plaintext entries are replaced with a durable encrypted record on
// first read. A failed migration fails the read; it never claims protection.
type EncryptedStore struct {
	Raw    Store
	Cipher Cipher
}

func (s EncryptedStore) Put(id, mime string, data []byte) error {
	if s.Raw == nil {
		return ErrUnavailable
	}
	sealed, err := seal(s.Cipher, id, mime, data)
	if err != nil {
		return err
	}
	return s.Raw.Put(id, EncryptedMIME, sealed)
}

// seal encrypts a file together with its MIME type.
func seal(cipher Cipher, id, mime string, data []byte) ([]byte, error) {
	if cipher == nil {
		return nil, ErrUnavailable
	}
	if strings.ContainsRune(mime, '\x00') {
		return nil, errors.New("artifactstore: MIME contains a zero byte")
	}
	plain := make([]byte, len(mime)+1+len(data))
	copy(plain, mime)
	copy(plain[len(mime)+1:], data)
	sealed, err := cipher.SealArtifact(id, plain)
	if err != nil {
		return nil, fmt.Errorf("artifactstore: encrypt %s: %w", id, err)
	}
	return sealed, nil
}

// unseal is the opposite of seal.
func unseal(cipher Cipher, id string, sealed []byte) (mime string, data []byte, err error) {
	if cipher == nil {
		return "", nil, ErrUnavailable
	}
	plain, err := cipher.OpenArtifact(id, sealed)
	if err != nil {
		return "", nil, fmt.Errorf("artifactstore: decrypt %s: %w", id, err)
	}
	n := bytes.IndexByte(plain, 0)
	if n < 0 {
		return "", nil, errors.New("artifactstore: encrypted MIME separator is missing")
	}
	return string(plain[:n]), plain[n+1:], nil
}

func (s EncryptedStore) Get(id string) (mime string, data []byte, ok bool, err error) {
	if s.Raw == nil || s.Cipher == nil {
		return "", nil, false, ErrUnavailable
	}
	mime, data, ok, err = s.Raw.Get(id)
	if err != nil || !ok {
		return mime, data, ok, err
	}
	if mime != EncryptedMIME {
		if err := s.Put(id, mime, data); err != nil {
			return "", nil, false, fmt.Errorf("artifactstore: migrate legacy %s: %w", id, err)
		}
		return mime, data, true, nil
	}
	if mime, data, err = unseal(s.Cipher, id, data); err != nil {
		return "", nil, false, err
	}
	return mime, data, true, nil
}

func (s EncryptedStore) Delete(id string) error {
	if s.Raw == nil {
		return ErrUnavailable
	}
	return s.Raw.Delete(id)
}

func (s EncryptedStore) Usage() (int64, error) {
	if s.Raw == nil {
		return 0, ErrUnavailable
	}
	return s.Raw.Usage()
}
