package shared

import "testing"

func TestIsUsableIPv4(t *testing.T) {
	cases := map[string]bool{
		"192.168.1.10": true,
		"10.0.0.2":     true,
		"127.0.0.1":    false,
		"169.254.3.4":  false,
		"::1":          false,
		"not-an-ip":    false,
	}
	for ip, want := range cases {
		if got := IsUsableIPv4(ip); got != want {
			t.Errorf("IsUsableIPv4(%q) = %v, want %v", ip, got, want)
		}
	}
}

func TestPrimaryIPv4PrefersPrimaryInterface(t *testing.T) {
	ifs := []Interface{
		{Name: "lo", IPv4: []string{"127.0.0.1"}},
		{Name: "eth0", IPv4: []string{"169.254.1.2", "192.168.1.5"}},
		{Name: "eth1", IPv4: []string{"10.0.0.2"}, IsPrimary: true},
	}
	if got := PrimaryIPv4(ifs); got != "10.0.0.2" {
		t.Fatalf("PrimaryIPv4() = %q, want 10.0.0.2", got)
	}
}

func TestPrimaryIPv4FallsBackToFirstUsable(t *testing.T) {
	ifs := []Interface{
		{Name: "lo", IPv4: []string{"127.0.0.1"}},
		{Name: "eth0", IPv4: []string{"169.254.1.2", "192.168.1.5"}},
	}
	if got := PrimaryIPv4(ifs); got != "192.168.1.5" {
		t.Fatalf("PrimaryIPv4() = %q, want 192.168.1.5", got)
	}
}

func TestPrimaryIPv4Empty(t *testing.T) {
	if got := PrimaryIPv4(nil); got != "" {
		t.Fatalf("PrimaryIPv4(nil) = %q, want empty", got)
	}
}
