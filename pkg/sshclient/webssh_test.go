package sshclient

import "testing"

func TestValidateHostBlocksUnsafeTargets(t *testing.T) {
	blocked := []string{
		"",
		"   ",
		"localhost",
		"LOCALHOST",
		"sub.localhost",
		"metadata",
		"metadata.google.internal",
		"127.0.0.1",
		"127.0.0.42",
		"::1",
		"0.0.0.0",
		"::",
		"169.254.169.254",
		"fe80::1",
		"224.0.0.1",
		"192.168.1.1/24",
		"root@192.168.1.1",
	}
	for _, host := range blocked {
		if err := ValidateHost(host); err == nil {
			t.Errorf("expected ValidateHost(%q) to fail, but got nil", host)
		}
	}

	allowed := []string{
		"192.168.1.113",
		"10.0.0.12",
		"172.16.5.20",
		"node-01.cluster.internal",
		"2001:db8::10",
	}
	for _, host := range allowed {
		if err := ValidateHost(host); err != nil {
			t.Errorf("expected ValidateHost(%q) to succeed, got error: %v", host, err)
		}
	}
}
