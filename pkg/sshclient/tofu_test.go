package sshclient

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"testing"

	"golang.org/x/crypto/ssh"
)

func generateTestSSHPublicKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatalf("ssh.NewPublicKey: %v", err)
	}
	return sshPub
}

func TestBuildHostKeyCallbackTOFU(t *testing.T) {
	keyA := generateTestSSHPublicKey(t)
	keyB := generateTestSSHPublicKey(t)
	fpA := ssh.FingerprintSHA256(keyA)

	// 1. First connection (TOFU): empty expected fingerprint should trust and report fingerprint
	var recorded string
	cbFirst := BuildHostKeyCallback("", func(fp string) { recorded = fp })
	if err := cbFirst("10.0.0.10:22", &net.TCPAddr{}, keyA); err != nil {
		t.Fatalf("expected first connection to succeed, got %v", err)
	}
	if recorded != fpA {
		t.Fatalf("expected recorded fingerprint %q, got %q", fpA, recorded)
	}

	// 2. Subsequent connection with matching key must succeed
	cbMatch := BuildHostKeyCallback(fpA, nil)
	if err := cbMatch("10.0.0.10:22", &net.TCPAddr{}, keyA); err != nil {
		t.Fatalf("expected matching fingerprint to succeed, got %v", err)
	}

	// 3. Subsequent connection with different key (MITM / node rebuild) must be rejected
	if err := cbMatch("10.0.0.10:22", &net.TCPAddr{}, keyB); err == nil {
		t.Fatalf("expected mismatched host key fingerprint to be rejected")
	}
}
