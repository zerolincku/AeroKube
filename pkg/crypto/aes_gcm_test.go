package crypto

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"testing"
)

func TestCipherEncryptDecrypt(t *testing.T) {
	rawHex := hex.EncodeToString(bytes.Repeat([]byte{0x42}, 32))
	rawB64 := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x24}, 32))

	keys := []string{
		rawHex,
		rawB64,
		"dev-passphrase-for-aero-kube",
	}

	for _, key := range keys {
		c, err := NewCipher(key)
		if err != nil {
			t.Fatalf("NewCipher(%q) failed: %v", key, err)
		}

		plaintext := []byte("apiVersion: v1\nkind: Config\nclusters: []\n")
		enc1, err := c.Encrypt(plaintext)
		if err != nil {
			t.Fatalf("Encrypt failed: %v", err)
		}
		enc2, err := c.Encrypt(plaintext)
		if err != nil {
			t.Fatalf("Encrypt second call failed: %v", err)
		}
		if bytes.Equal(enc1, enc2) {
			t.Fatalf("expected distinct ciphertexts due to random nonce")
		}

		dec, err := c.Decrypt(enc1)
		if err != nil {
			t.Fatalf("Decrypt failed: %v", err)
		}
		if !bytes.Equal(dec, plaintext) {
			t.Fatalf("decrypted mismatch: got %q, want %q", dec, plaintext)
		}

		// Tampering must fail authentication
		enc1[len(enc1)-1] ^= 0xff
		if _, err := c.Decrypt(enc1); err == nil {
			t.Fatalf("expected tampered ciphertext to fail authentication")
		}
	}
}

func TestCipherErrors(t *testing.T) {
	if _, err := NewCipher("   "); !errors.Is(err, ErrEmptyKey) {
		t.Fatalf("expected ErrEmptyKey, got %v", err)
	}
	c, err := NewCipher("valid-secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Decrypt([]byte("short")); !errors.Is(err, ErrCiphertextTooShort) {
		t.Fatalf("expected ErrCiphertextTooShort, got %v", err)
	}
}
