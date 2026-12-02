package server

import (
	"bytes"
	"testing"
)

func TestBuildMagicPacket(t *testing.T) {
	pkt, err := buildMagicPacket("AA:BB:CC:DD:EE:FF")
	if err != nil {
		t.Fatalf("buildMagicPacket: %v", err)
	}
	if len(pkt) != 102 {
		t.Fatalf("packet length = %d, want 102", len(pkt))
	}
	if !bytes.Equal(pkt[:6], []byte{0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}) {
		t.Fatal("packet does not start with 6 x 0xFF")
	}
	mac := []byte{0xAA, 0xBB, 0xCC, 0xDD, 0xEE, 0xFF}
	for i := 0; i < 16; i++ {
		start := 6 + i*6
		if !bytes.Equal(pkt[start:start+6], mac) {
			t.Fatalf("repetition %d mismatch", i)
		}
	}
}

func TestBuildMagicPacketAcceptsDashFormat(t *testing.T) {
	if _, err := buildMagicPacket("aa-bb-cc-dd-ee-ff"); err != nil {
		t.Fatalf("dash format rejected: %v", err)
	}
}

func TestBuildMagicPacketRejectsInvalid(t *testing.T) {
	cases := []string{"", "aa:bb", "zz:bb:cc:dd:ee:ff", "aa:bb:cc:dd:ee:ff:00"}
	for _, c := range cases {
		if _, err := buildMagicPacket(c); err == nil {
			t.Fatalf("buildMagicPacket(%q) should fail", c)
		}
	}
}

func TestSameSubnet24(t *testing.T) {
	if !sameSubnet24("192.168.1.23", "192.168.1.255") {
		t.Fatal("same /24 should match")
	}
	if sameSubnet24("192.168.2.23", "192.168.1.255") {
		t.Fatal("different /24 should not match")
	}
	if !sameSubnet24("10.0.0.5", "255.255.255.255") {
		t.Fatal("global broadcast should always be supported")
	}
}
