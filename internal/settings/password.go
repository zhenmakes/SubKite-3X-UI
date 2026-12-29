// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package settings

import (
	"crypto/cipher"
	"fmt"

	"subkite.local/subscriptions/internal/secretbox"
	"subkite.local/subscriptions/internal/store"
)

func passwordCipher(secret []byte) (cipher.AEAD, error) {
	return secretbox.New(secret, "smtp-password")
}

// Bind the credential to its intended server and identity. Validated inputs
// cannot contain the NUL separator. Editing branding does not change this data.
func passwordContext(p store.SaveSettingsParams) []byte {
	return []byte(fmt.Sprintf("%s\x00%d\x00%s\x00%s", p.SmtpHost, p.SmtpPort, p.SmtpTlsMode, p.SmtpUsername))
}

func sealPassword(secret []byte, p store.SaveSettingsParams, password string) ([]byte, error) {
	box, err := passwordCipher(secret)
	if err != nil {
		return nil, err
	}
	return box.Seal(nil, nil, []byte(password), passwordContext(p)), nil
}
