// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package secretbox provides authenticated encryption for stored credentials.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
)

// New derives a distinct key per credential type, separate from the application signing key.
// NewGCMWithRandomNonce includes the random nonce in the stored value.
func New(secret []byte, purpose string) (cipher.AEAD, error) {
	if len(secret) != 32 {
		return nil, errors.New("credential key unavailable")
	}
	key, err := hkdf.Key(sha256.New, secret, nil, "subkite/"+purpose+"/v1", 32)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}
