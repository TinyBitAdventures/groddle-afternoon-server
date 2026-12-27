package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
)

// A visit pass's claims can be read by the visitor who carries it, so the door settings the site does not tell them
// (a home whose owner hides their name there: Neighbours::accessShown) come sealed, "acx": base64url of a 12-byte
// iv, the settings' JSON and the tag, AES-256-GCM under a key made from the shared secret (the site's
// PlaceAccess::passClaims). This server still holds those doors to them. Ours, 2026-12-26.
const homeAccessSealKey = "groddle home access" // PlaceAccess::SEAL_KEY

// openAccess is the settings sealed in acx, or none for one this secret did not seal (or a site from before).
func openAccess(secret []byte, acx string) map[string]string {
	raw, err := base64.RawURLEncoding.DecodeString(acx)
	if err != nil || len(raw) < 12 {
		return nil
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(homeAccessSealKey))
	block, err := aes.NewCipher(mac.Sum(nil))
	if err != nil {
		return nil
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil
	}
	text, err := gcm.Open(nil, raw[:12], raw[12:], nil)
	if err != nil {
		return nil
	}
	var out map[string]string
	if json.Unmarshal(text, &out) != nil {
		return nil
	}
	return out
}

// homeAccessSealed is openAccess, replaced in tests.
var homeAccessSealed = openAccess
