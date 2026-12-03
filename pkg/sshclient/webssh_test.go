package sshclient

import (
	"net"
	"testing"
)

func TestValidateHostAndResolvedIP(t *testing.T) {
	blocked := []string{
		"",
		"localhost",
		"api.localhost",
		"metadata",
		"metadata.google.internal",
		"127.0.0.1",
		"::1",
		"169.254.169.254",
		"100.100.100.200",
		"fd00:ec2::254",
		"0.0.0.0",
		"224.0.0.1",
		"192.168.1.1/bad",
	}
	for _, host := range blocked {
		if err := ValidateHost(host); err == nil {
			t.Errorf("expected ValidateHost(%q) to fail, but succeeded", host)
		}
	}

	allowed := []string{
		"192.168.1.113",
		"10.0.12.5",
		"worker-01.internal",
	}
	for _, host := range allowed {
		if err := ValidateHost(host); err != nil {
			t.Errorf("expected ValidateHost(%q) to pass, got err: %v", host, err)
		}
	}

	for _, ipStr := range []string{"169.254.169.254", "100.100.100.200", "::ffff:100.100.100.200", "fd00:ec2::254"} {
		if err := validateResolvedIP(net.ParseIP(ipStr), ipStr); err == nil {
			t.Fatalf("expected metadata IP %s to be rejected by validateResolvedIP", ipStr)
		}
	}
	if err := validateResolvedIP(net.ParseIP("192.168.1.113"), "192.168.1.113"); err != nil {
		t.Fatalf("expected private LAN IP to pass validateResolvedIP, got: %v", err)
	}
}

func TestConfigValidate(t *testing.T) {
	valid := Config{
		Host:     "192.168.1.113",
		Port:     22,
		Username: "root",
		Password: "secret",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid config, got: %v", err)
	}

	invalidPort := valid
	invalidPort.Port = 70000
	if err := invalidPort.Validate(); err == nil {
		t.Fatal("expected invalid port to fail")
	}

	noSecret := valid
	noSecret.Password = ""
	if err := noSecret.Validate(); err == nil {
		t.Fatal("expected missing password/key to fail")
	}
}
