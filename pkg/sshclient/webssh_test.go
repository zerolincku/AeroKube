package sshclient

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestConfigValidate(t *testing.T) {
	valid := Config{Host: "10.0.0.10", Port: 22, Username: "root", Password: "secret"}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid config, got %v", err)
	}
	if err := (Config{Port: 22, Username: "root", Password: "x"}).Validate(); err == nil {
		t.Fatal("expected error for empty host")
	}
	if err := (Config{Host: "10.0.0.10", Port: 70000, Username: "root", Password: "x"}).Validate(); err == nil {
		t.Fatal("expected error for invalid port")
	}
	if err := (Config{Host: "10.0.0.10", Port: 22, Username: "root"}).Validate(); err == nil {
		t.Fatal("expected error when neither password nor private key is provided")
	}
}

func TestBuildAuthMethods(t *testing.T) {
	methods, err := BuildAuthMethods("mypassword", "", "")
	if err != nil || len(methods) != 2 {
		t.Fatalf("expected password + keyboard-interactive methods, got len=%d err=%v", len(methods), err)
	}

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatalf("marshal private key: %v", err)
	}
	pemKey := string(pem.EncodeToMemory(block))

	keyMethods, err := BuildAuthMethods("", pemKey, "")
	if err != nil || len(keyMethods) != 1 {
		t.Fatalf("expected publickey method, got len=%d err=%v", len(keyMethods), err)
	}

	if _, err := BuildAuthMethods("", "not-a-valid-key", ""); err == nil {
		t.Fatal("expected error for invalid private key")
	}
}
