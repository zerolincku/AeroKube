package crypto

import "testing"

func TestCipherEncryptDecrypt(t *testing.T) {
	c, err := NewCipher("", false)
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	secret := "sk-live-secret-key-1234567890"
	enc, err := c.Encrypt(secret)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	dec, err := c.Decrypt(enc)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if dec != secret {
		t.Fatalf("got %q, want %q", dec, secret)
	}
	if _, err := NewCipher("", true); err == nil {
		t.Fatalf("expected error when key required and empty")
	}
}
